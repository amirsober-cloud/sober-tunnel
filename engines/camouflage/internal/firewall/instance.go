package firewall

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

type manifest struct {
	Config [32]byte
	Rules  []permit
}
type permit struct {
	Family string
	Port   int
}
type command func(string, ...string) error

func runTable(bin string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, bin, args...).Run()
}

func applyPermit(run command, owner string, p permit, add bool) error {
	if (p.Family != "iptables" && p.Family != "ip6tables") || p.Port < 1 || p.Port > 65535 {
		return errors.New("invalid managed firewall entry")
	}
	port := strconv.Itoa(p.Port)
	rule := []string{"INPUT", "-p", "tcp", "--dport", port, "-m", "comment", "--comment", "sober-mimic-" + owner + "-tcp-" + port, "-j", "ACCEPT"}
	call := func(op string) error { return run(p.Family, append([]string{"-w", "5", op}, rule...)...) }
	for tries := 0; tries < 32; tries++ {
		err := call("-C")
		if err != nil {
			var status interface{ ExitCode() int }
			if !errors.As(err, &status) || status.ExitCode() != 1 {
				return err
			}
			if !add {
				return nil
			}
			return call("-I")
		}
		if add {
			return nil
		}
		if err := call("-D"); err != nil {
			return err
		}
	}
	return errors.New("too many duplicate managed rules")
}

func syncPermits(run command, path string, entries []permit, add bool) error {
	owner := fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.Clean(path))))[:24]
	var failures []error
	for _, p := range entries {
		if err := applyPermit(run, owner, p, add); err != nil {
			failures = append(failures, fmt.Errorf("%s tcp/%d: %w", p.Family, p.Port, err))
			if add {
				break
			}
		}
	}
	return errors.Join(failures...)
}

// SyncInstance only replays ports explicitly approved for this config.
// The manifest survives a stop, but no listener rule should survive it.
func SyncInstance(path string, add bool) error {
	data, err := os.ReadFile(path + ".fw")
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var saved manifest
	if err = json.Unmarshal(data, &saved); err != nil {
		return err
	}
	entries := saved.Rules
	if add {
		cfg, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if sha256.Sum256(cfg) != saved.Config {
			return syncPermits(runTable, path, entries, false)
		}
	}
	if err = syncPermits(runTable, path, entries, add); err != nil && add {
		return errors.Join(err, syncPermits(runTable, path, entries, false))
	}
	return err
}

// OpenInstance leaves administrator-managed ufw and firewalld operations
// on their existing path. Never take ownership of untagged rules.
func OpenInstance(path string, ports []int) (bool, error) {
	if path == "" || ufwActive() || firewalldActive() {
		return false, nil
	}
	var entries []permit
	for _, bin := range []string{"iptables", "ip6tables"} {
		restrictive, err := iptablesRestrictive(bin)
		if err != nil {
			return true, err
		}
		if restrictive {
			seen := map[int]bool{}
			for _, port := range ports {
				if !seen[port] {
					entries = append(entries, permit{bin, port})
					seen[port] = true
				}
			}
		}
	}
	if len(entries) == 0 {
		return false, nil
	}
	cfg, err := os.ReadFile(path)
	if err != nil {
		return true, err
	}
	data, err := json.Marshal(manifest{Config: sha256.Sum256(cfg), Rules: entries})
	if err != nil {
		return true, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".rules-*")
	if err != nil {
		return true, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return true, err
	}
	if err = SyncInstance(path, false); err != nil {
		return true, err
	}
	if err = os.Rename(tmp.Name(), path+".fw"); err != nil {
		return true, err
	}
	return true, SyncInstance(path, true)
}
