package securityview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestLocalReport(t *testing.T) {
	const logline = "2026/12/18 08:00:00 sober_security event=auth_failed src_ip=192.0.2.1 local_port=9000 realm=tcp"
	r := read(func(ctx context.Context, name string, args ...string) (string, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded command")
		}
		if name == "journalctl" {
			return strings.Join([]string{
				logline, strings.Replace(logline, "08:", "07:", 1),
				strings.Replace(strings.Replace(logline, "auth_failed", "replay_detected", 1), "192.0.2.1", "2001:db8::1", 1),
				strings.Replace(logline, "auth_failed", "temporary_block", 1),
				logline + " secret", strings.Replace(logline, "9000", "99999", 1), strings.Replace(logline, "192.0.2.1", "999.1.1.1", 1),
			}, "\n"), nil
		}
		if name != "fail2ban-client" || args[0] != "status" {
			t.Fatal("unexpected operation")
		}
		if len(args)==1 {return "Status\n|- Number of jail: 2\n`- Jail list: sshd, pasarguard\n",nil}
	switch args[1] {
		case "sshd":
			return "   |- Currently banned:  12\n   |- Total banned: 100\n`- Banned IP list: 192.0.2.1 2001:db8::1 invalid-token\nsecret", nil
		case "pasarguard":
			return "   |- Currently banned:\t0\n", nil
		default:
			return "", errors.New("secret")
		}
	})
	if !r.JournalOK || r.Failures != 2 || r.Replays != 1 || r.Blocks != 1 || len(r.Recent) != 3 || r.Recent[0].Count != 2 || r.Recent[0].Last != "2026-12-18 08:00:00" {
		t.Fatalf("%+v", r)
	}
	if !r.Fail2BanOK || *r.Jails[0].Banned != 12 || *r.Jails[0].TotalBanned != 100 || len(r.Jails[0].Addresses)!=2 || !r.Jails[0].Truncated || *r.Jails[1].Banned != 0 || r.Jails[2].Banned != nil || r.Jails[2].State!="missing" {
		t.Fatal(r.Jails)
	}
	b, err := json.Marshal(r)
	if err != nil || strings.Contains(string(b), "secret") {
		t.Fatal("raw output leaked")
	}
}

func TestBoundedReport(t *testing.T) {
	r := read(func(context.Context, string, ...string) (string, error) { return "", context.DeadlineExceeded })
	if r.JournalOK || r.Jails[0].Banned != nil {
		t.Fatal("missing data reported as available")
	}
	for i := 1; i <= 35; i++ {
		r.parse(fmt.Sprintf("2026/12/18 08:00:00 sober_security event=auth_failed src_ip=192.0.2.%d local_port=9000 realm=tcp", i))
	}
	if len(r.Recent) != 20 || r.Failures != 35 {
		t.Fatal("summary truncated or list too long")
	}
	var out limitedOutput
	if _, err := out.Write(make([]byte, 1<<20+1)); err == nil {
		t.Fatal("uncapped output")
	}
}

func TestJailScanBoundsAndMask(t *testing.T) {
	calls:=0
	j:=readJails(func(ctx context.Context,name string,args ...string)(string,error){
		calls++
		if _,ok:=ctx.Deadline();!ok{t.Fatal("unbounded jail command")}
		if name!="fail2ban-client"||args[0]!="status"{t.Fatal("unexpected command")}
		if len(args)==1{return "Jail list: sshd, recidive, custom, pasarguard, sober-tunnel",nil}
		if args[1]!="sshd"&&args[1]!="pasarguard"&&args[1]!="sober-tunnel"{t.Fatal("unqualified jail queried")}
		var b strings.Builder
		b.WriteString("|- Currently banned: 100\n|- Total banned: 200\nBanned IP list: 2001:db8::123 203.0.113.96/28 ")
		for i:=1;i<100;i++{fmt.Fprintf(&b,"192.0.2.%d ",i)}
		b.WriteString(" invalid-data")
		return b.String(),nil
	})
	if calls!=4 || !j.Available || len(j.Jails)!=3{t.Fatal("unexpected command budget")}
	r:=Report{Recent:[]Row{{IP:"192.0.2.34"}},Jails:j.Jails}
	for _,row:=range r.Jails{
		if len(row.Addresses)!=50 || !row.Truncated || !row.ListAvailable{t.Fatal("unbounded or incomplete list not marked")}
	}
	m:=r.Masked()
	if m.Recent[0].IP!="192.0.2.0/24" || m.Jails[0].Addresses[0]!="2001:db8::/64" ||
	   m.Jails[0].Addresses[1]!="203.0.113.0/24" || r.Recent[0].IP!="192.0.2.34" || r.Jails[0].Addresses[0]!="2001:db8::123" {
		t.Fatal("masking failed or changed cached source")
	}
	calls=0
	down:=readJails(func(context.Context,string,...string)(string,error){calls++;return "",errors.New("unavailable")})
	if calls!=1 || down.Available || down.Jails[0].Banned!=nil || down.Jails[0].State!="unavailable"{t.Fatal("unavailable daemon treated as a zero or retried")}
}
