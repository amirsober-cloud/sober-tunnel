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
		switch args[1] {
		case "sshd":
			return "   |- Currently banned:  12\n   |- Total banned: 100\nsecret", nil
		case "pasarguard":
			return "   |- Currently banned:\t0\n", nil
		default:
			return "", errors.New("secret")
		}
	})
	if !r.JournalOK || r.Failures != 2 || r.Replays != 1 || r.Blocks != 1 || len(r.Recent) != 3 || r.Recent[0].Count != 2 || r.Recent[0].Last != "2026-12-18 08:00:00" {
		t.Fatalf("%+v", r)
	}
	if *r.Jails[0].Banned != 12 || *r.Jails[1].Banned != 0 || r.Jails[2].Banned != nil {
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
