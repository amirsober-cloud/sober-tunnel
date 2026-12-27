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
	Name   string `json:"name"`
	Banned *int   `json:"banned"`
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

func Read() Report {
	return read(run)
}

func read(command func(context.Context, string, ...string) (string, error)) Report {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	r := Report{Checked: time.Now().UTC().Format("2006-01-02 15:04:05"), Recent: []Row{}}
	journal, stop := context.WithTimeout(ctx, 2*time.Second)
	data, err := command(journal, "journalctl", "-u", "sober-tunnel-*.service", "-u", "sober-mimic-*.service", "--since=-24h", "-n", "1000", "-r", "--no-pager", "-o", "cat")
	stop()
	if err == nil {
		r.JournalOK = true
		r.parse(data)
	}
	for _, name := range []string{"sshd", "pasarguard", "sober-tunnel"} {
		j := Jail{Name: name}
		if out, err := command(ctx, "fail2ban-client", "status", name); err == nil {
			if m := bannedLine.FindStringSubmatch(out); m != nil {
				n, _ := strconv.Atoi(m[1])
				j.Banned = &n
			}
		}
		r.Jails = append(r.Jails, j)
	}
	return r
}
