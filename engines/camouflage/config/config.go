package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// AppConfig represents the root structure of the application configuration
type AppConfig struct {
	Role string `json:"role"` // "iran" or "foreign"

	// Foreign Node specific properties
	ForeignListenPort int    `json:"foreign_listen_port,omitempty"`
	AuthToken         string `json:"auth_token,omitempty"`
	// EgressIPMode controls how the foreign node dials the open internet:
	// "ipv4" (default, no v6 identity leak), "ipv6", or "dual". EgressBindIP
	// optionally pins the source IP on multi-IP servers.
	EgressIPMode string `json:"egress_ip_mode,omitempty"`
	EgressBindIP string `json:"egress_bind_ip,omitempty"`
	// DecoyPort is the local port the real sshd was relocated to; unauthorized
	// probes on the public listen port are proxied here. Default 2022.
	DecoyPort int `json:"decoy_port,omitempty"`
	// HTTPDecoyPort serves a plaintext Apache "It works" page so the server looks
	// like an ordinary web host to IP-reputation scanners. Default 80; a negative
	// value disables it.
	HTTPDecoyPort int `json:"http_decoy_port,omitempty"`
	// Domain, when set, makes the TLS mimic present a real Let's Encrypt certificate
	// for this domain (via ACME) instead of the self-signed cert — the strongest
	// defence against passive cert fingerprinting. Requires the domain's A/AAAA
	// records to point at this server. Empty = self-signed (still works, less safe).
	Domain string `json:"domain,omitempty"`
	// ACMEEmail is the optional Let's Encrypt account email (expiry notices).
	ACMEEmail string `json:"acme_email,omitempty"`
	// DecoyStyle selects the camouflage persona served to unauthorized probes:
	// "apache" (default, the Apache2 Ubuntu default page) or "directadmin" (a
	// DirectAdmin hosting box — "webserver is functioning normally" on the web ports
	// and the DirectAdmin panel on :2222).
	DecoyStyle string `json:"decoy_style,omitempty"`
	// Persona is the coherent server identity the foreign wears — "cpanel",
	// "directadmin", or "devops" — which determines the mimic set (SSH + 9). Empty
	// means a custom mimic set was chosen explicitly (via --mimics) rather than a
	// persona. Recorded so edit/status can show it and re-resolve it.
	Persona string `json:"persona,omitempty"`
	// Mimics lists the camouflage listeners the foreign runs (SSH, TLS, ...). If
	// empty, a single SSH listener is synthesized from ForeignListenPort/DecoyPort.
	Mimics []MimicListener `json:"mimics,omitempty"`

	// Iran Node specific properties
	ForeignNodes []ForeignNode `json:"foreign_nodes,omitempty"`
}

// MimicListener is one camouflage listener on the foreign node.
type MimicListener struct {
	Type       string `json:"type"`                  // "ssh" | "tls" | "smtp" | "imap"
	Port       int    `json:"port"`                  // public listen port
	Decoy      string `json:"decoy,omitempty"`       // decoy backend; "" = protocol default
	ServerName string `json:"server_name,omitempty"` // TLS SNI/CN (optional)
}

// Endpoint is one way the hub reaches a foreign node (a target port + mimic). A
// node's endpoints share one SOCKS port and one pool; the dialer spreads pipes
// across them with a fluctuating mimic distribution.
type Endpoint struct {
	SSHRelay    *SSHRelay `json:"-"`
	Target      string    `json:"target"`                 // "host:port"
	Mimic       string    `json:"mimic"`                  // "ssh" | "tls" | "smtp" | "imap"
	ServerName  string    `json:"server_name,omitempty"`  // TLS SNI
	VerifiedTLS bool      `json:"verified_tls,omitempty"` // standard Go TLS 1.3 with certificate verification
}

