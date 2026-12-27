package manage

import (
	"github.com/BurntSushi/toml"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/config"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFallbackChoicesRespectTunnelAndSecurity(t *testing.T) {
	cases := []struct {
		name        string
		s           TunnelSpec
		primary     string
		allow, deny []string
	}{
		{"reverse server", TunnelSpec{Role: "server"}, "tcp", []string{"quic", "wss", "kcp"}, []string{"tcp", "udp", "xdi", "pck", "spoof"}},
		{"reverse client", TunnelSpec{Role: "client"}, "quic", []string{"wss", "wssmux", "stealth"}, []string{"tcp", "ws", "kcp", "udp"}},
		{"native UDP", TunnelSpec{Role: "server"}, "udp", nil, []string{"wss", "tcp", "kcp"}},
		{"direct", TunnelSpec{Role: "direct"}, "tcp", nil, []string{"wss", "quic"}},
		{"raw primary", TunnelSpec{Role: "client"}, "pck", []string{"tcp", "quic", "kcp"}, []string{"udp", "xdi", "pck"}},
		{"managed", TunnelSpec{Role: "client", XrayClient: config.XrayClientConfig{Mode: "xhttp"}}, "tcp", nil, []string{"wss", "quic"}},
		{"explicit encryption", TunnelSpec{Role: "client", Encryption: config.EncryptionConfig{Encryption: "stealth"}}, "tcpmux", nil, []string{"tcp", "wss"}},
		{"CDN pinned", TunnelSpec{Role: "client", EdgeIP: "192.0.2.1"}, "wss", nil, []string{"wssmux", "quic"}},
		{"active load balance", TunnelSpec{Role: "client", LoadBalance: true}, "tcp", nil, []string{"wss", "quic"}},
		{"simple auth", TunnelSpec{Role: "server", SimpleAuth: true}, "wss", nil, []string{"quic", "wssmux"}},
		{"PROXY protocol", TunnelSpec{Role: "server", ProxyProtocol: true}, "tcp", []string{"tcpmux", "quic"}, []string{"ws", "wss", "udp"}},
		{"outbound proxy", TunnelSpec{Role: "client", Proxy: "socks5://127.0.0.1:1080"}, "tcp", []string{"tcpmux", "wss"}, []string{"quic", "kcp", "udp"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := fallbackChoices(c.s, c.primary)
			for _, a := range c.allow {
				if !slices.Contains(got, a) {
					t.Fatalf("missing %s in %v", a, got)
				}
			}
			for _, d := range c.deny {
				if slices.Contains(got, d) {
					t.Fatalf("offered %s in %v", d, got)
				}
			}
		})
	}
}
func TestFallbackValidationDoesNotMutateLegacyChain(t *testing.T) {
	s := TunnelSpec{Role: "server", Transport: "tcp", FallbackTransports: []string{"udp", "quic"}}
	other := s
	other.KeepAlive = 20
	if fallbackPolicyChanged(s, other) {
		t.Fatal("unrelated edit would rewrite legacy chain")
	}
	if err := validateFallbackSelection(s); err == nil {
		t.Fatal("mixed UDP chain accepted")
	}
	other.FallbackTransports = []string{"quic"}
	if !fallbackPolicyChanged(s, other) {
		t.Fatal("change not recognized")
	}
	if err := prepareFallback(&other); err != nil {
		t.Fatal(err)
	}
	if strings.Join(s.FallbackTransports, ",") != "udp,quic" {
		t.Fatal("original changed")
	}
	other.Transport = "wss"
	other.FallbackTransports = []string{"tcp"}
	if err := prepareFallback(&other); err == nil {
		t.Fatal("silent downgrade accepted")
	}
}
func TestFallbackPrerequisitesSurviveRenderAndPairing(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "cert"), filepath.Join(dir, "key")
	for _, p := range []string{cert, key} {
		if err := os.WriteFile(p, []byte("test fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := TunnelSpec{Role: "server", Name: "test", Transport: "tcp", Token: "test-matching-token", BindAddr: "127.0.0.1:4443", TLSCert: cert, TLSKey: key, FallbackTransports: []string{"wss", "kcp"}, Preset: PresetTurbo}
	if err := prepareFallback(&s); err != nil {
		t.Fatal(err)
	}
	body := s.Render()
	var cfg config.Config
	if _, err := toml.Decode(body, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Server.TLSCertFile != cert || cfg.Server.TLSKeyFile != key {
		t.Fatal("TLS cert lost")
	}
	if cfg.Server.Interval <= 0 || cfg.Server.MuxCon <= 0 || cfg.Server.DataShards <= 0 {
		t.Fatalf("missing fallback settings: %s", body)
	}
	raw, err := shareLinkOf(s.Name, "127.0.0.1", cfg)
	if err != nil {
		t.Fatal(err)
	}
	link, err := DecodeShareLink(raw)
	if err != nil {
		t.Fatal(err)
	}
	peer := reverseClientFromLink(link, "127.0.0.1")
	var other config.Config
	if _, err := toml.Decode(peer.Render(), &other); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Server.FallbackTransports, other.Client.FallbackTransports) || cfg.Server.DataShards != other.Client.DataShards || cfg.Server.ParityShards != other.Client.ParityShards || cfg.Server.MuxVersion != other.Client.MuxVersion {
		t.Fatalf("paired chain or FEC mismatch: server %v %d/%d client %v %d/%d", cfg.Server.FallbackTransports, cfg.Server.DataShards, cfg.Server.ParityShards, other.Client.FallbackTransports, other.Client.DataShards, other.Client.ParityShards)
	}
}
