package manage

import (
	"net/netip"
	"testing"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/manage/host"
)

func TestAssignedSourceTrialGuards(t *testing.T) {
	ready := host.DirectPrerequisites{OS: "linux", NetAdmin: "present", NetRaw: "present", Tun: "present"}
	local := []netip.Addr{netip.MustParseAddr("192.0.2.10")}
	newForm := func() NewDirectTunnel {
		return NewDirectTunnel{Carrier: "spoof", Side: "iran", AssignedSourceTrial: true,
			PeerAddr: "198.51.100.20", Spoof: &SpoofTune{SrcIPs: "192.0.2.10"}}
	}
	if err := validateAssignedSourceTrial(newForm(), ready, local); err != nil {
		t.Fatal(err)
	}
	for name, modify := range map[string]func(*NewDirectTunnel){
		"unassigned": func(n *NewDirectTunnel) { n.Spoof.SrcIPs = "192.0.2.11" },
		"pool": func(n *NewDirectTunnel) { n.Spoof.SrcIPs = "192.0.2.10,192.0.2.11" },
		"not authorized": func(n *NewDirectTunnel) { n.AssignedSourceTrial = false },
		"disguise": func(n *NewDirectTunnel) { n.Stealth = true },
		"override": func(n *NewDirectTunnel) { n.Spoof.PeerIP = "192.0.2.20" },
		"non UDP": func(n *NewDirectTunnel) { n.Spoof.Profile = "tcp" },
		"hostname": func(n *NewDirectTunnel) { n.PeerAddr = "example.invalid" },
		"no address": func(n *NewDirectTunnel) { n.Spoof.SrcIPs = "" },
		"other side": func(n *NewDirectTunnel) { n.Side = "kharej" },
	} {
		t.Run(name, func(t *testing.T) {
			n := newForm()
			modify(&n)
			if err := validateAssignedSourceTrial(n, ready, local); err == nil {
				t.Fatal("invalid trial accepted")
			}
		})
	}
	ready.NetRaw = "unknown"
	if err := validateAssignedSourceTrial(newForm(), ready, local); err == nil {
		t.Fatal("unknown capability accepted")
	}
}

func TestAssignedSourceTrialNeverSharesPrimaryPorts(t *testing.T) {
	primary := iranL3("primary", "10.10.0.2", "443", "10000-10009")
	for _, port := range []string{"443", "10004"} {
		if err := validateTrialPortIsolation(l3Spec{Ports: []string{port}, PeerIP: "10.10.1.2"}, []l3Tunnel{primary}); err == nil {
			t.Fatalf("overlapping primary port %s accepted", port)
		}
	}
	if err := validateTrialPortIsolation(l3Spec{Ports: []string{"2053"}, PeerIP: "10.10.1.2"}, []l3Tunnel{primary}); err != nil {
		t.Fatal(err)
	}
	if primary.L.Ports[0] != "443" || primary.L.Ports[1] != "10000-10009" {
		t.Fatalf("original primary ports mutated: %v", primary.L.Ports)
	}
}
