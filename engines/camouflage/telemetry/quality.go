// Package telemetry defines additive, credential-free local status snapshots.
// Values describe pool admission and passive carrier samples, not end-to-end QoE.
package telemetry

import "time"

type RTT struct {
	MeanUS      uint64 `json:"mean_us"`
	VariationUS uint64 `json:"variation_us"`
	Samples     int    `json:"samples"`
}

type Retransmission struct {
	Sent          uint64 `json:"sent_segments"`
	Retransmitted uint64 `json:"retransmitted"`
	Samples       int    `json:"samples"`
}

type Pool struct {
	Active   int `json:"active"`
	Draining int `json:"draining"`
	Min      int `json:"min"`
	// FreshWeak counts TCP sessions already classified weak by existing policy,
	// with a recent substantial retransmission observation.
	FreshWeak       int             `json:"fresh_weak"`
	RTT             *RTT            `json:"rtt,omitempty"`
	Retransmission  *Retransmission `json:"retransmission,omitempty"`
	AdmissionOK     uint64          `json:"admission_ok"`
	AdmissionFailed uint64          `json:"admission_failed"`
	EmptyEpisodes   uint64          `json:"empty_episodes"`
	Recoveries      uint64          `json:"recoveries"`
	LastRecoveryMS  *int64          `json:"last_recovery_ms,omitempty"`
}

type Node struct {
	Alias string `json:"alias"`
	TCP   *Pool  `json:"tcp,omitempty"`
	UDP   *Pool  `json:"udp,omitempty"`
}

type HubQuality struct {
	Taken          int64  `json:"taken"`
	Nodes          []Node `json:"nodes"`
	TCPUnavailable int    `json:"tcp_unavailable"`
	UDPUnavailable int    `json:"udp_unavailable"`
	FreshWeak      int    `json:"fresh_weak"`
}

// HubStatus keeps the original fully-offline count for old readers.
type HubStatus struct {
	Nodes   int         `json:"nodes"`
	Offline int         `json:"offline"`
	Quality *HubQuality `json:"quality,omitempty"`
}

// Fresh requires a recent, complete observation of both sub-pools. Missing
// values must never be treated as zero or a healthy recovered link.
func (q *HubQuality) Fresh(now time.Time, nodes int) bool {
	if q == nil || q.Taken <= 0 || nodes != len(q.Nodes) || nodes < 0 {
		return false
	}
	age := now.UnixMilli() - q.Taken
	if age < -5000 || age > 20000 {
		return false
	}
	tcp, udp, weak := 0, 0, 0
	for _, n := range q.Nodes {
		if n.TCP == nil || n.UDP == nil || n.TCP.Active < 0 || n.UDP.Active < 0 || n.TCP.FreshWeak < 0 || n.TCP.FreshWeak > n.TCP.Active {
			return false
		}
		if n.TCP.Active == 0 {
			tcp++
		}
		if n.UDP.Active == 0 {
			udp++
		}
		weak += n.TCP.FreshWeak
	}
	return tcp == q.TCPUnavailable && udp == q.UDPUnavailable && weak == q.FreshWeak
}
