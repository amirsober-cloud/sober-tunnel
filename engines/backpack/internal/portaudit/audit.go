package portaudit

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Row struct{ Kind, Endpoint, Owner, Review string }
type Report struct {
	Rows     []Row
	Warnings []string
}

var process = regexp.MustCompile(`\("([^"]+)",pid=(\d+)`)
var service = regexp.MustCompile(`/([\w.@-]+\.service)(?:/|$|\n)`)
var tag = regexp.MustCompile(` --comment "?(?:sober-mimic-([a-f0-9]{24})-tcp-(\d+)|backpack-l3 ([\w.@-]+)|backpack-pck-(?:[a-f0-9]{8}-)?([0-9:]+))"?(?: |$)`)

func Scan(ctx context.Context, dir string) Report {
	r := Report{Rows: []Row{}, Warnings: []string{}}
	read := func(name string, args ...string) (string, bool) {
		c, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		data, err := exec.CommandContext(c, name, args...).Output()
		if err != nil {
			r.Warnings = append(r.Warnings, name+" unavailable or access denied")
			return "", false
		}
		return string(data), true
	}
	configs := map[string]string{}
	approved := map[string]map[string]bool{}
	files, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		configs = nil
		r.Warnings = append(r.Warnings, "Configuration list unavailable")
	}
	for _, f := range files {
		if configs != nil && !f.IsDir() && strings.HasSuffix(f.Name(), ".json") && !strings.HasSuffix(f.Name(), ".traffic.json") {
			key := fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.Join(dir, f.Name()))))[:24]
			approved[key] = r.permits(filepath.Join(dir, f.Name()))
			configs[key] = "sober-mimic-" + strings.TrimSuffix(f.Name(), ".json") + ".service"
		}
	}
	interfaces := map[string]bool{}
	nets, err := net.Interfaces()
	if err != nil {
		interfaces = nil
		r.Warnings = append(r.Warnings, "Interface list unavailable")
	} else {
		for _, i := range nets {
			interfaces[i.Name] = true
		}
	}
	sockets, ok := read("ss", "-H", "-lntup")
	listeners := r.sockets(sockets, configs)
	if !ok {
		listeners = nil
	}
	for _, cmd := range []string{"iptables-save", "ip6tables-save"} {
		data, ok := read(cmd)
		if ok {
			r.rules(cmd, data, listeners, configs, interfaces, approved)
		}
	}
	return r
}

func (r *Report) sockets(data string, configs map[string]string) map[string]map[string]bool {
	known := map[string]bool{}
	for _, unit := range configs {
		known[unit] = true
	}
	listeners := map[string]map[string]bool{}
	for _, line := range strings.Split(data, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) < 5 || !strings.Contains(f[4], ":") {
			r.Warnings = append(r.Warnings, "Incomplete socket data")
			listeners = nil
			continue
		}
		address := f[4]
		port := address[strings.LastIndexByte(address, ':')+1:]
		var units map[string]bool
		if listeners != nil && strings.HasPrefix(f[0], "tcp") {
			if listeners[port] == nil {
				listeners[port] = map[string]bool{}
			}
			units = listeners[port]
		}
		owners := process.FindAllStringSubmatch(line, -1)
		if len(owners) == 0 {
			if units != nil {
				units[""] = true
			}
			r.Rows = append(r.Rows, Row{f[0], address, "Owner unavailable", ""})
		}
		for _, m := range owners {
			path := "/proc/" + m[2]
			cg, _ := os.ReadFile(path + "/cgroup")
			unit := ""
			if match := service.FindSubmatch(cg); match != nil {
				unit = string(match[1])
			}
			if units != nil {
				units[unit] = true
			}
			owner := strings.TrimSpace(m[1] + " PID " + m[2] + " " + unit)
			review := ""
			if configs != nil && strings.HasPrefix(unit, "sober-mimic-") && !known[unit] {
				review = "Service without configuration"
			}
			if exe, err := os.Readlink(path + "/exe"); err == nil && strings.HasSuffix(exe, " (deleted)") {
				review = "Process still uses removed executable"
			}
			r.Rows = append(r.Rows, Row{f[0], address, owner, review})
		}
	}
	return listeners
}

func (r *Report) rules(source, data string, listeners map[string]map[string]bool, configs map[string]string, interfaces map[string]bool, approved map[string]map[string]bool) {
	seen := map[string]bool{}
	table := ""
	for _, line := range strings.Split(data, "\n") {
		if strings.HasPrefix(line, "*") {
			table = line[1:]
			continue
		}
		if !strings.HasPrefix(line, "-A ") {
			continue
		}
		m := tag.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		row := Row{Kind: source + " " + table + " " + strings.Fields(line)[1]}
		switch {
		case m[1] != "":
			row.Endpoint = "tcp " + m[2]
			row.Owner = configs[m[1]]
			units := listeners[m[2]]
			switch {
			case row.Owner == "":
				row.Owner = "Camouflage (unknown)"
				if configs != nil {
					row.Review = "Configuration missing"
				}
			case approved[m[1]] != nil && !approved[m[1]][source+" "+m[2]]:
				row.Review = "Outside current firewall approval"
			case listeners != nil && len(units) == 0:
				row.Review = "No TCP listener"
			case len(units) > 0 && !units[""] && !units[row.Owner]:
				row.Review = "Different service on port"
			}
		case m[3] != "":
			row.Endpoint = m[3]
			row.Owner = "L3"
			if interfaces != nil && !interfaces[m[3]] {
				row.Review = "Interface missing"
			}
		default:
			row.Endpoint = m[4]
			row.Owner = "PCK (raw socket)"
		}
		key := table + " " + line
		if seen[key] {
			row.Review = "Duplicate rule"
		}
		seen[key] = true
		r.Rows = append(r.Rows, row)
	}
}

// Match the per-instance approval format written by camouflage/internal/firewall.
func (r *Report) permits(path string) map[string]bool {
	allow := map[string]bool{}
	data, err := os.ReadFile(path + ".fw")
	if os.IsNotExist(err) {
		return allow
	}
	var saved struct {
		Config [32]byte
		Rules  []struct {
			Family string
			Port   int
		}
	}
	if err != nil || json.Unmarshal(data, &saved) != nil {
		r.Warnings = append(r.Warnings, "Cannot read firewall approval for "+filepath.Base(path))
		return nil
	}
	cfg, err := os.ReadFile(path)
	if err != nil {
		r.Warnings = append(r.Warnings, "Cannot verify "+filepath.Base(path))
		return nil
	}
	if saved.Config == sha256.Sum256(cfg) {
		for _, rule := range saved.Rules {
			allow[fmt.Sprintf("%s-save %d", rule.Family, rule.Port)] = true
		}
	}
	return allow
}
