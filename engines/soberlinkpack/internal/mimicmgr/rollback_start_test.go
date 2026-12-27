package mimicmgr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFailedFirstStartRollsBackOnlyNewService(t *testing.T) {
	for _, failStop := range []bool{false, true} {
		m := testManager(t)
		startErr := errors.New("failed start")
		stopErr := errors.New("failed disable")
		reloads := 0
		m.Run = func(ctx context.Context, bin string, args ...string) ([]byte, error) {
			if bin == "systemctl" {
				switch args[0] {
				case "enable":
					return nil, startErr
				case "disable":
					if failStop {
						return nil, stopErr
					}
				case "daemon-reload":
					reloads++
				}
			}
			return nil, nil
		}
		err := m.SaveWithRollback(context.Background(), "example", []byte(`{"role":"iran"}`), true)
		if !errors.Is(err, startErr) || errors.Is(err, stopErr) != failStop {
			t.Fatal(err)
		}
		for _, path := range []string{m.configPath("example"), filepath.Join(m.UnitDir, m.unit("example"))} {
			_, e := os.Stat(path)
			if failStop && e != nil || !failStop && !os.IsNotExist(e) {
				t.Fatalf("file %s after rollback: %v", path, e)
			}
		}
		if !failStop && reloads != 2 {
			t.Fatal(reloads)
		}
	}
}
