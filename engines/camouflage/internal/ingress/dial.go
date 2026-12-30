package ingress

import (
	"context"
	"fmt"
	"log/slog"
	mrand "math/rand/v2"
	"net"
	"sort"
	"sync"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/config"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/mimic"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/pool"
	"github.com/hashicorp/yamux"
)

// hubYamuxConfig tunes Yamux for high-latency, high-throughput WAN links.
func hubYamuxConfig() *yamux.Config {
	c := yamux.DefaultConfig()
	c.EnableKeepAlive = false        // we run a custom randomized heartbeat
	c.MaxStreamWindowSize = 16 << 20 // 16MB: headroom for 200-300 Mbps at high RTT
	c.StreamCloseTimeout = 3 * time.Minute
	c.ConnectionWriteTimeout = 45 * time.Second
	c.StreamOpenTimeout = 8 * time.Second
	return c
}

// clientMimicFor builds the client camouflage for an endpoint's mimic type.
func clientMimicFor(ep config.Endpoint, token string) mimic.ClientMimic {
	if ep.VerifiedTLS {
		return &mimic.VerifiedTLSClient{Token: token, ServerName: ep.ServerName}
	}
	switch ep.Mimic {
	case "tls", "smtps", "imaps", "directadmin", "https-alt", "docker", "grafana", "prometheus",
		"cpanel", "whm", "webmail":
		// Implicit TLS: every panel/registry persona shares the plain TLS mimic on its
		// own port (the disguise is server-side: the decoy shown to unauthorized probes).
		return &mimic.TLSClient{Token: token, ServerName: ep.ServerName}
	case "smtp", "imap", "postgres", "mysql":
		return &mimic.StartTLSClient{Proto: ep.Mimic, TLS: &mimic.TLSClient{Token: token, ServerName: ep.ServerName}}
	default: // "ssh"
		return &mimic.SSHClient{Token: token}
	}
}

// DialEndpoint dials one endpoint: TCP connect, mimic handshake, Yamux client.
// Shared by the pool dialer and the speedtest CLI.
func DialEndpoint(ep config.Endpoint, token string, cfg *yamux.Config) (*yamux.Session, error) {
	return dialEndpointContext(context.Background(), ep, token, cfg, nil)
}
func dialEndpointContext(ctx context.Context, ep config.Endpoint, token string, cfg *yamux.Config, sockets *sync.Map) (*yamux.Session, error) {
	return dialEndpointMeasured(ctx, ep, token, cfg, sockets, nil)
}

// dialEndpointMeasured optionally returns the same authenticated mux
// round trip that admits the pipe, rather than issuing another probe.
func dialEndpointMeasured(ctx context.Context, ep config.Endpoint, token string, cfg *yamux.Config, sockets *sync.Map, readinessRTT *time.Duration) (*yamux.Session, error) {
	dialer := net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}
	var conn net.Conn
	var err error
	if ep.SSHRelay != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		conn, err = dialSSHRelay(ctx, dialer, *ep.SSHRelay, ep.Target)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", ep.Target)
	}
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	secureConn, err := clientMimicFor(ep, token).Dial(conn)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("%s mimic handshake failed: %w", ep.Mimic, err)
	}
	session, err := yamux.Client(secureConn, cfg)
	if err != nil {
		secureConn.Close()
		return nil, err
	}
	rtt, err := verifySessionRTT(session, 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("%s mimic data round-trip failed: %w", ep.Mimic, err)
	}
	if readinessRTT != nil {
		*readinessRTT = rtt
	}
	if err := ctx.Err(); err != nil {
		session.Close()
		return nil, err
	}
	if tcp, ok := conn.(*net.TCPConn); ok && sockets != nil && ep.SSHRelay == nil {
		sockets.Store(session, tcp)
	}
	return session, nil
}

// Authentication alone does not prove that the mux can exchange data. Never
// admit a blackholed connection to the pool, where it would stall user streams.
func verifySession(session *yamux.Session, timeout time.Duration) error {
	_, err := verifySessionRTT(session, timeout)
	return err
}

func verifySessionRTT(session *yamux.Session, timeout time.Duration) (time.Duration, error) {
	type result struct {
		rtt time.Duration
		err error
	}
	done := make(chan result, 1)
	go func() {
		rtt, err := session.Ping()
		done <- result{rtt, err}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case r := <-done:
		if r.err != nil {
			session.Close()
		}
		return r.rtt, r.err
	case <-timer.C:
		session.Close() // also releases the pending Ping goroutine
		return 0, fmt.Errorf("yamux readiness timed out after %s", timeout)
	}
}

