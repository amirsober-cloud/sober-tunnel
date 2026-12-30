// Package securityview reads a bounded snapshot of local security events.
// It has no dependency on tunnel sessions, packet processing or firewall rules.
package securityview

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Report struct {
	Checked   string `json:"checked"`
	JournalOK bool   `json:"journalOK"`
	Failures  int    `json:"failures"`
	Replays   int    `json:"replays"`
	Blocks    int    `json:"blocks"`
	Recent    []Row  `json:"recent"`
	Jails     []Jail `json:"jails"`
	Fail2BanOK bool `json:"fail2banOK"`
	JailsChecked string `json:"jailsChecked"`
}

type Row struct {
	Last  string `json:"last"`
	Event string `json:"event"`
	IP    string `json:"ip"`
	Port  int    `json:"port"`
	Realm string `json:"realm"`
	Count int    `json:"count"`
}

type Jail struct {
	Name string `json:"name"`
	State string `json:"state"`
	Banned *int `json:"banned"`
	TotalBanned *int `json:"totalBanned"`
	Addresses []string `json:"addresses"`
	ListAvailable bool `json:"listAvailable"`
	Truncated bool `json:"truncated"`
}

type JailSnapshot struct {
	Checked string `json:"checked"`
	Available bool `json:"available"`
	Jails []Jail `json:"jails"`
}

// Only project the exact fields produced by security.Peer. Never pass raw
// journal, command errors, credentials or arbitrary terminal text to a view.
var eventLine = regexp.MustCompile(`^([0-9/]{10} [0-9:]{8}) sober_security event=(auth_failed|replay_detected|unverified_peer|failure_threshold|temporary_block|auth_throttled) src_ip=([0-9a-fA-F.:]+) local_port=([0-9]{1,5}) realm=(tcp|tcpmux|udp-control|quic|kcp|ws|camouflage|prototype)$`)
var bannedLine = regexp.MustCompile(`(?m)^[\x60| \t-]*Currently banned:[ \t]*([0-9]{1,9})[ \t]*$`)

func (r *Report) parse(data string) {
	// journalctl -r supplies newest first. Keep only the 20 most recent groups.
	type group struct {
		event, ip, realm string
		port             int
	}
	groups := make(map[group]int)
	for _, line := range strings.Split(data, "\n") {
		m := eventLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		stamp, err := time.Parse("2006/01/02 15:04:05", m[1])
		if err != nil {
			continue
		}
		ip, err := netip.ParseAddr(m[3])
		if err != nil {
			continue
		}
		port, _ := strconv.Atoi(m[4])
		if port < 1 || port > 65535 {
			continue
		}
		switch m[2] {
		case "auth_failed":
			r.Failures++
		case "replay_detected":
			r.Replays++
		case "temporary_block":
			r.Blocks++
		}
		k := group{m[2], ip.Unmap().String(), m[5], port}
		if i, ok := groups[k]; ok {
			r.Recent[i].Count++
			continue
		}
		if len(r.Recent) < 20 {
			groups[k] = len(r.Recent)
			r.Recent = append(r.Recent, Row{stamp.Format("2006-01-02 15:04:05"), k.event, k.ip, k.port, k.realm, 1})
		}
	}
}

// Limit captured output even when a service logs a very large record.
type limitedOutput struct{ buf bytes.Buffer }

func (b *limitedOutput) Write(p []byte) (int, error) {
	if len(p) > (1<<20)-b.buf.Len() {
		return 0, errors.New("output limit")
	}
	return b.buf.Write(p)
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out limitedOutput
	cmd.Stdout = &out
	cmd.WaitDelay = 250 * time.Millisecond
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.buf.String(), nil
}

type commandFunc func(context.Context, string, ...string) (string, error)

// Keep separate caches for the two sources. The optional bot only needs the
// jail counts, not a journal scan.
func ReadJournal() Report { return readJournal(run) }
func ReadJails() JailSnapshot { return readJails(run) }

func (r Report) WithJails(j JailSnapshot) Report {
	r.Jails,r.Fail2BanOK,r.JailsChecked=j.Jails,j.Available,j.Checked
	return r
}

func Read() Report { return read(run) }
func read(command commandFunc) Report {
	return readJournal(command).WithJails(readJails(command))
}

func readJournal(command commandFunc) Report {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r := Report{Checked: time.Now().UTC().Format("2006-01-02 15:04:05"), Recent: []Row{}}
	data, err := command(ctx, "journalctl", "-u", "sober-tunnel-*.service", "-u", "sober-mimic-*.service", "--since=-24h", "-n", "1000", "-r", "--no-pager", "-o", "cat")
	if err == nil {
		r.JournalOK = true
		r.parse(data)
	}
	return r
}

