package manage

import (
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
)

// SmartStandbyRequest describes a proposed separate active/standby policy.
// It cannot override the saved primary's service mappings or security settings.
// Preview is deliberately not a create/edit/start operation.
type SmartStandbyRequest struct {
	Name            string `json:"name"`
	Direction       string `json:"direction"`
	BackupTransport string `json:"backupTransport"`
	BackupPort      int    `json:"backupPort"`
	FailoverSeconds int    `json:"failoverSeconds"`
	FailbackSeconds int    `json:"failbackSeconds"`
	DrainSeconds    int    `json:"drainSeconds"`
}

// SmartStandbyPlan is safe to show to an authenticated administrator.
// Never return the entire TunnelSpec: it contains credentials and key paths.
type SmartStandbyPlan struct {
	PrimaryName      string   `json:"primaryName"`
	Direction        string   `json:"direction"`
	PrimaryTransport string   `json:"primaryTransport"`
	BackupTransport  string   `json:"backupTransport"`
	PrimaryBind      string   `json:"primaryBind"`
	BackupBind       string   `json:"backupBind"`
	ServicePorts     []string `json:"servicePorts"`
	FailoverSeconds  int      `json:"failoverSeconds"`
	FailbackSeconds  int      `json:"failbackSeconds"`
	DrainSeconds     int      `json:"drainSeconds"`
	State            string   `json:"state"`
	ActivationReady  bool     `json:"activationReady"`
	Notice           string   `json:"notice"`
}

// SmartStandbyPreviewFor loads only the named, existing tunnel and produces a
// read-only plan. No files are generated and no remote node is contacted.
func SmartStandbyPreviewFor(req SmartStandbyRequest) (SmartStandbyPlan, error) {
	_, plan, err := loadSmartStandbyServer(req)
	return plan, err
}

// Load and validate a single snapshot of the saved primary; draft creation
// reuses the same snapshot rather than validating a different config.
func loadSmartStandbyServer(req SmartStandbyRequest) (TunnelSpec, SmartStandbyPlan, error) {
	if req.Direction != "reverse" {
		return TunnelSpec{}, SmartStandbyPlan{}, fmt.Errorf("Direct Smart Fallback is not qualified yet; choose Reverse")
	}
	t, ok := Find(req.Name)
	if !ok {
		return TunnelSpec{}, SmartStandbyPlan{}, fmt.Errorf("saved primary tunnel not found")
	}
	if IsDirectKind(t) || IsNativeKind(t) {
		return TunnelSpec{}, SmartStandbyPlan{}, fmt.Errorf("the chosen primary is not a Reverse tunnel")
	}
	s, err := LoadSpec(req.Name)
	if err != nil {
		return TunnelSpec{}, SmartStandbyPlan{}, fmt.Errorf("cannot read the saved primary settings")
	}
	plan, err := buildSmartStandbyPlan(req, s)
	if err != nil {
		return TunnelSpec{}, SmartStandbyPlan{}, err
	}
	if portClash("server", plan.BackupBind, "") != "" || PortInUse(strconv.Itoa(req.BackupPort)) {
		return TunnelSpec{}, SmartStandbyPlan{}, fmt.Errorf("backup control port is already in use; choose another")
	}
	return s, plan, nil
}

func buildSmartStandbyPlan(req SmartStandbyRequest, s TunnelSpec) (SmartStandbyPlan, error) {
	fail := func(msg string) (SmartStandbyPlan, error) { return SmartStandbyPlan{}, fmt.Errorf("%s", msg) }
	if req.Direction != "reverse" || s.Role != "server" || req.Name == "" || req.Name != s.Name {
		return fail("choose the saved Reverse server (the side exposing the service ports)")
	}
	// The first lab qualified two ordinary, authenticated WSS paths and TCP
	// forwarded services. Do not offer unsupported transports or silently
	// remove UDP forwarding, security, proxies or an existing fallback chain.
	if selectedTransport(s) != "wss" || req.BackupTransport != "wss" {
		return fail("this phase supports WSS to WSS only")
	}
	if s.AcceptUDP || s.ProxyProtocol || s.SimpleAuth || s.Encryption.Encrypted() ||
		s.NaiveServer.Enabled() || s.NaiveClient.Enabled() ||
		s.XrayServer.Enabled() || s.XrayClient.Enabled() ||
		s.Proxy != "" || s.EdgeIP != "" || s.ACMEDomain != "" || s.LoadBalance || s.HealthFailover ||
		len(s.FallbackAddrs) != 0 || len(s.FallbackTransports) != 0 {
		return fail("the saved primary has features requiring a separate compatibility test")
	}
	if strings.TrimSpace(s.Token) == "" || strings.TrimSpace(s.TLSCert) == "" || strings.TrimSpace(s.TLSKey) == "" {
		return fail("the saved primary must have authenticated WSS settings")
	}
	if req.FailoverSeconds < 2 || req.FailoverSeconds > 600 ||
		req.FailbackSeconds < req.FailoverSeconds || req.FailbackSeconds > 3600 ||
		req.DrainSeconds < 1 || req.DrainSeconds > 120 {
		return fail("use failover 2–600 s, failback at least failover and at most 3600 s, drain 1–120 s")
	}
	host, portText, err := net.SplitHostPort(s.BindAddr)
	port, portErr := strconv.Atoi(portText)
	if err != nil || portErr != nil || port < 1 || port > 65535 {
		return fail("the saved primary control address is invalid")
	}
	if req.BackupPort < 1 || req.BackupPort > 65535 || req.BackupPort == port {
		return fail("choose a different valid backup control port")
	}
	if s.WebPort > 0 && req.BackupPort == s.WebPort {
		return fail("the backup port conflicts with the primary monitoring port")
	}
	if len(s.Ports) == 0 || validatePortSpecs(s.Ports) != nil {
		return fail("the saved primary has invalid or empty service mappings")
	}
	for _, spec := range s.Ports {
		local, _, _ := strings.Cut(strings.TrimSpace(spec), "=")
		local = strings.TrimSpace(local)
		lo, hi := local, local
		if _, p, err := net.SplitHostPort(local); err == nil {
			lo, hi = p, p
		} else if a,b,ok := strings.Cut(local,"-"); ok {
			lo, hi = strings.TrimSpace(a), strings.TrimSpace(b)
		}
		from,e1 := strconv.Atoi(lo)
		to,e2 := strconv.Atoi(hi)
		if e1 != nil || e2 != nil {
			return fail("the saved service mapping is invalid")
		}
		// Conservatively reject the same numeric service port on any
		// address; the exclusive service owner must never collide.
		if req.BackupPort >= from && req.BackupPort <= to {
			return fail("the backup control port conflicts with a forwarded service")
		}
	}
	return SmartStandbyPlan{
		PrimaryName:s.Name, Direction:"reverse", PrimaryTransport:"wss", BackupTransport:"wss",
		PrimaryBind:s.BindAddr, BackupBind:net.JoinHostPort(host,strconv.Itoa(req.BackupPort)),
		ServicePorts:slices.Clone(s.Ports),
		FailoverSeconds:req.FailoverSeconds, FailbackSeconds:req.FailbackSeconds, DrainSeconds:req.DrainSeconds,
		State:"preview_only", ActivationReady:false,
		Notice:"Preview only. No configuration is saved, no port reserved, and no service changed. Two-ended activation and real TCP/UDP compatibility require further validation.",
	},nil
}
