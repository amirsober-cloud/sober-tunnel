package manage

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/config"
)

// fallbackChoices limits new chains to compatible reverse stream carriers.
// UDP-only forwarding, managed/direct/native and raw fallback candidates need
// their own lifecycle/route preparation; a transport name alone is not enough.
// Existing configurations are not rewritten at startup or on unrelated edits.
func fallbackChoices(s TunnelSpec, primary string) []string {
	if s.Role != "server" && s.Role != "client" {
		return nil
	}
	if !config.IsReverseTransport(config.TransportType(primary)) || primary == "udp" {
		return nil
	}
	if s.NaiveServer.Enabled() || s.NaiveClient.Enabled() || s.XrayServer.Enabled() || s.XrayClient.Enabled() || s.Encryption.Encrypted() || s.SimpleAuth || s.EdgeIP != "" || s.LoadBalance {
		return nil
	}
	out := []string{}
	for _, candidate := range []string{"tcp", "tcpmux", "stealth", "ws", "wss", "wsmux", "wssmux", "kcp", "quic"} {
		if candidate == primary {
			continue
		}
		// Do not silently downgrade a connection that starts with encryption.
		if protectedFallback(primary) && !protectedFallback(candidate) {
			continue
		}
		if s.Role == "server" && s.ProxyProtocol && !supportsProxyProtocol(candidate) {
			continue
		}
		if s.Role == "client" && s.Proxy != "" && isDatagram(candidate) {
			continue
		}
		out = append(out, candidate)
	}
	return out
}
func protectedFallback(t string) bool { return t == "stealth" || t == "quic" || needsTLS(t) }

func fallbackOptions(s TunnelSpec) map[string][]string {
	out := map[string][]string{}
	for _, primary := range []string{"tcp", "tcpmux", "stealth", "ws", "wss", "wsmux", "wssmux", "kcp", "quic", "udp", "xdi", "pck"} {
		opts := fallbackChoices(s, primary)
		if opts == nil {
			opts = []string{}
		}
		out[primary] = opts
	}
	return out
}

func validateFallbackSelection(s TunnelSpec) error {
	if s.FallbackDwell < 0 || int64(s.FallbackDwell) > int64(math.MaxInt64)/int64(time.Second) {
		return fmt.Errorf("fallback dwell is outside the supported range")
	}
	if len(s.FallbackTransports) == 0 {
		return nil
	}
	primary := selectedTransport(s)
	choices := fallbackChoices(s, primary)
	for _, t := range s.FallbackTransports {
		if !slices.Contains(choices, t) {
			return fmt.Errorf("fallback %q is not compatible with %q and this tunnel's role, security or routing settings; remove it or use a separate tunnel", t, primary)
		}
	}
	return nil
}

// Must run after other edit steps: the final primary and routing/security
// settings are the ones used by the engine. An unchanged legacy chain remains
// visible and removable, but is not silently modified on an unrelated edit.
func fallbackPolicyChanged(before, after TunnelSpec) bool {
	return selectedTransport(before) != selectedTransport(after) || !slices.Equal(before.FallbackTransports, after.FallbackTransports) || before.FallbackDwell != after.FallbackDwell || before.LoadBalance != after.LoadBalance || before.ProxyProtocol != after.ProxyProtocol || before.Proxy != after.Proxy || before.EdgeIP != after.EdgeIP || before.SimpleAuth != after.SimpleAuth || before.Encryption.EncryptionMode() != after.Encryption.EncryptionMode()
}

func prepareFallback(s *TunnelSpec) error {
	if err := validateFallbackSelection(*s); err != nil {
		return err
	}
	if len(s.FallbackTransports) == 0 {
		s.FallbackDwell = 0
		return nil
	}
	// The file must carry prerequisites even if its PRIMARY does not use them.
	for _, t := range s.FallbackTransports {
		if isMux(t) && s.MuxCon <= 0 {
			s.MuxCon = 8
			s.MuxFrameSize = 32768
			s.MuxRecvBuffer = 4194304
			s.MuxStreamBuffer = 65536
		}
		if isKCP(t) && s.KCPInterval <= 0 {
			preset := s.Preset
			if !validPreset(preset) {
				preset = PresetTurbo
			}
			applyKCPPreset(s, preset)
		}
		if s.Role == "server" && needsTLS(t) && (strings.TrimSpace(s.TLSCert) == "" || !fileExists(s.TLSCert) || strings.TrimSpace(s.TLSKey) == "" || !fileExists(s.TLSKey)) {
			cert, key, err := EnsureSelfSignedCert(s.Name, "")
			if err != nil {
				return fmt.Errorf("prepare TLS fallback: %w", err)
			}
			s.TLSCert, s.TLSKey = cert, key
		}
	}
	return nil
}
