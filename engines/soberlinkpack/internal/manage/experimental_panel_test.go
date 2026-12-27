package manage

import (
	"github.com/BurntSushi/toml"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/config"
	"testing"
)

func TestPanelExperimentalTransportRoundTrip(t *testing.T) {
	for _, name := range []string{"sudoku", "ledger", "tide", "chameleon"} {
		t.Run(name, func(t *testing.T) {
			s, err := specFromNew(NewTunnel{Role: "server", Transport: name, Name: "demo", TunnelPort: "2083", Ports: "18080=127.0.0.1:8081", Token: "a-long-enough-token-for-the-test"})
			if err != nil {
				t.Fatal(err)
			}
			var cfg config.Config
			if _, err := toml.Decode(s.Render(), &cfg); err != nil {
				t.Fatal(err)
			}
			if cfg.Server.Transport != config.TCPMUX || cfg.Server.EncryptionMode() != name {
				t.Fatalf("incorrect server mode %s", cfg.Server.EncryptionMode())
			}
			raw, err := shareLinkOf("demo", "203.0.113.1", cfg)
			if err != nil {
				t.Fatal(err)
			}
			link, err := DecodeShareLink(raw)
			if err != nil {
				t.Fatal(err)
			}
			other := reverseClientFromLink(link, "203.0.113.1")
			if selectedTransport(other) != name || linkTransport(link) != name {
				t.Fatal("setup link changed the transport")
			}
			if changed, err := (TunnelEdit{Transport: name}).editTransport(&s); changed || err != nil {
				t.Fatalf("unchanged edit: %v %v", changed, err)
			}
			if err := switchTransport(&s, "tcpmux"); err != nil || s.Encryption.Encrypted() {
				t.Fatalf("switch back to TCP Mux: %v", err)
			}
		})
	}
}

func TestSetupLinkUpdatesEncryptionWithoutChangingLocalRoute(t *testing.T) {
	local := TunnelSpec{Role: "client", Interface: "test0", Proxy: "local-proxy"}
	for _, mode := range []string{"sudoku", "ledger", "tide", "chameleon", ""} {
		link := ShareLink{Kind: "reverse", From: "iran", Tr: "tcpmux", Port: "443", Enc: mode}
		paired := reverseClientFromLink(link, "203.0.113.1")
		syncWireSettings(&local, paired, link, "203.0.113.1")
		if local.Encryption.Encryption != mode || local.Interface != "test0" || local.Proxy != "local-proxy" {
			t.Fatalf("incorrect update for %q", mode)
		}
	}
}

func TestXDISetupLinkPreservesCustomFEC(t *testing.T) {
	var c config.Config
	c.Server.BindAddr = ":443"
	c.Server.Transport = config.XDI
	c.Server.Token = "example-key-for-link-round-trip"
	c.Server.DataShards = 18
	c.Server.ParityShards = 7
	raw, err := shareLinkOf("demo", "203.0.113.1", c)
	if err != nil {
		t.Fatal(err)
	}
	l, err := DecodeShareLink(raw)
	if err != nil {
		t.Fatal(err)
	}
	s := reverseClientFromLink(l, l.Host)
	if s.KCPDataShards != 18 || s.KCPParityShards != 7 {
		t.Fatalf("unexpected FEC %d/%d", s.KCPDataShards, s.KCPParityShards)
	}
}