// ProbeEndpoint dials one endpoint end-to-end (TCP + mimic handshake + yamux) and
// pings it through the tunnel to confirm the egress is actually alive, returning
// the round-trip latency. It tears the probe connection down before returning. The
// `probe` command uses it to report which mimics on a node are reachable and which
// are blocked (wrong port, censored protocol, dead egress).
func ProbeEndpoint(ep config.Endpoint, token string) (time.Duration, error) {
	var rtt time.Duration
	sess, err := dialEndpointMeasured(context.Background(), ep, token, hubYamuxConfig(), nil, &rtt)
	if err != nil {
		return 0, err
	}
	defer sess.Close()
	return rtt, nil // the readiness round trip already proved the path
}

// endpointDialer spreads new physical pipes across a node's endpoints with random
// per-node weights (Chaos Mesh v2 — no fixed "10 SSH + 0 others" signature), and
// tracks per-endpoint reachability so a censored entry port (e.g. an ISP that drops
// outbound :22) is detected, skipped, and periodically retried. Each dial races across
// candidate ports, so the tunnel still comes up when some ports are blocked.
type endpointDialer struct {
	node    config.ForeignNode
	cfg     *yamux.Config
	weights []float64

	mu     sync.Mutex
	health map[string]*epHealth // keyed by endpoint.Target
}

type epHealth struct {
	fails         int
	cooldownUntil time.Time
}

const (
	dialMaxAttempts = 4                // candidate ports tried per dial (bounds a down-node stall)
	epFailThreshold = 2                // consecutive fails before an endpoint is cooled down
	epCooldownBase  = 60 * time.Second // first cooldown for a blocked endpoint (doubles per extra fail)
	epCooldownMax   = 10 * time.Minute
)

// dialPriority orders fallback attempts by how likely a port is to be reachable from
// a censored network: 443/8443 first, ssh last (it is the most commonly blocked).
var dialPriority = map[string]int{
	"tls": 0, "https-alt": 1,
	"smtps": 2, "imaps": 2, "directadmin": 2, "cpanel": 2, "whm": 2, "webmail": 2,
	"grafana": 2, "prometheus": 2, "docker": 2,
	"smtp": 3, "imap": 3, "postgres": 4, "mysql": 4, "ssh": 5,
}

func dialRank(m string) int {
	if r, ok := dialPriority[m]; ok {
		return r
	}
	return 3
}

func newEndpointDialer(node config.ForeignNode) *endpointDialer {
	w := make([]float64, len(node.Endpoints))
	for i := range w {
		w[i] = 0.3 + mrand.Float64() // per-node random bias
	}
	return &endpointDialer{node: node, cfg: hubYamuxConfig(), weights: w, health: map[string]*epHealth{}}
}

// attemptOrder returns the endpoints to try for one dial, best-first: a weighted-
// random primary pick among currently-reachable endpoints (for mimic diversity), then
// the remaining reachable endpoints in innocuous-port-first order, then any
// cooling-down endpoints as a last resort. Capped at dialMaxAttempts.
func (d *endpointDialer) attemptOrder() []config.Endpoint {
	eps := d.node.Endpoints
	if len(eps) <= 1 {
		return eps
	}
	now := time.Now()
	d.mu.Lock()
	var reachable, cooling []int
	for i, ep := range eps {
		if h := d.health[ep.Target]; h != nil && h.cooldownUntil.After(now) {
			cooling = append(cooling, i)
		} else {
			reachable = append(reachable, i)
		}
	}
	d.mu.Unlock()

	pool := reachable
	if len(pool) == 0 { // everything cooled down — try anyway, the block may have lifted
		pool, cooling = cooling, nil
	}

	primary := d.weightedPick(pool)
	seen := map[int]bool{primary: true}
	order := []int{primary}

	rest := append([]int(nil), pool...)
	sort.SliceStable(rest, func(a, b int) bool {
		return dialRank(eps[rest[a]].Mimic) < dialRank(eps[rest[b]].Mimic)
	})
	for _, i := range rest {
		if !seen[i] {
			order = append(order, i)
			seen[i] = true
		}
	}
	// Cooling paths are retried only if no eligible path remains, or after expiry.
	if len(order) > dialMaxAttempts {
		order = order[:dialMaxAttempts]
	}
	out := make([]config.Endpoint, len(order))
	for i, idx := range order {
		out[i] = eps[idx]
	}
	return out
}

// weightedPick returns a weighted-random index from the candidate indices.
func (d *endpointDialer) weightedPick(cand []int) int {
	if len(cand) == 1 {
		return cand[0]
	}
	total := 0.0
	for _, i := range cand {
		total += d.weights[i]
	}
	r := mrand.Float64() * total
	for _, i := range cand {
		if r -= d.weights[i]; r <= 0 {
			return i
		}
	}
	return cand[len(cand)-1]
}

func (d *endpointDialer) recordSuccess(target string) {
	d.mu.Lock()
	if h := d.health[target]; h != nil {
		h.fails, h.cooldownUntil = 0, time.Time{}
	}
	d.mu.Unlock()
}

