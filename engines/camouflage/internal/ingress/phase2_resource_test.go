//go:build linux

package ingress

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
)

// resourceSample includes the fixture process itself; it is not whole-host RAM.
func resourceSample() (cpu float64, rss int64, heap uint64, alloc uint64, gc uint32) {
	var r syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &r)
	cpu = float64(r.Utime.Sec+r.Stime.Sec) + float64(r.Utime.Usec+r.Stime.Usec)/1e6
	raw, _ := os.ReadFile("/proc/self/status")
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(l, "VmRSS:") {
			rss, _ = strconv.ParseInt(strings.Fields(l)[1], 10, 64)
		}
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return cpu, rss, m.HeapAlloc, m.TotalAlloc, m.NumGC
}

// TestPhase2UDPResource measures local UDP associations without real destinations.
// Optional by design: timing and memory are recorded, not asserted as CI budgets.
func TestPhase2UDPResource(t *testing.T) {
	secs, _ := strconv.Atoi(os.Getenv("PHASE2_SECONDS"))
	if secs == 0 {
		t.Skip("set PHASE2_SECONDS=8 or longer for opt-in resource measurement")
	}
	if secs < 8 || secs > 120 {
		t.Fatal("PHASE2_SECONDS must be 8–120")
	}
	for _, workers := range []int{0, 1, 8, 16, 32} {
		t.Run(fmt.Sprint(workers), func(t *testing.T) {
			type result struct {
				lat []float64
				err error
			}
			results := make([]result, workers)
			clients := make([]*net.UDPConn, workers)
			tunnels := make([]net.Conn, workers)
			for i := 0; i < workers; i++ {
				clients[i], _, tunnels[i] = newUDPRelayPair(t)
				stream := tunnels[i]
				go func() {
					var rx, tx tunproto.DatagramBuffer
					for {
						a, p, e := rx.Read(stream)
						if e != nil {
							return
						}
						if tx.Write(stream, a, p) != nil {
							return
						}
					}
				}()
			}
			var wg sync.WaitGroup
			warm := time.Now().Add(2 * time.Second)
			end := warm.Add(time.Duration(secs) * time.Second)
			payload := make([]byte, 1350)
			for i, c := range clients {
				wg.Add(1)
				go func(i int, c *net.UDPConn) {
					defer wg.Done()
					packet := tunproto.BuildSocksUDPHeader(tunproto.Addr{IP: net.IPv4(192, 0, 2, 1), Port: 443}, payload)
					reply := make([]byte, 2048)
					seq := uint64(0)
					for time.Now().Before(end) {
						tick := time.Now()
						seq++
						binary.BigEndian.PutUint64(packet[10:18], seq)
						_ = c.SetDeadline(tick.Add(2 * time.Second))
						if _, e := c.Write(packet); e != nil {
							results[i].err = e
							return
						}
						n, e := c.Read(reply)
						if e != nil || !bytes.Equal(packet, reply[:n]) {
							results[i].err = fmt.Errorf("reply mismatch: %v", e)
							return
						}
						if tick.After(warm) {
							results[i].lat = append(results[i].lat, float64(time.Since(tick))/1e6)
						}
						time.Sleep(max(0, 10*time.Millisecond-time.Since(tick)))
					}
				}(i, c)
			}
			time.Sleep(time.Until(warm))
			start := time.Now()
			c0, r0, h0, a0, g0 := resourceSample()
			var rss []int64
			var heaps []uint64
			rss = append(rss, r0)
			heaps = append(heaps, h0)
			for time.Now().Before(end) {
				time.Sleep(time.Second)
				_, r, h, _, _ := resourceSample()
				rss = append(rss, r)
				heaps = append(heaps, h)
			}
			wg.Wait()
			c1, _, _, a1, g1 := resourceSample()
			var lat []float64
			for _, r := range results {
				if r.err != nil {
					t.Fatal(r.err)
				}
				lat = append(lat, r.lat...)
			}
			sort.Float64s(lat)
			sort.Slice(rss, func(i, j int) bool { return rss[i] < rss[j] })
			sort.Slice(heaps, func(i, j int) bool { return heaps[i] < heaps[j] })
			p95, p99 := 0.0, 0.0
			if len(lat) > 0 {
				p95 = lat[int(.95*float64(len(lat)-1))]
				p99 = lat[int(.99*float64(len(lat)-1))]
			}
			m := map[string]any{"workers": workers, "completed": len(lat), "cpu_pct": 100 * (c1 - c0) / time.Since(start).Seconds(), "rss_mib": float64(rss[len(rss)/2]) / 1024, "peak_rss_mib": float64(rss[len(rss)-1]) / 1024, "heap_mib": float64(heaps[len(heaps)/2]) / 1048576, "allocated_mib": float64(a1-a0) / 1048576, "gc": g1 - g0, "p95_ms": p95, "p99_ms": p99}
			b, _ := json.Marshal(m)
			fmt.Println("RESOURCE", string(b))
			if workers > 0 && len(lat) == 0 {
				t.Fatal("no traffic")
			}
		})
	}
}
