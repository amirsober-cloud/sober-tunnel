package webui

import (
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/manage"
	"testing"
)

func TestPreservePeerControlAndForwardPorts(t *testing.T) {
	peer := manage.TunnelSettings{Name: "edge", Role: "client", TunnelPort: "8443", ServerHost: "proxy.example"}
	form := manage.NewTunnel{Name: "edge", Role: "client", TunnelPort: "443", ServerAddr: "local.example"}
	if err := preservePeerPorts(&form, peer, nil); err != nil || form.TunnelPort != "8443" || form.ServerAddr != "proxy.example" {
		t.Fatal(err, form)
	}
	peer = manage.TunnelSettings{Name: "origin", Role: "server", TunnelPort: "443", BindHost: "::1", Ports: []string{"2022=127.0.0.1:22", "8080-8081=80-81"}}
	form = manage.NewTunnel{Name: "origin", Role: "server", TunnelPort: "8443"}
	if err := preservePeerPorts(&form, peer, nil); err != nil || form.TunnelPort != "[::1]:443" || form.Ports != "2022=127.0.0.1:22,8080-8081=80-81" {
		t.Fatal(err, form)
	}
}
func TestPeerControlPortRequiresExactPlan(t *testing.T) {
	cur := manage.TunnelSettings{Name: "exit", Role: "client", TunnelPort: "443", ServerHost: "example.org"}
	form := manage.NewTunnel{Name: "exit", Role: "client", TunnelPort: "9443"}
	edit := &pairedPortEdit{pair: manage.Pair{PeerName: "exit"}, before: "443", after: "9443"}
	if err := preservePeerPorts(&form, cur, edit); err != nil || form.TunnelPort != "9443" {
		t.Fatal(err)
	}
	cur.TunnelPort = "8443"
	if err := preservePeerPorts(&form, cur, edit); err == nil {
		t.Fatal("overwrote a concurrent peer edit")
	}
	if controlPort("[2001:db8::1]:443") != "443" {
		t.Fatal("IPv6 port")
	}
}
