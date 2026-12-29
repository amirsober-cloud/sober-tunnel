package manage

import (
	"crypto/ed25519"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/app"
)

// Opt-in check against published artifacts; never installs or restarts services.
func TestPublishedReleaseSignatureAndArchive(t *testing.T) {
	tag := os.Getenv("RELEASE_VERIFICATION_TAG")
	if tag == "" {
		t.Skip("set RELEASE_VERIFICATION_TAG for the published-release check")
	}
	key := os.Getenv("RELEASE_PUBLIC_KEY")
	if key == "" {
		t.Fatal("published-release verification requires the pinned public key")
	}
	restore := withReleaseKey(t, key)
	defer restore()
	asset := app.AssetName()
	sums, want, err := fetchChecksums(tag, asset)
	if err != nil || want == "" {
		t.Fatalf("published checksums: %q %v", want, err)
	}
	if err := verifyChecksumSignature(tag, sums); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Get(repoURL() + "/releases/download/" + tag + "/" + asset)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("archive download: %s", resp.Status)
	}
	path := filepath.Join(t.TempDir(), asset)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	_, copyErr := io.Copy(f, io.LimitReader(resp.Body, 256<<20))
	closeErr := f.Close()
	if copyErr != nil {
		t.Fatal(copyErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	if err := verifyChecksum(path, want); err != nil {
		t.Fatal(err)
	}
}

// Verify bytes retrieved through an authorized release download, including
// private drafts. No token is exposed to the updater or stored on a host.
func TestDownloadedReleaseSignatureAndArchives(t *testing.T) {
	dir := os.Getenv("RELEASE_VERIFICATION_DIR")
	if dir == "" {
		t.Skip("set RELEASE_VERIFICATION_DIR for authenticated release validation")
	}
	tag := os.Getenv("RELEASE_VERIFICATION_TAG")
	if tag == "" {
		t.Fatal("release verification requires the exact tag")
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("RELEASE_PUBLIC_KEY")))
	if err != nil || len(key) != ed25519.PublicKeySize {
		t.Fatal("a valid pinned Ed25519 public key is required")
	}
	sums, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	sig, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS.sig"))
	if err != nil {
		t.Fatal(err)
	}
	if err = checkReleaseSignature(key, tag, sums, sig); err != nil {
		t.Fatal(err)
	}
	for _, asset := range []string{"sober-tunnel_linux_amd64.tar.gz", "sober-tunnel_linux_arm64.tar.gz"} {
		want := hashFor(string(sums), asset)
		if want == "" {
			t.Fatalf("signed checksums omit %s", asset)
		}
		if err = verifyChecksum(filepath.Join(dir, asset), want); err != nil {
			t.Fatalf("%s: %v", asset, err)
		}
		t.Logf("verified signed archive %s", asset)
	}
}
