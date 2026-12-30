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
	r := readJournal(func(ctx context.Context, name string, args ...string) (string, error) {
        if _,ok:=ctx.Deadline(); !ok || name!="journalctl"{t.Fatal("unexpected journal operation")}
        return strings.Join([]string{
                logline, strings.Replace(logline, "08:", "07:", 1),
                strings.Replace(strings.Replace(logline, "auth_failed", "replay_detected", 1), "192.0.2.1", "2001:db8::1", 1),
                strings.Replace(logline, "auth_failed", "temporary_block", 1),
                logline + " secret", strings.Replace(logline, "9000", "99999", 1), strings.Replace(logline, "192.0.2.1", "999.1.1.1", 1),
        }, "\n"),nil
    }).WithJails(readJailsBatch(func(context.Context)(string,error){
        return "Status\n|- Number of jail: 2\n`- Jail list: sshd, pasarguard\n"+jailPrompt+
            "Status for the jail: sshd\n   |- Currently banned:  12\n   |- Total banned: 100\n`- Banned IP list: 192.0.2.1 2001:db8::1 invalid-token\nsecret\n"+jailPrompt+
            "Status for the jail: pasarguard\n   |- Currently banned:\t0\n"+jailPrompt+jailPrompt,nil
    }))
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
	r := readJournal(func(context.Context, string, ...string) (string, error) { return "", context.DeadlineExceeded }).WithJails(readJailsBatch(func(context.Context)(string,error){return "",context.DeadlineExceeded}))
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
	j:=readJailsBatch(func(ctx context.Context)(string,error){
        calls++
        if _,ok:=ctx.Deadline();!ok{ t.Fatal("unbounded batch") }
        var b strings.Builder
        b.WriteString("Jail list: sshd, recidive, custom, pasarguard, sober-tunnel\n")
        for _, name:=range []string{"sshd","pasarguard","sober-tunnel"}{
            b.WriteString(jailPrompt+"Status for the jail: "+name+"\n|- Currently banned: 100\n|- Total banned: 200\nBanned IP list: 2001:db8::123 203.0.113.96/28 ")
            for i:=1;i<100;i++{fmt.Fprintf(&b,"192.0.2.%d ",i)}
            b.WriteString(" invalid-data\n")
        }
        b.WriteString(jailPrompt)
        return b.String(),nil
    })
    if calls!=1 || !j.Available || len(j.Jails)!=3{t.Fatal("unexpected client process budget")}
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
	down:=readJailsBatch(func(context.Context)(string,error){calls++;return "",errors.New("unavailable")})
	if calls!=1 || down.Available || down.Jails[0].Banned!=nil || down.Jails[0].State!="unavailable"{t.Fatal("unavailable daemon treated as a zero or retried")}
}

func TestJailBatchBoundedAndExact(t *testing.T) {
    const start="Status\n|- Number of jail: 2\n`- Jail list: sshd, sober-tunnel\nFail2Ban v1.0.2\n\n"
    const ssh="Status for the jail: sshd\n|- Currently banned: 2\n|- Total banned: 6\n`- Banned IP list: 192.0.2.1 2001:db8::1\n"
    const sober="Status for the jail: sober-tunnel\n|- Currently banned: 1\n|- Total banned: 5\n`- Banned IP list: 192.0.2.2\n"
    valid:=start+jailPrompt+ssh+jailPrompt+jailPrompt+sober+jailPrompt
    calls:=0
    j:=readJailsBatch(func(ctx context.Context)(string,error){
        calls++
        if _,ok:=ctx.Deadline();!ok{ t.Fatal("unbounded batch") }
        return valid,nil
    })
    if calls!=1 || !j.Available || j.Jails[0].Banned==nil || *j.Jails[0].Banned!=2 ||
        j.Jails[1].State!="missing" || j.Jails[2].Banned==nil || *j.Jails[2].Banned!=1 {
        t.Fatalf("unexpected batch result: %+v", j)
    }
    for _,bad:=range []string{
        "",
        start,
        "garbage"+jailPrompt+ssh+jailPrompt,
    }{
        v:=parseJailBatch(bad,nil)
        if v.Available { t.Fatalf("malformed global snapshot accepted: %+v",v) }
    }
    // Last block without a following prompt is incomplete, not zero bans.
    partial:=parseJailBatch(start+jailPrompt+ssh+jailPrompt+jailPrompt+sober,context.DeadlineExceeded)
    if !partial.Available || partial.Jails[0].Banned==nil || partial.Jails[2].Banned!=nil { t.Fatal("partial result mistaken for complete") }
    wrong:=parseJailBatch(start+jailPrompt+sober+jailPrompt+jailPrompt+ssh+jailPrompt,nil)
    if wrong.Jails[0].Banned!=nil || wrong.Jails[2].Banned!=nil { t.Fatal("wrong jail associated") }
    errorResult:=parseJailBatch(valid,errors.New("output limit"))
    if errorResult.Available { t.Fatal("invalid command output accepted") }
}