// ForeignNode defines the connection parameters for upstream egress servers
type ForeignNode struct {
	SSHRelay       *SSHRelay `json:"ssh_relay,omitempty"`
	Resume         bool      `json:"resume,omitempty"` // ordered TCP streams survive a lost physical lane (both peers must support v1)
	Alias          string    `json:"alias"`
	TargetIP       string    `json:"target_ip"`
	TargetPort     int       `json:"target_port"`
	LocalSocksPort int       `json:"local_socks_port"`

	ConfirmTCPConnect bool `json:"confirm_tcp_connect,omitempty"` // experimental: wait for egress destination confirmation

	// SocksBind is the address the local SOCKS5 listener binds to. Default
	// "127.0.0.1" keeps it private to the host (the X-UI/Xray colocated case). Set
	// it to the container's veth IP (or "0.0.0.0") when the hub runs in a container
	// and clients on the LAN/router must reach the SOCKS port — only ever on a
	// trusted network, since a non-loopback bind exposes an open proxy.
	SocksBind string `json:"socks_bind,omitempty"`
	// TUN mode (optional, per node — mirrors the per-node SOCKS port). When enabled,
	// this node also exposes an OS-level virtual interface whose traffic is tunnelled
	// to THIS node's foreign exit. Each node gets its own interface name and /24 so
	// multiple foreign nodes never collide. It never becomes the host default route;
	// traffic reaches it via policy routing / Xray sendThrough / an upstream router.
	TunEnabled bool   `json:"tun_enabled,omitempty"`
	TunName    string `json:"tun_name,omitempty"` // e.g. "camouflage0"
	TunAddr    string `json:"tun_addr,omitempty"` // e.g. "10.200.0.1/24" (the .1 is this node's gateway IP)
	// DNSEnabled runs a small DNS forwarder on the TUN gateway IP:53 that resolves
	// through the tunnel (no DNS leak), for gateway/router clients of this node.
	DNSEnabled bool `json:"dns_enabled,omitempty"`
	// Gateway mode (implies TUN). When enabled, the container/host forwards every
	// packet that arrives on its LAN-facing interface into this node's TUN — turning
	// the node into a transparent L3 gateway, like a WireGuard/L2TP egress interface.
	// The upstream router decides WHAT reaches it (via routing marks); the node just
	// tunnels whatever transit traffic arrives, so it needs no list of LAN subnets.
	GatewayEnabled bool `json:"gateway_enabled,omitempty"`
	// GatewayIface is the LAN-facing interface to key the forwarding rule on (the
	// `iif`). Empty = auto-detect the primary non-loopback, non-TUN link (usually
	// "eth0" inside a container).
	GatewayIface string `json:"gateway_iface,omitempty"`
	// GatewayLAN optionally scopes gateway forwarding to these source subnets as
	// defense-in-depth. Empty = forward all transit from GatewayIface (the iif rule
	// already does the right thing). Not required.
	GatewayLAN []string `json:"gateway_lan,omitempty"`
	// Endpoints are the (target, mimic) pairs this one SOCKS port is served by. If
	// empty, a single SSH endpoint is synthesized from TargetIP/TargetPort.
	Endpoints           []Endpoint `json:"endpoints,omitempty"`
	MinConnections      int        `json:"min_connections"`       // Establishes the baseline warm-up pool size
	MaxConnections      int        `json:"max_connections"`       // Dynamically customizes pool sizing per server
	BandwidthLimitMbps  int        `json:"bandwidth_limit_mbps"`  // Target speed (Mbps) per physical connection before scale-up
	BandwidthJitterMbps int        `json:"bandwidth_jitter_mbps"` // Variance to evade DPI patterns (Chaos Mesh)
	AuthToken           string     `json:"auth_token"`
}

