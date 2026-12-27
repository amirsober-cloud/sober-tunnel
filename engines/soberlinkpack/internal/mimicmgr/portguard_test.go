package mimicmgr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuardCamouflageListeners(t *testing.T) {
	path := filepath.Join(t.TempDir(), "foreign.json")
	data := []byte(`{"role":"foreign","auth_token":"0123456789abcdef0123456789abcdef","mimics":[{"type":"ssh","port":22}]}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := guardConfig(path+".missing", path); err == nil || !strings.Contains(err.Error(), "SSH") {
		t.Fatalf("new SSH listener: %v", err)
	}
	if err := guardConfig(path, path); err != nil {
		t.Fatal(err)
	}
}
