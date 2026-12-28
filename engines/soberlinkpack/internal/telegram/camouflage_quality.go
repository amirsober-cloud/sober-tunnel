package telegram

import (
	"fmt"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/telemetry"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/mimicmgr"
)

// Health concerns the service and the availability of fresh stream admission,
// not whether an already-open application stream is still receiving data.
func camouflageHealth(item mimicmgr.Instance, now time.Time) (string, bool) {
	switch {
	case item.Failed:
		return "systemd service failed", true
	case item.Live == nil || item.Live.AgeMs < -5000 || item.Live.AgeMs > 90000:
		return "live metrics unavailable", true
	}
	hub := item.Live.Hub
	if item.Role != "iran" {
		return "", true
	}
	if hub == nil {
		return "live metrics unavailable", true
	}
	if q := hub.Quality; q != nil {
		if !q.Fresh(now, hub.Nodes) {
			return "live quality unavailable", true
		}
		switch {
		case q.TCPUnavailable > 0 && q.UDPUnavailable > 0:
			return "TCP and UDP pools unavailable", true
		case q.TCPUnavailable > 0:
			return "TCP pool unavailable", true
		case q.UDPUnavailable > 0:
			return "UDP pool unavailable", true
		default:
			return "", true
		}
	}
	// Older engines expose only aggregate health. Keep their existing alerts,
	// without pretending that aggregate health establishes both pool states.
	if hub.Offline > 0 {
		if hub.Offline == hub.Nodes {
			return "no connected exit nodes", true
		}
		return "some exit nodes have no active connection", true
	}
	return "", true
}

// An idle/unsampled pipe is not evidence that degradation cleared. Hold the
// existing episode until every live TCP pipe is sampled again.
func camouflageQuality(q *telemetry.HubQuality) (string, bool) {
	if q == nil || len(q.Nodes) == 0 {
		return "", false
	}
	if q.FreshWeak > 0 {
		return "TCP retransmission degradation", true
	}
	for _, node := range q.Nodes {
		p := node.TCP
		if p == nil || p.Active == 0 || p.Retransmission == nil || p.Retransmission.Samples < p.Active {
			return "", false
		}
	}
	return "", true
}

func camouflageQualityText(item mimicmgr.Instance, now time.Time, lang string) string {
	if item.Role != "iran" || !item.Active {
		return ""
	}
	if item.Live == nil || item.Live.Hub == nil || item.Live.AgeMs < -5000 || item.Live.AgeMs > 90000 {
		return esc(tr(lang, "Live pool quality unavailable"))
	}
	hub := item.Live.Hub
	q := hub.Quality
	if !q.Fresh(now, hub.Nodes) {
		return esc(tr(lang, "Live pool quality unavailable"))
	}
	var tcpActive, udpActive, samples int
	var rttUS, varUS, sent, retrans, empty, recovered, failures uint64
	var latestRefillMS *int64
	for _, node := range q.Nodes {
		tcpActive += node.TCP.Active
		udpActive += node.UDP.Active
		if r := node.TCP.RTT; r != nil && r.Samples > 0 {
			samples += r.Samples
			rttUS += r.MeanUS * uint64(r.Samples)
			varUS += r.VariationUS * uint64(r.Samples)
		}
		if r := node.TCP.Retransmission; r != nil {
			sent += r.Sent
			retrans += r.Retransmitted
		}
		for _, p := range []*telemetry.Pool{node.TCP, node.UDP} {
			empty += p.EmptyEpisodes
			recovered += p.Recoveries
			failures += p.AdmissionFailed
			if p.LastRecoveryMS != nil && (latestRefillMS == nil || *p.LastRecoveryMS > *latestRefillMS) {
				latestRefillMS = p.LastRecoveryMS
			}
		}
	}
	result := esc(fmt.Sprintf(tr(lang, "TCP: %d active · %d unavailable nodes\nUDP: %d active · %d unavailable nodes"), tcpActive, q.TCPUnavailable, udpActive, q.UDPUnavailable))
	if samples > 0 {
		result += "\n" + esc(fmt.Sprintf(tr(lang, "Carrier RTT %.1f ms · variation %.1f ms"), float64(rttUS)/float64(samples)/1000, float64(varUS)/float64(samples)/1000))
	} else {
		result += "\n" + esc(tr(lang, "Carrier RTT unavailable (no fresh samples)"))
	}
	if sent > 0 {
		result += "\n" + esc(fmt.Sprintf(tr(lang, "TCP retransmissions %.2f%% · %d weak pipes"), 100*float64(retrans)/float64(sent), q.FreshWeak))
	} else {
		result += "\n" + esc(tr(lang, "TCP retransmissions unavailable (no fresh samples)"))
	}
	result += "\n" + esc(fmt.Sprintf(tr(lang, "Empty pool episodes %d · recovered %d · rejected streams %d (since start)"), empty, recovered, failures))
	if latestRefillMS != nil {
		result += "\n" + esc(fmt.Sprintf(tr(lang, "Last observed refill (slowest pool) %d ms"), *latestRefillMS))
	}
	return result
}
