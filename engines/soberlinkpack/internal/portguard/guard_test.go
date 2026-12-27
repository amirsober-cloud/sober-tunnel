package portguard

import (
	"net"
	"strings"
	"testing"
)

func TestSSHAndManagement(t *testing.T) {
	p := Policy{7777: "web panel", 8443: "administrator"}
	p.detectSSH([]byte(`LISTEN 0 4096 [::]:2022 [::]:* users:(("sshd",pid=8,fd=4),("systemd",pid=1,fd=3))
LISTEN 0 4096 *:2222 *:* users:(("other",pid=2,fd=3))`))
	if p[2022] != "SSH" || p[2222] != "" {
		t.Fatal(p)
	}
	for _, a := range []string{"127.0.0.1:2022", ":7777", "[::]:8443"} {
		if err := p.CheckAddress(a); err == nil || !strings.Contains(err.Error(), "protected") {
			t.Fatal(a, err)
		}
	}
	if err := Check([]string{":22"}, []string{":22"}); err != nil {
		t.Fatal(err)
	}
}
func TestLivePortRetainsOwner(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := (Policy{}).CheckAddress(l.Addr().String()); err == nil {
		t.Fatal("busy port allowed")
	}
}
func TestLimits(t *testing.T) {
	for _, ports := range [][]int{{0}, {-1}, {65536}, make([]int, 257)} {
		if Validate(ports) == nil {
			t.Fatal(ports)
		}
	}
	if Validate([]int{1, 65535}) != nil || Validate(nil) != nil {
		t.Fatal("bounds")
	}
}
