package mimicmgr

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestUpdateRecoversFailedActiveInstance(t *testing.T) {
	m := testManager(t)
	ctx := context.Background()
	if err := os.MkdirAll(m.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"live", "off"} {
		if err := os.WriteFile(m.configPath(name), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	active := true
	attempts := 0
	m.Run = func(_ context.Context, bin string, args ...string) ([]byte, error) {
		if bin != "systemctl" {
			return nil, nil
		}
		switch args[0] {
		case "is-active":
			if active && args[1] == m.unit("live") {
				return []byte("active"), nil
			}
			return []byte("inactive"), errors.New("inactive")
		case "restart":
			if args[1] != m.unit("live") {
				t.Fatal("started stopped instance")
			}
			attempts++
			active = attempts > 1
			if !active {
				return nil, errors.New("new binary failed")
			}
		}
		return nil, nil
	}
	names, err := m.ActiveNames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if failed := m.RestartCaptured(ctx, names); len(failed) != 1 {
		t.Fatal("expected failed update")
	}
	m.RestartCaptured(ctx, names)
	if !active || attempts != 2 {
		t.Fatalf("rollback left live instance down, attempts=%d", attempts)
	}
}

func TestUpdateLocalReadinessIgnoresRemote(t *testing.T) {
	m := testManager(t)
	m.Binary = filepath.Join(t.TempDir(), "sober-tunnel")
	if err := os.WriteFile(m.nativeBinary(), nil, 0700); err != nil {
		t.Fatal(err)
	}
	socket, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	writeHub(t, m, socket.Addr().(*net.TCPAddr).Port)
	m.Run = func(context.Context, string, ...string) ([]byte, error) { return []byte("active"), nil }
	if err := m.LocalReady(context.Background(), "hub"); err != nil {
		t.Fatal(err)
	}
	socket.Close()
	if err := m.LocalReady(context.Background(), "hub"); err == nil {
		t.Fatal("active unit without local listener accepted")
	}
}
