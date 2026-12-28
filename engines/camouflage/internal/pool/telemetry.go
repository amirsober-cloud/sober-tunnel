package pool

import (
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/telemetry"
)

const sampleLifetime = 2 * healthCheckFreq

func (np *NodePool) recordAdmission(err error) {
	if err == nil {
		np.admissionOK.Add(1)
	} else {
		np.admissionFailed.Add(1)
	}
}

// These observations are local only. Initial warm-up is not an outage.
// Times measure observed zero-live-pipe episodes, not an external outage.
func (np *NodePool) observeEmptyLocked(now time.Time) {
	if !np.stopped() && np.hadLive && np.emptySince.IsZero() && !np.hasLiveStreamPipeLocked() {
		np.emptySince = now
		np.emptyEpisodes++
	}
}

func (np *NodePool) observeAdmittedLocked(now time.Time) {
	if np.stopped() || !np.hasLiveStreamPipeLocked() {
		return
	}
	np.hadLive = true
	if !np.emptySince.IsZero() {
		np.recoveries++
		np.lastRecoveryMS = max(0, now.Sub(np.emptySince).Milliseconds())
		np.emptySince = time.Time{}
	}
}

func recent(at, now time.Time) bool {
	return !at.IsZero() && !now.Before(at) && now.Sub(at) <= sampleLifetime
}

// QualitySnapshot reuses the existing hub's periodic status scan. No network
// requests, no additional TCP_INFO reads, and no per-packet instrumentation.
func (hm *HubManager) QualitySnapshot(alias string, now time.Time) telemetry.Node {
	node := telemetry.Node{Alias: alias}
	np, err := hm.lookup(alias)
	if err != nil {
		return node
	}
	node.TCP, node.UDP = np.tcp.qualitySnapshot(now), np.udp.qualitySnapshot(now)
	return node
}

func (np *NodePool) qualitySnapshot(now time.Time) *telemetry.Pool {
	np.mu.RLock()
	defer np.mu.RUnlock()
	result := &telemetry.Pool{
		Min:             np.minConnections,
		AdmissionOK:     np.admissionOK.Load(),
		AdmissionFailed: np.admissionFailed.Load(),
		EmptyEpisodes:   np.emptyEpisodes,
		Recoveries:      np.recoveries,
	}
	if np.recoveries != 0 {
		ms := np.lastRecoveryMS
		result.LastRecoveryMS = &ms
	}
	var rtt telemetry.RTT
	var ret telemetry.Retransmission
	for _, s := range np.sessions {
		if s.IsClosed() {
			continue
		}
		if !s.IsActive() {
			if s.IsDraining() {
				result.Draining++
			}
			continue
		}
		result.Active++
		q := &s.quality
		if recent(q.rttAt, now) {
			rtt.MeanUS += uint64(q.rttUS)
			rtt.VariationUS += uint64(q.variationUS)
			rtt.Samples++
		}
		if recent(q.retransAt, now) {
			ret.Sent += q.retransSent
			ret.Retransmitted += q.retransCount
			ret.Samples++
			if q.weak {
				result.FreshWeak++
			}
		}
	}
	if rtt.Samples > 0 {
		rtt.MeanUS /= uint64(rtt.Samples)
		rtt.VariationUS /= uint64(rtt.Samples)
		result.RTT = &rtt
	}
	if ret.Samples > 0 {
		result.Retransmission = &ret
	}
	return result
}
