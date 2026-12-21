package firewall

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

type missingRule struct{}

func (missingRule) Error() string { return "missing" }
func (missingRule) ExitCode() int { return 1 }

func TestInstanceRulesAreIndependent(t *testing.T) {
	rules := map[string]int{"administrator": 1}
	run := func(bin string, args ...string) error {
		key := bin + strings.Join(args[3:], " ")
		if !strings.Contains(key, "--comment sober-mimic-") {
			t.Fatal("unscoped mutation")
		}
		switch args[2] {
		case "-C":
			if rules[key] == 0 {
				return missingRule{}
			}
		case "-I":
			rules[key]++
		case "-D":
			rules[key]--
			if rules[key] == 0 {
				delete(rules, key)
			}
		default:
			t.Fatal(args)
		}
		return nil
	}
	entries := []permit{{"iptables", 1443}, {"ip6tables", 1443}}
	check := func(path string, add bool) {
		t.Helper()
		if err := syncPermits(run, path, entries, add); err != nil {
			t.Fatal(err)
		}
	}
	check("one.json", true)
	check("one.json", true)
	check("two.json", true)
	if len(rules) != 5 {
		t.Fatal(rules)
	}
	for key, n := range rules {
		if n != 1 {
			t.Fatal("duplicate")
		}
		if key != "administrator" {
			rules[key] = 2
		}
	}
	check("one.json", false)
	check("one.json", false)
	if len(rules) != 3 {
		t.Fatal(rules)
	}
	check("two.json", false)
	if len(rules) != 1 || rules["administrator"] != 1 {
		t.Fatal(rules)
	}
}
func TestNoMutationAfterFailedInspection(t *testing.T) {
	errCheck := errors.New("permission denied")
	run := func(_ string, args ...string) error {
		if args[2] != "-C" {
			t.Fatal(args)
		}
		return errCheck
	}
	for _, add := range []bool{false, true} {
		if !errors.Is(applyPermit(run, "test", permit{"iptables", 443}, add), errCheck) {
			t.Fatal("inspection error lost")
		}
	}
}

// Executed only in a disposable Linux network namespace by CI.
func TestIsolatedNetfilter(t *testing.T) {
	if os.Getenv("SOBER_ISOLATED_NETFILTER") != "1" {
		t.Skip("requires isolated namespace")
	}
	entries := []permit{{"iptables", 1443}, {"ip6tables", 1443}}
	for _, p := range entries {
		if err := runTable(p.Family, "-A", "INPUT", "-p", "tcp", "--dport", "1443", "-j", "ACCEPT"); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"one.json", "two.json", "one.json"} {
		if err := syncPermits(runTable, path, entries, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"one.json", "two.json"} {
		if err := syncPermits(runTable, path, entries, false); err != nil {
			t.Fatal(err)
		}
		for _, p := range entries {
			if err := runTable(p.Family, "-C", "INPUT", "-p", "tcp", "--dport", "1443", "-j", "ACCEPT"); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(p.Family, "-S", "INPUT").Output()
			want := 0
			if path == "one.json" {
				want = 1
			}
			if err != nil || strings.Count(string(out), "sober-mimic-") != want {
				t.Fatalf("%v %s", err, out)
			}
		}
	}
}
