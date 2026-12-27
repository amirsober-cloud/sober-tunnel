// Package portguard checks new local TCP listeners before a configuration is saved.
package portguard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/app"
)

const File = app.ConfigDir + "/reserved-ports.json"

type Policy map[int]string

func Reserved() ([]int, error) {
	data, err := os.ReadFile(File)
	if os.IsNotExist(err) {
		return []int{}, nil
	}
	if err != nil {
		return nil, err
	}
	var ports []int
	if err = json.Unmarshal(data, &ports); err != nil {
		return nil, err
	}
	return ports, Validate(ports)
}
func Validate(ports []int) error {
	if len(ports) > 256 {
		return errors.New("reserve up to 256 individual TCP ports")
	}
	for _, p := range ports {
		if p < 1 || p > 65535 {
			return fmt.Errorf("invalid port %d", p)
		}
	}
	return nil
}
func Current() (Policy, error) {
	ports, err := Reserved()
	if err != nil {
		return nil, fmt.Errorf("read reserved ports: %w", err)
	}
	policy := Policy{}
	for _, p := range ports {
		policy[p] = "administrator"
	}
	var panel struct{ Port int }
	if b, err := os.ReadFile(app.WebUIConfig); err == nil {
		if err := json.Unmarshal(b, &panel); err != nil {
			return nil, fmt.Errorf("cannot verify panel port: invalid panel configuration: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("cannot verify panel port: %w", err)
	}
	if panel.Port == 0 {
		panel.Port = app.WebUIPort
	}
	policy[panel.Port] = "web panel"
	policy[22] = "SSH"
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if data, err := exec.CommandContext(ctx, "sshd", "-T").Output(); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 2 && fields[0] == "port" {
				if n, err := strconv.Atoi(fields[1]); err == nil && n > 0 && n <= 65535 {
					policy[n] = "SSH"
				}
			}
		}
	}
	if data, err := exec.CommandContext(ctx, "ss", "-Hlntp").Output(); err == nil {
		policy.detectSSH(data)
	}
	return policy, nil
}

// Check only new bindings. Unchanged listeners may belong to the running instance.
func Check(before, after []string) error {
	old := map[string]bool{}
	for _, a := range before {
		old[a] = true
	}
	var policy Policy
	for _, a := range after {
		if old[a] {
			continue
		}
		if policy == nil {
			var err error
			policy, err = Current()
			if err != nil {
				return err
			}
		}
		if err := policy.CheckAddress(a); err != nil {
			return err
		}
	}
	return nil
}
func (p Policy) CheckAddress(a string) error {
	_, port, err := net.SplitHostPort(a)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("invalid TCP listener %q", a)
	}
	if owner := p[n]; owner != "" {
		return fmt.Errorf("TCP port %d is protected by %s. Choose another local port", n, owner)
	}
	l, err := net.Listen("tcp", a)
	if err == nil {
		l.Close()
	} else if errors.Is(err, syscall.EADDRINUSE) || (runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(10048))) {
		return fmt.Errorf("TCP %s is already in use. Check Manage → Port owners", a)
	}
	return nil
}

func (policy Policy) detectSSH(data []byte) {
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) >= 4 && strings.Contains(line, `("sshd"`) {
			if _, p, err := net.SplitHostPort(f[3]); err == nil {
				n, _ := strconv.Atoi(p)
				policy[n] = "SSH"
			}
		}
	}
}
