package manage

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/app"
)

func TestBrandedSetupLinksKeepLegacyPayload(t *testing.T) {
	branded, err := sampleLink().Encode()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(branded, brandedShareScheme+shareVersion2+".") {
		t.Fatal("new setup links must use SoberLinkPack branding")
	}
	legacy := normalizeShareScheme(branded)
	if !strings.HasPrefix(legacy, shareScheme+shareVersion2+".") ||
		strings.TrimPrefix(legacy, shareScheme) != strings.TrimPrefix(branded, brandedShareScheme) {
		t.Fatal("only the scheme may change; v0.5.8 peers need the original payload")
	}
	want, err := DecodeShareLink(legacy)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeShareLink(branded)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("branded alias changed paired settings", err)
	}
	cut := len(branded) / 2
	if got := FindSetupLink("Setup:\n'" + branded[:cut] + "\n" + branded[cut:] + "'\nthanks"); got != legacy {
		t.Fatal("pasted wrapped branded link was not normalized")
	}
	if got := FindSetupLink(legacy + "\n" + branded); got != legacy {
		t.Fatal("pasted earlier legacy link was replaced")
	}
	for _, link := range []string{branded, legacy} {
		if _, err := DecodeShareLink(link[:len(link)-5]); err == nil {
			t.Fatal("truncated payload accepted")
		}
	}
	test := (ConnTestLink{Host: "127.0.0.1", Coord: 40001, Tok: ctNewSecret()}).Short()
	alias := brandedShareScheme + strings.TrimPrefix(test, shareScheme)
	a, err := parseConnTestLink(test)
	b, newErr := parseConnTestLink(alias)
	if err != nil || newErr != nil || !reflect.DeepEqual(a, b) || !IsConnTestLink(alias) {
		t.Fatalf("diagnostic alias changed payload: %v / %v", err, newErr)
	}
	if _, err := DecodeShareLink(alias); err == nil {
		t.Fatal("a diagnostic link must not become a setup link")
	}
}

func TestBrandedSetupLinkPanelAndInstallCommand(t *testing.T) {
	for _, kind := range []string{"direct", "reverse"} {
		t.Run(kind, func(t *testing.T) {
			transport := "wssmux"
			if kind == "direct" {
				transport = "pck"
			}
			l := ShareLink{Kind: kind, From: "iran", Name: "link-test", Tr: transport,
				Host: "192.0.2.10", Port: "443", Tok: "test-token", Ports: "443"}
			raw, err := l.Encode()
			if err != nil {
				t.Fatal(err)
			}
			info, err := DescribeSetupLink(l.Name, l.Host, raw)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(info.Link, brandedShareScheme) || info.Link != raw ||
				!strings.Contains(info.Apply, "'"+raw+"'") || !strings.Contains(info.Install, "'"+raw+"'") {
				t.Fatal("panel and installation commands disagree with exported link")
			}
			for _, input := range []string{raw, normalizeShareScheme(raw)} {
				decoded, err := DecodeShareLink(input)
				if err != nil || decoded.Tok != l.Tok || decoded.Kind != l.Kind || decoded.Host != l.Host {
					t.Fatalf("setup link changed paired settings: %v", err)
				}
			}
		})
	}
}

// A branding-only update is intentionally a zero-data migration. A TOML file
// already valid in v0.5.8 and other persisted files must not be rewritten.
func TestBrandingMigrationKeepsInstalledFiles(t *testing.T) {
	withTempConfigDir(t)
	dir := t.TempDir()
	files := map[string]string{
		"active.toml":        "[server]\n# operator comment\ntransport = \"quic\"\ntoken = \"existing-token\"\nfallback_transports = [\"wss\"]\n",
		"stopped.toml":       "[client]\ntransport = \"tcp\"\ntoken = \"other-token\"\n",
		"mimic/active.json":  "{\"role\":\"iran\",\"foreign_nodes\":[{\"auth_token\":\"unchanged\"}]}",
		"mimic/stopped.json": "{\"role\":\"foreign\",\"auth_token\":\"unchanged\"}",
		"webui.json":         "{\"https\":false}",
		"telegram.json":      "{\"token\":\"test-only\"}",
		"cert.pem":           "fixture-certificate",
		"key.pem":            "fixture-private-key",
	}
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), app.TunnelConfigMode); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if n := migrateConfigsIn(dir, func(string) {}); n != 0 {
			t.Fatalf("already migrated files changed on pass %d: %d", i, n)
		}
		for name, body := range files {
			path := filepath.Join(dir, name)
			b, err := os.ReadFile(path)
			if err != nil || string(b) != body {
				t.Fatalf("installed file %s lost or changed: %v", name, err)
			}
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != app.TunnelConfigMode {
				t.Fatalf("installed mode changed: %s (%v)", name, err)
			}
		}
	}
}