// getConfigPath determines the storage destination for the configuration.
// Production uses /etc/sober-tunnel/standalone; when running as root we always use it (SaveConfig
// creates it) so a fresh install does not accidentally write the config to the
// current working directory. Non-root dev falls back to the local directory.
func getConfigPath() string {
	if path := os.Getenv("SOBER_MIMIC_CONFIG"); path != "" {
		return path
	}
	const prodDir = "/etc/sober-tunnel/standalone"
	const fileName = "sober-tunnel-mimic.json"

	if stat, err := os.Stat(prodDir); err == nil && stat.IsDir() {
		return filepath.Join(prodDir, fileName)
	}
	if os.Geteuid() == 0 {
		return filepath.Join(prodDir, fileName)
	}
	return fileName
}

// LoadFile loads an isolated instance without changing process-wide environment.
func LoadFile(path string) (*AppConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg, err := parseConfig(data)
	if err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Validate checks the settings needed before a daemon can safely start.
func (c *AppConfig) Validate() error {
	portOK := func(p int) bool { return p > 0 && p <= 65535 }
	known := map[string]bool{}
	for _, name := range []string{"ssh", "tls", "smtp", "imap", "smtps", "imaps", "https-alt", "postgres", "mysql", "cpanel", "whm", "webmail", "directadmin", "docker", "grafana", "prometheus"} {
		known[name] = true
	}
	switch c.Role {
	case "foreign":
		if len(c.Mimics) == 0 {
			return errors.New("mimics must not be empty")
		}
		if len(c.AuthToken) < 16 {
			return errors.New("auth_token must contain at least 16 characters")
		}
		ports := map[int]bool{}
		for _, m := range c.Mimics {
			if !known[m.Type] || !portOK(m.Port) {
				return errors.New("invalid mimic type or port")
			}
			if ports[m.Port] {
				return errors.New("duplicate mimic listen port")
			}
			ports[m.Port] = true
		}
		if !portOK(c.DecoyPort) {
			return errors.New("invalid decoy_port")
		}
		for _, m := range c.Mimics {
			if m.Type == "ssh" && (ports[c.DecoyPort] || c.HTTPDecoyPort == c.DecoyPort) {
				return errors.New("SSH decoy port conflicts with a camouflage listener")
			}
		}
		if c.HTTPDecoyPort > 0 && (!portOK(c.HTTPDecoyPort) || ports[c.HTTPDecoyPort]) {
			return errors.New("invalid or conflicting http_decoy_port")
		}
		if c.EgressIPMode != "ipv4" && c.EgressIPMode != "ipv6" && c.EgressIPMode != "dual" {
			return errors.New("invalid egress_ip_mode")
		}
		if c.EgressBindIP != "" && net.ParseIP(c.EgressBindIP) == nil {
			return errors.New("invalid egress_bind_ip")
		}
	case "iran":
		if len(c.ForeignNodes) == 0 {
			return errors.New("foreign_nodes must not be empty")
		}
		aliases, socks, tuns := map[string]bool{}, map[string]bool{}, map[string]bool{}
		for _, n := range c.ForeignNodes {
			if n.ConfirmTCPConnect && n.Resume {
				return errors.New("confirm_tcp_connect is not supported with resume yet")
			}
			if n.Alias == "" || aliases[n.Alias] {
				return errors.New("missing or duplicate node alias")
			}
			aliases[n.Alias] = true
			if len(n.AuthToken) < 16 {
				return errors.New("node auth_token must contain at least 16 characters")
			}
			if !portOK(n.LocalSocksPort) {
				return errors.New("invalid local_socks_port")
			}
			if n.SocksBind != "localhost" && net.ParseIP(n.SocksBind) == nil {
				return errors.New("socks_bind must be an IP address or localhost")
			}
			for _, other := range c.ForeignNodes {
				if other.Alias == n.Alias {
					break
				}
				if other.LocalSocksPort == n.LocalSocksPort && listenersOverlap(other.SocksBind, n.SocksBind) {
					return errors.New("conflicting SOCKS listeners")
				}
			}
			bind := net.JoinHostPort(n.SocksBind, strconv.Itoa(n.LocalSocksPort))
			if socks[bind] {
				return errors.New("duplicate SOCKS listener")
			}
			socks[bind] = true
			if n.MinConnections < 1 || n.MaxConnections < n.MinConnections || n.MaxConnections > 1024 {
				return errors.New("invalid pool connection limits")
			}
			if n.BandwidthLimitMbps < 1 || n.BandwidthJitterMbps < 0 {
				return errors.New("invalid bandwidth settings")
			}
			if len(n.Endpoints) == 0 {
				return errors.New("node endpoints must not be empty")
			}
			if n.SSHRelay != nil {
				if err := n.SSHRelay.Validate(); err != nil {
					return fmt.Errorf("node %q SSH relay: %w", n.Alias, err)
				}
			}
			for _, ep := range n.Endpoints {
				if ep.VerifiedTLS && (ep.Mimic != "tls" || strings.TrimSpace(ep.ServerName) == "") {
					return errors.New("verified_tls requires a TLS endpoint and server_name")
				}
				host, p, err := net.SplitHostPort(ep.Target)
				pn, pe := strconv.Atoi(p)
				if err != nil || pe != nil || host == "" || strings.ContainsAny(host, " \t\r\n/\\") || !portOK(pn) || !known[ep.Mimic] {
					return errors.New("invalid endpoint target or mimic")
				}
			}
			if n.TunEnabled || n.GatewayEnabled {
				if !validInterface(n.TunName) || n.TunName == "lo" || tuns[n.TunName] {
					return errors.New("missing or duplicate tun_name")
				}
				tuns[n.TunName] = true
				if ip, _, err := net.ParseCIDR(n.TunAddr); err != nil || ip.To4() == nil {
					return errors.New("invalid tun_addr")
				}
			}
			if n.DNSEnabled && !n.TunEnabled && !n.GatewayEnabled {
				return errors.New("dns_enabled requires TUN or gateway mode")
			}
			if n.GatewayEnabled {
				if n.GatewayIface != "" && (!validInterface(n.GatewayIface) || n.GatewayIface == "lo") {
					return errors.New("invalid gateway_iface")
				}
				for _, cidr := range n.GatewayLAN {
					if ip, _, err := net.ParseCIDR(cidr); err != nil || ip.To4() == nil {
						return errors.New("gateway_lan must contain IPv4 CIDRs")
					}
				}
			}
		}
	default:
		return errors.New("role must be iran or foreign")
	}
	return nil
}

func listenersOverlap(a, b string) bool {
	if a == "localhost" {
		a = "127.0.0.1"
	}
	if b == "localhost" {
		b = "127.0.0.1"
	}
	if a == "0.0.0.0" || a == "::" || b == "0.0.0.0" || b == "::" {
		return true
	}
	return net.ParseIP(a).Equal(net.ParseIP(b))
}
func validInterface(name string) bool {
	if len(name) == 0 || len(name) > 15 || name == "." || name == ".." {
		return false
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

// LoadConfig reads the configuration state from the persistent storage layer
func LoadConfig() (*AppConfig, error) {
	configPath := getConfigPath()
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		return nil, errors.New("configuration file does not exist")
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, err
	}
	return parseConfig(data)
}

// parseConfig unmarshals config JSON and applies backward-compatible defaults.
// Separated from disk I/O so it is unit-testable.
func parseConfig(data []byte) (*AppConfig, error) {
	var cfg AppConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	var presence struct {
		Nodes []struct {
			Jitter *int `json:"bandwidth_jitter_mbps"`
		} `json:"foreign_nodes"`
	}
	if err := json.Unmarshal(data, &presence); err != nil {
		return nil, err
	}

	// --- Backward Compatibility & Fallback Logic ---
	// Ensures existing deployments won't crash due to missing fields in old JSON configs.
	if cfg.Role == "foreign" && cfg.EgressIPMode == "" {
		cfg.EgressIPMode = "ipv4" // default: no IPv6 identity leak
	}
	if cfg.Role == "foreign" && cfg.DecoyPort == 0 {
		cfg.DecoyPort = 2022 // default decoy sshd port
	}
	if cfg.Role == "foreign" && cfg.HTTPDecoyPort == 0 {
		cfg.HTTPDecoyPort = 80 // default: serve an Apache decoy on :80 (negative = off)
	}
	if cfg.Role == "foreign" && cfg.DecoyStyle == "" {
		cfg.DecoyStyle = "apache" // default persona (backward compatible)
	}
	// Synthesize a single SSH listener from the legacy fields if none configured,
	// so v0.6 foreign configs keep working unchanged.
	if cfg.Role == "foreign" && len(cfg.Mimics) == 0 {
		port := cfg.ForeignListenPort
		if port == 0 {
			port = 22
		}
		cfg.Mimics = []MimicListener{{
			Type:  "ssh",
			Port:  port,
			Decoy: fmt.Sprintf("127.0.0.1:%d", cfg.DecoyPort),
		}}
	}

	for i := range cfg.ForeignNodes {
		if cfg.ForeignNodes[i].TargetPort == 0 {
			cfg.ForeignNodes[i].TargetPort = 22 // Default fallback for old configs
		}
		if cfg.ForeignNodes[i].SocksBind == "" {
			cfg.ForeignNodes[i].SocksBind = "127.0.0.1" // default: private to the host
		}
		// Synthesize a single SSH endpoint from the legacy target if none set.
		if len(cfg.ForeignNodes[i].Endpoints) == 0 {
			cfg.ForeignNodes[i].Endpoints = []Endpoint{{
				Target: net.JoinHostPort(cfg.ForeignNodes[i].TargetIP, strconv.Itoa(cfg.ForeignNodes[i].TargetPort)),
				Mimic:  "ssh",
			}}
		}
		for j := range cfg.ForeignNodes[i].Endpoints {
			cfg.ForeignNodes[i].Endpoints[j].SSHRelay = cfg.ForeignNodes[i].SSHRelay
		}
		if cfg.ForeignNodes[i].MinConnections == 0 {
			cfg.ForeignNodes[i].MinConnections = 10 // Default baseline: 10 connections
		}
		if cfg.ForeignNodes[i].MaxConnections == 0 {
			cfg.ForeignNodes[i].MaxConnections = 20 // Default max limit
		}
		if cfg.ForeignNodes[i].BandwidthLimitMbps == 0 {
			cfg.ForeignNodes[i].BandwidthLimitMbps = 8 // Default target: 8 Mbps per connection
		}
		if i >= len(presence.Nodes) || presence.Nodes[i].Jitter == nil {
			cfg.ForeignNodes[i].BandwidthJitterMbps = 2 // Default jitter: +/- 2 Mbps (Chaos variance)
		}
	}

	return &cfg, nil
}

// SaveConfig persists the current application configuration state atomically to disk
func SaveConfig(cfg *AppConfig) error {
	configPath := getConfigPath()

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}

	// Ensure the parent directory exists if using localized paths
	dir := filepath.Dir(configPath)
	if dir != "." {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	f, err := os.CreateTemp(dir, ".sober-config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), configPath)
}

// UpdateForeignNode rewrites an existing node configuration or appends it if missing
func (cfg *AppConfig) UpdateForeignNode(updatedNode ForeignNode) {
	for i, node := range cfg.ForeignNodes {
		if node.Alias == updatedNode.Alias {
			cfg.ForeignNodes[i] = updatedNode
			return
		}
	}
	cfg.ForeignNodes = append(cfg.ForeignNodes, updatedNode)
}

// RemoveForeignNode purges a registered egress target from the slice by its unique alias
func (cfg *AppConfig) RemoveForeignNode(alias string) bool {
	for i, node := range cfg.ForeignNodes {
		if node.Alias == alias {
			cfg.ForeignNodes = append(cfg.ForeignNodes[:i], cfg.ForeignNodes[i+1:]...)
			return true
		}
	}
	return false
}
