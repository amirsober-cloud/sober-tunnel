package config

import (
	"fmt"
	"net"
	"strings"
)

// NextFreeTun assigns this hub's next unused TUN interface name and /24, so multiple
// foreign nodes each get a distinct interface + subnet (camouflage0/10.200.0.1/24,
// camouflage1/10.200.1.1/24, ...) and never collide with each other OR with the hub's
// existing LAN/interface subnets. The .1 host is the node's gateway IP. The range is
// hub-local only (the foreign never sees it); it is still overridable at setup.
func NextFreeTun(cfg *AppConfig) (name, addr string) {
	used := map[int]bool{}
	for _, n := range cfg.ForeignNodes {
		var idx int
		if _, err := fmt.Sscanf(n.TunName, "camouflage%d", &idx); err == nil {
			used[idx] = true
		}
	}
	// Avoid overlapping any subnet already present on this host.
	var local []*net.IPNet
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil {
				local = append(local, ipnet)
			}
		}
	}
	conflicts := func(i int) bool {
		gw := net.IPv4(10, 200, byte(i), 1)
		for _, ln := range local {
			if ln.Contains(gw) {
				return true
			}
		}
		return false
	}
	for idx := 0; idx < 250; idx++ {
		if !used[idx] && !conflicts(idx) {
			return fmt.Sprintf("camouflage%d", idx), fmt.Sprintf("10.200.%d.1/24", idx)
		}
	}
	return "camouflage0", "10.200.0.1/24" // fallback (extremely unlikely to be reached)
}

// DetectLANInterface picks the primary non-loopback, non-TUN interface that is up
// (usually "eth0" inside a container).
func DetectLANInterface(tunName string) (string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	for _, ifi := range ifaces {
		if ifi.Flags&net.FlagLoopback != 0 || ifi.Flags&net.FlagUp == 0 {
			continue
		}
		if ifi.Name == tunName || strings.HasPrefix(ifi.Name, "camouflage") {
			continue
		}
		if addrs, _ := ifi.Addrs(); len(addrs) > 0 {
			return ifi.Name, nil
		}
	}
	return "", fmt.Errorf("no eligible LAN interface found")
}
