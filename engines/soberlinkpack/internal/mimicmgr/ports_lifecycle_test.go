package mimicmgr

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestInstanceFirewallStopAndDelete(t *testing.T) {
	m := testManager(t)
	ctx := context.Background()
	for _, name := range []string{"first", "second"} {
		if err := m.Save(ctx, name, []byte(`{"role":"foreign"}`)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(m.configPath(name)+".fw", []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	unit := m.UnitFor("first")
	if !strings.Contains(unit, "ExecStopPost=") || !strings.Contains(unit, "--instance-firewall=start") {
		t.Fatal(unit)
	}
	old := m.Run
	var stopped bool
	var calls int
	failure := errors.New("table locked")
	var block bool
	m.Run = func(ctx context.Context, bin string, args ...string) ([]byte, error) {
		if bin == "systemctl" && args[0] == "disable" {
			stopped = true
		}
		if args[0] == "--instance-firewall=stop" {
			if !stopped || args[2] != m.configPath("first") {
				t.Fatal(args)
			}
			calls++
			if block {
				return nil, failure
			}
		}
		return old(ctx, bin, args...)
	}
	if err := m.Action(ctx, "first", "stop"); err != nil {
		t.Fatal(err)
	}
	block = true
	if err := m.Action(ctx, "first", "delete"); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.configPath("first")); err != nil {
		t.Fatal("lost config before cleanup")
	}
	block = false
	if err := m.Action(ctx, "first", "delete"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.configPath("first") + ".fw"); !os.IsNotExist(err) || calls != 3 {
		t.Fatal(err, calls)
	}
	if _, err := os.Stat(m.configPath("second") + ".fw"); err != nil {
		t.Fatal("unrelated owner changed")
	}
}
