package webui

import (
	"fmt"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/manage"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/node"
	"net"
	"strings"
)

// Only an explicit control-port change can move a managed peer.
// A listener and the address exposed through NAT can legitimately differ.
type pairedPortEdit struct {
	pair          manage.Pair
	before, after string
	beforeHost    string
}

func controlPort(raw string) string {
	raw = strings.TrimSpace(raw)
	if _, p, err := net.SplitHostPort(raw); err == nil {
		return p
	}
	return raw
}
func (s *server) planPortEdit(name, raw string) (*pairedPortEdit, error) {
	pair, paired := manage.PairFor(name)
	if !paired || strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	local, err := manage.TunnelSettingsOf(name)
	if err != nil {
		return nil, err
	}
	next := controlPort(raw)
	if next == local.TunnelPort {
		return nil, nil
	}
	run := s.nodes.Runner()
	if run == nil || pair.PeerName == "" {
		return nil, fmt.Errorf("cannot verify the paired port on %s. No changes were made", pair.Node)
	}
	var peer manage.TunnelSettings
	if err := run.Call(pair.Node, node.OpSettings, node.NameRequest{Name: pair.PeerName}, &peer); err != nil {
		return nil, fmt.Errorf("cannot verify the port on %s. No changes were made: %w", pair.Node, err)
	}
	if peer.Name != pair.PeerName || peer.Role == local.Role || peer.TunnelPort != local.TunnelPort {
		return nil, fmt.Errorf("paired ports differ or peer identity changed on %s. Existing mapping preserved", pair.Node)
	}
	return &pairedPortEdit{pair: pair, before: local.TunnelPort, after: next, beforeHost: local.BindHost}, nil
}

func preservePeerPorts(t *manage.NewTunnel, cur manage.TunnelSettings, edit *pairedPortEdit) error {
	if cur.Name != t.Name || cur.Role != t.Role || cur.TunnelPort == "" {
		return fmt.Errorf("cannot verify existing peer %s", t.Name)
	}
	port := cur.TunnelPort
	if edit != nil {
		if edit.pair.PeerName != cur.Name || cur.TunnelPort != edit.before || controlPort(t.TunnelPort) != edit.after {
			return fmt.Errorf("paired port changed during edit. Refusing to overwrite it")
		}
		port = edit.after
	}
	t.TunnelPort = port
	if cur.Role == "client" {
		t.ServerAddr = cur.ServerHost
	} else {
		if cur.BindHost != "" {
			t.TunnelPort = net.JoinHostPort(cur.BindHost, port)
		}
		t.Ports = strings.Join(cur.Ports, ",")
		t.ProxyProtocol = cur.ProxyProtocol
	}
	return nil
}

// A lost response is ambiguous. Only undo the local port after the peer
// confirms that it is still on the previous port and the pairing is unchanged.
func (s *server) recoverPort(name string, edit *pairedPortEdit, out map[string]any) {
	if edit == nil || out["status"] != "partial" {
		return
	}
	out["peerHint"] = "Could not confirm both ports. Verify both ends before retrying."
	run := s.nodes.Runner()
	pair, ok := manage.PairFor(name)
	if !ok || pair != edit.pair || run == nil {
		return
	}
	var peer manage.TunnelSettings
	if run.Call(pair.Node, node.OpSettings, node.NameRequest{Name: pair.PeerName}, &peer) != nil || peer.Name != pair.PeerName || peer.TunnelPort != edit.before {
		return
	}
	local, err := manage.TunnelSettingsOf(name)
	if err != nil || local.TunnelPort != edit.after {
		return
	}
	restore := edit.before
	if edit.beforeHost != "" {
		restore = net.JoinHostPort(edit.beforeHost, restore)
	}
	if err = manage.EditTunnelSettings(name, manage.TunnelEdit{TunnelPort: restore}); err != nil {
		out["peerHint"] = "Peer kept the original port. Local port rollback failed: " + err.Error()
		return
	}
	out["peerHint"] = "Peer kept the original port. Local tunnel port restored. Verify other changes."
}
