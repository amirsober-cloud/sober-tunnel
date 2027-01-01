package manage

import (
	"fmt"
	"net"
	"net/netip"
	"strings"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/manage/host"
)

// PanelDirectSetupCarriers adds one explicit, experimental assigned-source
// trial to the add wizard. Existing carrier editing and CLI menus are not changed.
func PanelDirectSetupCarriers() []map[string]string {
	return append(PanelDirectCarriers(), map[string]string{
		"value": "spoof", "label": "IP Spoofing (assigned source trial)", "needsRoot": "1",
		"desc": "Experimental raw UDP carrier, only a single locally assigned IPv4 address and authorized peer",
	})
}

// CreatePanelDirectTunnel guards the new setup option at the server, not just
// in the browser. The existing CLI, setup links and other carriers are unchanged.
func CreatePanelDirectTunnel(n NewDirectTunnel) (string, bool, error) {
	if strings.EqualFold(strings.TrimSpace(n.Carrier), "spoof") {
		addrs, err := net.InterfaceAddrs()
		if err != nil {
			return "", false, fmt.Errorf("cannot verify local source addresses: %w", err)
		}
		var local []netip.Addr
		for _, address := range addrs {
			if p, err := netip.ParsePrefix(address.String()); err == nil {
				local = append(local, p.Addr())
			}
		}
		if err := validateAssignedSourceTrial(n, host.ReadDirectPrerequisites(), local); err != nil {
			return "", false, err
		}
		return createDirectTunnel(n, false)
	}
	return CreateDirectTunnel(n)
}

// This trial accepts a single address actually assigned to this server.
// No source pools, remote discovery, address forgery or header disguises are
// enabled by this form. A provider's authorization is a separate requirement.
func validateAssignedSourceTrial(n NewDirectTunnel, prereq host.DirectPrerequisites, local []netip.Addr) error {
	if prereq.OS != "linux" || prereq.NetAdmin != "present" || prereq.NetRaw != "present" || prereq.Tun != "present" {
		return fmt.Errorf("local Direct prerequisites are missing or unknown")
	}
	if !n.AssignedSourceTrial {
		return fmt.Errorf("confirm that you are authorized to use both endpoints and the assigned source address")
	}
	if n.Spoof == nil || n.Stealth {
		return fmt.Errorf("assigned-source trial requires a local IPv4 and does not enable header disguises")
	}
	tune := *n.Spoof
	if tune.Profile != "" && tune.Profile != "udp" {
		return fmt.Errorf("assigned-source trial uses the UDP profile")
	}
	if tune != (SpoofTune{SrcIPs: tune.SrcIPs, Profile: tune.Profile}) {
		return fmt.Errorf("assigned-source trial does not accept additional raw-packet tuning")
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(tune.SrcIPs))
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() {
		return fmt.Errorf("enter one locally assigned unicast IPv4 address")
	}
	found := false
	for _, a := range local {
		if a.Unmap() == ip {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("source IPv4 is not assigned to a local interface")
	}
	// The panel initially provisions the Iran end. The setup link completes
	// the peer using its normal route-selected address.
	if !strings.EqualFold(strings.TrimSpace(n.Side), "iran") {
		return fmt.Errorf("create the trial on the Iran end, then complete the peer using its setup link")
	}
	peer, err := netip.ParseAddr(strings.TrimSpace(n.PeerAddr))
	if err != nil || !peer.Is4() || !peer.IsGlobalUnicast() || peer == ip {
		return fmt.Errorf("enter the real IPv4 of the authorized peer server")
	}
	if n.SpoofPeerIP != "" || n.SNIDomain != "" {
		return fmt.Errorf("the trial does not accept peer overrides or an SNI disguise")
	}
	return nil
}

// Trial forwarding ports must be separate, even when an existing Direct service is stopped.
func validateTrialPortIsolation(spec l3Spec, existing []l3Tunnel) error {
	_, shares, clash := planL3Sharing(spec.Ports, spec.PeerIP, existing)
	if len(shares) != 0 || len(clash) != 0 {
		return fmt.Errorf("assigned-source trial requires dedicated forwarded ports; existing tunnels must not be changed")
	}
	return nil
}
