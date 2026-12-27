package manage

import (
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/manage/host"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/portguard"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/tunnel/portmap"
	"net"
	"strconv"
	"strings"
)

func reverseBindings(s TunnelSpec) []string {
	if s.Role != "server" {
		return nil
	}
	var out []string
	if s.BindAddr != "" && !isDatagram(s.Transport) {
		out = append(out, s.BindAddr)
	}
	for _, item := range s.Ports {
		local, _, _ := strings.Cut(item, "=")
		h, _, _ := net.SplitHostPort(strings.TrimSpace(local))
		for _, p := range host.ListenPortsOf(item) {
			out = append(out, net.JoinHostPort(h, strconv.Itoa(p)))
		}
	}
	return out
}
func guardReverseEdit(s TunnelSpec) error {
	old, err := LoadSpec(s.Name)
	if err != nil {
		return err
	}
	return portguard.Check(reverseBindings(old), reverseBindings(s))
}
func guardDirect(before, after []string, peer string) error {
	bindings := func(specs []string) ([]string, error) {
		if len(specs) == 0 {
			return nil, nil
		}
		ms, err := portmap.Expand(specs, hostOnly(peer))
		var result []string
		for _, m := range ms {
			result = append(result, m.Listen)
		}
		return result, err
	}
	old, err := bindings(before)
	if err != nil {
		return err
	}
	next, err := bindings(after)
	if err != nil {
		return err
	}
	return portguard.Check(old, next)
}
func guardReverseCreate(s TunnelSpec) error { return portguard.Check(nil, reverseBindings(s)) }
