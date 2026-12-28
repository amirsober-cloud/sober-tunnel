// Package mimicmgr manages isolated Camouflage engines beneath the sober-tunnel
// control plane. It never changes SSH, firewall rules, or the host default route.
package mimicmgr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/telemetry"
)

var validName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$`)

type Runner func(context.Context, string, ...string) ([]byte, error)

type Manager struct {
	Dir, UnitDir, Binary string
	Run                  Runner
	mu                   sync.Mutex
}

type HubStatus = telemetry.HubStatus
type LiveCounters struct {
	Hub       *HubStatus `json:"hub,omitempty"`
	AgeMs     int64      `json:"ageMs"`
	Sent      uint64     `json:"sent"`
	Received  uint64     `json:"received"`
	Timestamp int64      `json:"timestamp"`
	Started   int64      `json:"started"`
}
type Instance struct {
	Failed bool          `json:"failed,omitempty"`
	Live   *LiveCounters `json:"live,omitempty"`
	Name   string        `json:"name"`
	Role   string        `json:"role"`
	Active bool          `json:"active"`
}

func New(dir, units, binary string) *Manager {
	return &Manager{Dir: dir, UnitDir: units, Binary: binary, Run: func(ctx context.Context, bin string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, bin, args...).CombinedOutput()
	}}
}

func CheckName(name string) error {
	if !validName.MatchString(name) {
		return errors.New("name must be 1-48 letters, digits, underscores or hyphens, starting with a letter or digit")
	}
	return nil
}

func (m *Manager) configPath(name string) string { return filepath.Join(m.Dir, name+".json") }
func (m *Manager) unit(name string) string       { return "sober-mimic-" + name + ".service" }
func (m *Manager) command(ctx context.Context, bin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return m.Run(ctx, bin, args...)
}

func atomicWrite(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".sober-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (m *Manager) List(ctx context.Context) ([]Instance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	items := []Instance{}
	entries, err := os.ReadDir(m.Dir)
	if os.IsNotExist(err) {
		return items, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".json")
		if CheckName(name) != nil {
			continue
		}
		data, err := os.ReadFile(m.configPath(name))
		if err != nil {
			return nil, err
		}
		var cfg struct {
			Role string `json:"role"`
		}
		if err := json.Unmarshal(data, &cfg); err != nil {
			return nil, fmt.Errorf("invalid saved instance %s", name)
		}
		out, err := m.command(ctx, "systemctl", "is-active", m.unit(name))
		item := Instance{Failed: strings.TrimSpace(string(out)) == "failed", Name: name, Role: cfg.Role, Active: err == nil && strings.TrimSpace(string(out)) == "active"}
		if item.Active {
			var counters LiveCounters
			if raw, err := m.Traffic(name); err == nil && json.Unmarshal(raw, &counters) == nil && counters.Timestamp > 0 {
				counters.AgeMs = time.Now().UnixMilli() - counters.Timestamp
				item.Live = &counters
			}
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, nil
}

// Read returns credentials and must only be exposed to panel administrators.
func (m *Manager) Read(name string) (json.RawMessage, error) {
	if err := CheckName(name); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return os.ReadFile(m.configPath(name))
}

// Save validates using the actual engine, then installs config and unit together.
// A running instance must be stopped before editing, so failed edits cannot
// leave live state and persisted state disagreeing.
func (m *Manager) Save(ctx context.Context, name string, data json.RawMessage) error {
	return m.SaveWithRollback(ctx, name, data, false)
}

// SaveWithRollback optionally undoes a new installation if systemd rejects
// the initial start. Existing instances keep their last saved settings.
func (m *Manager) SaveWithRollback(ctx context.Context, name string, data json.RawMessage, rollback bool) error {
	if err := CheckName(name); err != nil {
		return err
	}
	if len(data) == 0 || len(data) > 64<<10 || !json.Valid(data) {
		return errors.New("configuration must be a JSON object under 64 KiB")
	}
	var cfg struct {
		Role string `json:"role"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil || (cfg.Role != "iran" && cfg.Role != "foreign") {
		return errors.New("role must be iran or foreign")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if out, err := m.command(ctx, "systemctl", "is-active", m.unit(name)); err == nil && strings.TrimSpace(string(out)) == "active" {
		return errors.New("stop this instance before editing its configuration")
	}
	if err := os.MkdirAll(m.Dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(m.Dir, ".validate-*.json")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if out, err := m.command(ctx, m.nativeBinary(), "--check-config", "--config", tmp); err != nil {
		// Engine validation messages contain field names, never config values.
		msg := strings.TrimSpace(string(out))
		if len(msg) > 512 {
			msg = msg[:512]
		}
		return fmt.Errorf("engine rejected configuration: %s (%w)", msg, err)
	}
	unitPath := filepath.Join(m.UnitDir, m.unit(name))
	if err := guardConfig(m.configPath(name), tmp); err != nil {
		return err
	}
	oldConfig, cfgErr := os.ReadFile(m.configPath(name))
	oldUnit, unitErr := os.ReadFile(unitPath)
	if cfgErr != nil && !os.IsNotExist(cfgErr) {
		return cfgErr
	}
	if unitErr != nil && !os.IsNotExist(unitErr) {
		return unitErr
	}
	if err := m.clearManagedPorts(ctx, name, false); err != nil {
		return err
	}
	if err := atomicWrite(m.configPath(name), data, 0600); err != nil {
		return err
	}
	if err := atomicWrite(unitPath, []byte(m.UnitFor(name)), 0644); err != nil {
		return errors.Join(err, restoreFile(m.configPath(name), oldConfig, cfgErr, 0600))
	}
	if _, err := m.command(ctx, "systemctl", "daemon-reload"); err != nil {
		configRestore := restoreFile(m.configPath(name), oldConfig, cfgErr, 0600)
		unitRestore := restoreFile(unitPath, oldUnit, unitErr, 0644)
		_, reloadErr := m.command(context.Background(), "systemctl", "daemon-reload")
		if reloadErr != nil {
			reloadErr = fmt.Errorf("rollback systemd reload failed: %w", reloadErr)
		}
		return errors.Join(fmt.Errorf("systemd reload failed: %w", err), configRestore, unitRestore, reloadErr)
	}
	if os.IsNotExist(cfgErr) {
		// Start only newly created instances. Editing a deliberately stopped
		// instance must not unexpectedly bring it online.
		if _, err := m.command(ctx, "systemctl", "enable", "--now", m.unit(name)); err != nil {
			if !rollback {
				return fmt.Errorf("configuration saved, but automatic start failed; use Start or Logs for this instance: %w", err)
			}
			failure := fmt.Errorf("automatic start failed: %w", err)
			// A pre-existing unit may have been enabled by its owner. Never disable
			// or remove it as part of undoing a failed first start.
			if !os.IsNotExist(unitErr) {
				return errors.Join(failure, errors.New("pre-existing unit and configuration retained for manual recovery"))
			}
			cleanup, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			if _, stopErr := m.command(cleanup, "systemctl", "disable", "--now", m.unit(name)); stopErr != nil {
				return errors.Join(failure, fmt.Errorf("rollback could not disable service, files retained: %w", stopErr))
			}
			if restoreErr := restoreFile(unitPath, oldUnit, unitErr, 0644); restoreErr != nil {
				return errors.Join(failure, restoreErr)
			}
			configErr := restoreFile(m.configPath(name), oldConfig, cfgErr, 0600)
			_, reloadErr := m.command(cleanup, "systemctl", "daemon-reload")
			if configErr != nil || reloadErr != nil {
				return errors.Join(failure, errors.New("automatic rollback incomplete"), configErr, reloadErr)
			}
			return fmt.Errorf("%w (new service and configuration removed)", failure)
		}
	}
	return nil
}

func restoreFile(path string, data []byte, readErr error, mode os.FileMode) error {
	var err error
	if readErr == nil {
		err = atomicWrite(path, data, mode)
	} else {
		err = os.Remove(path)
		if os.IsNotExist(err) {
			return nil
		}
	}
	if err != nil {
		return fmt.Errorf("rollback of %s failed: %w", filepath.Base(path), err)
	}
	return nil
}

func (m *Manager) UnitFor(name string) string {
	// Paths are controlled by the installation. Quote systemd arguments and
	// escape specifier/environment expansion, independently of shell quoting.
	quote := func(s string) string {
		s = strings.ReplaceAll(s, "%", "%%")
		s = strings.ReplaceAll(s, "$", "$$")
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
	}
	return fmt.Sprintf("[Unit]\nDescription=sober-tunnel camouflage (%s)\nAfter=network-online.target\nWants=network-online.target\nStartLimitIntervalSec=0\n\n[Service]\nType=simple\nExecStartPre=%s --instance-firewall=start --config %s\nExecStart=%s --foreground --config %s\nExecStopPost=%s --instance-firewall=stop --config %s\nRestart=always\nRestartSec=5\nTimeoutStopSec=30\nLimitNOFILE=1048576\nUMask=0077\n\n[Install]\nWantedBy=multi-user.target\n", name, quote(m.nativeBinary()), quote(m.configPath(name)), quote(m.nativeBinary()), quote(m.configPath(name)), quote(m.nativeBinary()), quote(m.configPath(name)))
}

func (m *Manager) clearManagedPorts(ctx context.Context, name string, forget bool) error {
	path := m.configPath(name)
	if _, err := os.Stat(path + ".fw"); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	if _, err := m.command(ctx, m.nativeBinary(), "--instance-firewall=stop", "--config", path); err != nil {
		return fmt.Errorf("managed firewall cleanup failed for %s: %w", name, err)
	}
	if forget {
		return os.Remove(path + ".fw")
	}
	return nil
}

func (m *Manager) Action(ctx context.Context, name, action string) error {
	if err := CheckName(name); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := os.Stat(m.configPath(name)); err != nil {
		return err
	}
	var args []string
	switch action {
	case "start":
		args = []string{"enable", "--now", m.unit(name)}
	case "stop":
		args = []string{"disable", "--now", m.unit(name)}
	case "restart":
		if _, err := m.command(ctx, "systemctl", "enable", m.unit(name)); err != nil {
			return fmt.Errorf("cannot enable instance at boot: %w", err)
		}
		args = []string{"restart", m.unit(name)}
	case "delete":
		if _, err := m.command(ctx, "systemctl", "disable", "--now", m.unit(name)); err != nil {
			return fmt.Errorf("cannot stop instance: %w", err)
		}
		if err := m.clearManagedPorts(ctx, name, true); err != nil {
			return err
		}
		if err := os.Remove(filepath.Join(m.UnitDir, m.unit(name))); err != nil && !os.IsNotExist(err) {
			return err
		}
		if _, err := m.command(ctx, "systemctl", "daemon-reload"); err != nil {
			return fmt.Errorf("systemd reload failed: %w", err)
		}
		return os.Remove(m.configPath(name))
	default:
		return errors.New("unknown action")
	}
	if action == "start" || action == "restart" {
		if out, err := m.command(ctx, m.nativeBinary(), "--check-config", "--config", m.configPath(name)); err != nil {
			message := strings.TrimSpace(string(out))
			if len(message) > 512 {
				message = message[:512]
			}
			return fmt.Errorf("cannot start invalid configuration: %s", message)
		}
	}
	if action == "start" || action == "restart" {
		if err := atomicWrite(filepath.Join(m.UnitDir, m.unit(name)), []byte(m.UnitFor(name)), 0644); err != nil {
			return fmt.Errorf("cannot update service unit: %w", err)
		}
		if _, err := m.command(ctx, "systemctl", "daemon-reload"); err != nil {
			return fmt.Errorf("cannot reload service unit: %w", err)
		}
	}
	if _, err := m.command(ctx, "systemctl", args...); err != nil {
		return fmt.Errorf("service %s failed: %w", action, err)
	}
	if action == "stop" {
		return m.clearManagedPorts(ctx, name, false)
	}
	return nil
}

func (m *Manager) Logs(ctx context.Context, name string) (string, error) {
	if err := CheckName(name); err != nil {
		return "", err
	}
	if _, err := os.Stat(m.configPath(name)); err != nil {
		return "", err
	}
	out, err := m.command(ctx, "journalctl", "--unit", m.unit(name), "--lines", "150", "--no-pager", "--output", "short-iso")
	return string(out), err
}
