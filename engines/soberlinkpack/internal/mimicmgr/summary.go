package mimicmgr

import (
	"encoding/json"
	"time"
)

type QualitySummary struct {
	Hubs           int `json:"hubs"`
	Nodes          int `json:"nodes"`
	TCPUnavailable int `json:"tcpUnavailable"`
	UDPUnavailable int `json:"udpUnavailable"`
	FreshWeak      int `json:"freshWeak"`
}

type TrafficSummary struct {
	Quality  *QualitySummary   `json:"quality,omitempty"`
	Sent     uint64            `json:"sent"`
	Received uint64            `json:"received"`
	Total    int               `json:"total"`
	Running  int               `json:"running"`
	Days     map[string]uint64 `json:"days"`
}

func (m *Manager) TrafficSummary() TrafficSummary {
	result := TrafficSummary{Days: map[string]uint64{}}
	now := time.Now()
	for _, name := range m.Names() {
		result.Total++
		data, err := m.Traffic(name)
		if err != nil {
			continue
		}
		var snap struct {
			Sent, Received uint64
			Timestamp      int64
			Hub            *HubStatus
			Days           map[string]uint64
		}
		if json.Unmarshal(data, &snap) != nil {
			continue
		}
		result.Sent += snap.Sent
		result.Received += snap.Received
		if delta := now.UnixMilli() - snap.Timestamp; delta >= 0 && delta < 5000 {
			result.Running++
			if snap.Hub != nil && snap.Hub.Quality.Fresh(now, snap.Hub.Nodes) {
				q := snap.Hub.Quality
				if result.Quality == nil {
					result.Quality = &QualitySummary{}
				}
				result.Quality.Hubs++
				result.Quality.Nodes += snap.Hub.Nodes
				result.Quality.TCPUnavailable += q.TCPUnavailable
				result.Quality.UDPUnavailable += q.UDPUnavailable
				result.Quality.FreshWeak += q.FreshWeak
			}
		}
		for day, value := range snap.Days {
			result.Days[day] += value
		}
	}
	return result
}
