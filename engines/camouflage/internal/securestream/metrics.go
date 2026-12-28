package securestream

import (
	"encoding/json"
	"net"
	"os"
	"sync/atomic"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/telemetry"
)

var sentBytes, receivedBytes atomic.Uint64

type dailyTransfer struct {
	Sent     uint64 `json:"sent"`
	Received uint64 `json:"received"`
}
type HubStatus = telemetry.HubStatus

var hubStatus atomic.Pointer[HubStatus]

func PublishHubHealth(nodes, offline int) {
	hubStatus.Store(&HubStatus{Nodes: nodes, Offline: offline})
}

// PublishHubQuality receives a fresh immutable snapshot from the existing hub scan.
func PublishHubQuality(status *HubStatus) {
	hubStatus.Store(status)
}

type trafficSnapshot struct {
	Hub        *HubStatus               `json:"hub,omitempty"`
	Directions map[string]dailyTransfer `json:"directions,omitempty"`
	Sent       uint64                   `json:"sent"`
	Received   uint64                   `json:"received"`
	Started    int64                    `json:"started"`
	Timestamp  int64                    `json:"timestamp"`
	Days       map[string]uint64        `json:"days"`
}

// StartMetrics preserves totals across restarts; daily figures begin at upgrade.
func StartMetrics(path string) {
	var old trafficSnapshot
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &old)
	}
	baseSent, baseRecv := old.Sent, old.Received
	var previous dailyTransfer
	publish := func() {
		sample := dailyTransfer{sentBytes.Load(), receivedBytes.Load()}
		old.record(time.Now().UTC(), previous, sample)
		previous = sample
		old.Sent, old.Received = baseSent+sample.Sent, baseRecv+sample.Received
		old.Hub = hubStatus.Load()
		data, err := json.Marshal(old)
		if err != nil {
			return
		}
		tmp := path + ".tmp"
		if os.WriteFile(tmp, data, 0600) == nil {
			_ = os.Rename(tmp, path)
		}
	}
	old.Started = time.Now().UnixNano()
	publish()
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for range ticker.C {
			publish()
		}
	}()
}

// MeterAuthenticatedConn accounts for plaintext on mimics whose TLS layer
// supplies encryption instead of SecureConn. Apply only after authentication;
// unauthenticated probes and decoy replies must not count as tunnel traffic.
func MeterAuthenticatedConn(conn net.Conn) net.Conn {
	return &meteredConn{Conn: conn}
}

type meteredConn struct{ net.Conn }

func (c *meteredConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	receivedBytes.Add(uint64(n))
	return n, err
}
func (c *meteredConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	sentBytes.Add(uint64(n))
	return n, err
}

// Keep legacy daily totals intact. Older snapshots cannot give a direction
// for bytes already counted before the first directional sample.
func (s *trafficSnapshot) record(now time.Time, previous, current dailyTransfer) {
	if s.Days == nil {
		s.Days = make(map[string]uint64)
	}
	if s.Directions == nil {
		s.Directions = make(map[string]dailyTransfer)
	}
	now = now.UTC()
	day := now.Format(time.DateOnly)
	d := s.Directions[day]
	tx, rx := current.Sent-previous.Sent, current.Received-previous.Received
	d.Sent += tx
	d.Received += rx
	s.Directions[day] = d
	s.Days[day] += tx + rx
	cutoff := now.AddDate(0, 0, -30).Format(time.DateOnly)
	for key := range s.Days {
		if key < cutoff {
			delete(s.Days, key)
			delete(s.Directions, key)
		}
	}
	s.Timestamp = now.UnixMilli()
}
