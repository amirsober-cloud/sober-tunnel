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