func (d *endpointDialer) recordFailure(target string) {
	d.mu.Lock()
	h := d.health[target]
	if h == nil {
		h = &epHealth{}
		d.health[target] = h
	}
	h.fails++
	if h.fails >= epFailThreshold {
		back := epCooldownBase << uint(h.fails-epFailThreshold)
		if back <= 0 || back > epCooldownMax {
			back = epCooldownMax
		}
		h.cooldownUntil = time.Now().Add(back)
	}
	d.mu.Unlock()
}

// dial establishes one physical pipe, racing across candidate ports so a censored
// entry port does not stop the tunnel from coming up. The first port that completes
// the mimic handshake wins; failures cool the port down so it is skipped next time.
func (d *endpointDialer) dial() (*yamux.Session, string, error) {
	order := d.attemptOrder()
	var sockets sync.Map // Only the winning direct connection reaches the pool.
	session, ep, err := raceEndpointAttempts(context.Background(), order, 1200*time.Millisecond, func(ctx context.Context, ep config.Endpoint) (*yamux.Session, error) {
		session, err := dialEndpointContext(ctx, ep, d.node.AuthToken, d.cfg, &sockets)
		if err != nil && ctx.Err() == nil {
			d.recordFailure(ep.Target)
			slog.Warn("pipe dial failed", "node", d.node.Alias, "mimic", ep.Mimic, "target", ep.Target, "err", err)
		}
		return session, err
	})
	if err != nil {
		return nil, "", err
	}
	slog.Info("pipe established", "node", d.node.Alias, "mimic", ep.Mimic, "target", ep.Target)
	if tcp, ok := sockets.Load(session); ok {
		pool.TrackTCP(session, tcp.(*net.TCPConn))
	}
	go d.monitorSession(session, ep)
	return session, ep.Mimic, nil
}

// At most dialMaxAttempts compete; cancelling closes losing handshakes. A
// blocked first candidate costs one stagger, not its full handshake timeout.
func raceEndpointAttempts(parent context.Context, endpoints []config.Endpoint, stagger time.Duration, dial func(context.Context, config.Endpoint) (*yamux.Session, error)) (*yamux.Session, config.Endpoint, error) {
	if len(endpoints) == 0 {
		return nil, config.Endpoint{}, fmt.Errorf("no eligible endpoints")
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type result struct {
		session *yamux.Session
		ep      config.Endpoint
		err     error
	}
	results := make(chan result)
	start := func(ep config.Endpoint) {
		go func() {
			session, err := dial(ctx, ep)
			select {
			case results <- result{session, ep, err}:
			case <-ctx.Done():
				if session != nil {
					session.Close()
				}
			}
		}()
	}
	next, pending := 1, 1
	start(endpoints[0])
	timer := time.NewTimer(stagger)
	defer timer.Stop()
	var lastErr error
	for {
		select {
		case <-parent.Done():
			return nil, config.Endpoint{}, parent.Err()
		case r := <-results:
			pending--
			if r.err == nil && r.session != nil {
				return r.session, r.ep, nil
			}
			if r.session != nil {
				r.session.Close()
			}
			lastErr = r.err
			if next < len(endpoints) {
				start(endpoints[next])
				next++
				pending++
				timer.Reset(stagger)
			}
			if pending == 0 {
				if lastErr == nil {
					lastErr = fmt.Errorf("all endpoint attempts failed")
				}
				return nil, config.Endpoint{}, lastErr
			}
		case <-timer.C:
			if next < len(endpoints) {
				start(endpoints[next])
				next++
				pending++
				timer.Reset(stagger)
			}
		}
	}
}

// monitorSession tests the existing authenticated encrypted session. It does not
// contact an external site or create extra TCP connections. Handshake success
// alone must not rehabilitate a path that blackholes traffic seconds later.
func (d *endpointDialer) monitorSession(session *yamux.Session, ep config.Endpoint) {
	d.monitorSessionWithTiming(session, ep, func(successes int) time.Duration {
		if successes < 2 {
			return time.Duration(mrand.IntN(6)+8) * time.Second
		}
		return time.Duration(mrand.IntN(26)+20) * time.Second
	}, 8*time.Second)
}
func (d *endpointDialer) monitorSessionWithTiming(session *yamux.Session, ep config.Endpoint, interval func(int) time.Duration, timeout time.Duration) {
	successes := 0
	for {
		delay := interval(successes)
		timer := time.NewTimer(delay)
		select {
		case <-session.CloseChan():
			timer.Stop()
			if successes < 2 {
				d.recordFailure(ep.Target)
				slog.Warn("path closed before sustained readiness", "node", d.node.Alias, "mimic", ep.Mimic, "target", ep.Target)
			}
			return
		case <-timer.C:
		}
		if err := verifySession(session, timeout); err != nil {
			d.recordFailure(ep.Target)
			slog.Warn("established path failed round-trip; cooling after repeated failures", "node", d.node.Alias, "mimic", ep.Mimic, "target", ep.Target, "err", err)
			return
		}
		successes++
		if successes == 2 {
			d.recordSuccess(ep.Target)
		}
	}
}
