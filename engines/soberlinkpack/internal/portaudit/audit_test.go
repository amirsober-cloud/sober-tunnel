package portaudit

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestOwnership(t *testing.T) {
	var r Report
	l := r.sockets("tcp LISTEN 0 20 *:22 *:* users:((\"sshd\",pid=99999991,fd=3),(\"systemd\",pid=99999992,fd=4))\nudp UNCONN 0 0 *:2022 *:*\ntcp LISTEN 0 10 [::]:443 [::]:*", nil)
	if len(r.Rows) != 4 || r.Rows[0].Owner != "sshd PID 99999991" || r.Rows[3].Review != "" || l["2022"] != nil || !l["443"][""] {
		t.Fatal(r, l)
	}
}
func TestRules(t *testing.T) {
	const id = "123456789012345678901234"
	const rule = "-A INPUT --comment \"sober-mimic-" + id + "-tcp-2022\" -j ACCEPT"
	for _, tc := range []struct {
		units map[string]map[string]bool
		want  string
	}{
		{nil, ""}, {map[string]map[string]bool{}, "No TCP listener"},
		{map[string]map[string]bool{"2022": {"": true}}, ""},
		{map[string]map[string]bool{"2022": {"ssh.service": true}}, "Different service on port"},
		{map[string]map[string]bool{"2022": {"hub": true}}, ""},
	} {
		var r Report
		r.rules("iptables-save", "*filter\n"+rule+"\n"+rule+"\n-A INPUT --comment unrelated\n-A INPUT --comment \"backpack-l3 bp3\"\n-A OUTPUT --comment backpack-pck-abcd1234-40:90", tc.units, map[string]string{id: "hub"}, map[string]bool{}, nil)
		if len(r.Rows) != 4 || r.Rows[0].Review != tc.want || r.Rows[1].Review != "Duplicate rule" || r.Rows[2].Review != "Interface missing" || r.Rows[3].Review != "" {
			t.Fatal(r)
		}
	}
}

func TestApproval(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.json")
	var r Report
	cfg := []byte("{}")
	if err := os.WriteFile(path, cfg, 0600); err != nil {
		t.Fatal(err)
	}
	fw := fmt.Sprintf(`{"Config":%s,"Rules":[{"Family":"iptables","Port":2022}]}`, hashJSON(cfg))
	if err := os.WriteFile(path+".fw", []byte(fw), 0600); err != nil {
		t.Fatal(err)
	}
	if !r.permits(path)["iptables-save 2022"] {
		t.Fatal(r)
	}
	if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if len(r.permits(path)) != 0 {
		t.Fatal("old approval retained")
	}
}
func hashJSON(cfg []byte) string { v, _ := json.Marshal(sha256.Sum256(cfg)); return string(v) }