var jailListLine = regexp.MustCompile("(?m)^[\x60| \\t-]*Jail list:[ \\t]*([^\\r\\n]*)$")
var totalBannedLine = regexp.MustCompile("(?m)^[\x60| \\t-]*Total banned:[ \\t]*([0-9]{1,9})[ \\t]*$")
var bannedIPsLine = regexp.MustCompile("(?m)^[\x60| \\t-]*Banned IP list:[ \\t]*([^\\r\\n]*)$")
const maxListedAddresses = 50

// Read only the three known jails and only when the daemon answers status.
// One daemon query + at most three jail queries; all share a single deadline.
// No per-address checks, database queries, filesystem writes or firewall ops.
func readJails(command commandFunc) JailSnapshot {
	ctx,cancel:=context.WithTimeout(context.Background(),2*time.Second)
	defer cancel()
	j:=JailSnapshot{Checked:time.Now().UTC().Format("2006-01-02 15:04:05"),Jails:[]Jail{}}
	out,err:=command(ctx,"fail2ban-client","status")
	var configured map[string]bool
	if err==nil {
		j.Available=true
		if m:=jailListLine.FindStringSubmatch(out);m!=nil{
			configured=map[string]bool{}
			for _,name:=range strings.Split(m[1],","){configured[strings.TrimSpace(name)]=true}
		}
	}
	for _,name:=range []string{"sshd","pasarguard","sober-tunnel"}{
		row:=Jail{Name:name,State:"unavailable",Addresses:[]string{}}
		if configured!=nil&&!configured[name] {row.State="missing"} else if j.Available&&ctx.Err()==nil{
			data,e:=command(ctx,"fail2ban-client","status",name)
			if e==nil {parseJail(&row,data)}
		}
		j.Jails=append(j.Jails,row)
	}
	return j
}

func parseJail(j *Jail,out string) {
	if m:=bannedLine.FindStringSubmatch(out);m!=nil{
		n,e:=strconv.Atoi(m[1]);if e!=nil{return}
		j.Banned=&n
		j.State="available"
	}
	if m:=totalBannedLine.FindStringSubmatch(out);m!=nil{
		n,e:=strconv.Atoi(m[1]);if e==nil{j.TotalBanned=&n}
	}
	if m:=bannedIPsLine.FindStringSubmatch(out);m!=nil{
		j.ListAvailable=true
		seen:=map[string]bool{}
		for _,value:=range strings.Fields(m[1]){
			addr:=normalizeBanAddress(value)
			if addr=="" || seen[addr] {continue}
			if len(j.Addresses)==maxListedAddresses {j.Truncated=true;break}
			seen[addr]=true
			j.Addresses=append(j.Addresses,addr)
		}
		if j.Banned!=nil && *j.Banned>len(j.Addresses) {j.Truncated=true}
	}
}

// A jail can contain a network range as well as an individual IP. Never
// project raw tokens, arbitrary strings, interface zones or command errors.
func normalizeBanAddress(s string) string {
	if a,e:=netip.ParseAddr(s);e==nil && a.Zone()==""{return a.Unmap().String()}
	if p,e:=netip.ParsePrefix(s);e==nil && p.Addr().Zone()==""{return p.Masked().String()}
	return ""
}

func maskAddress(s string) string {
	if a,e:=netip.ParseAddr(s);e==nil{
		a=a.Unmap(); bits:=64;if a.Is4(){bits=24}
		return netip.PrefixFrom(a,bits).Masked().String()
	}
	if p,e:=netip.ParsePrefix(s);e==nil{
		bits:=64;if p.Addr().Is4(){bits=24}
		return netip.PrefixFrom(p.Addr(),min(p.Bits(),bits)).Masked().String()
	}
	return "hidden"
}

// The admin's default response is masked at the server, not just hidden
// with CSS. Copy slices before masking so a full authorized request and
// concurrent readers cannot see modified cached data.
func (r Report) Masked() Report {
	r.Recent=slices.Clone(r.Recent)
	for i:=range r.Recent{r.Recent[i].IP=maskAddress(r.Recent[i].IP)}
	r.Jails=slices.Clone(r.Jails)
	for i:=range r.Jails{
		r.Jails[i].Addresses=slices.Clone(r.Jails[i].Addresses)
		for k:=range r.Jails[i].Addresses{r.Jails[i].Addresses[k]=maskAddress(r.Jails[i].Addresses[k])}
	}
	return r
}
