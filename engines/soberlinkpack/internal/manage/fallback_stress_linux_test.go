//go:build linux

package manage

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"
)

// TestPairedStandbyUnderKernelLoss runs the existing real paired transport
// fixture with additional traffic and kernel impairment. Never manipulate
// an ordinary host interface: CI launches this only inside a fresh netns.
func TestPairedStandbyUnderKernelLoss(t *testing.T) {
	if os.Getenv("SOBER_STANDBY_STRESS") != "isolated" {
		t.Skip("requires disposable isolated network namespace")
	}
	ifaces, err := net.Interfaces()
	if err != nil || len(ifaces) != 1 || ifaces[0].Name != "lo" {
		t.Fatalf("refusing impairment outside loopback-only netns: %v", err)
	}
	t.Cleanup(func() { _ = exec.Command("tc", "qdisc", "del", "dev", "lo", "root").Run() })
	pairedStandby(t, true)
}

func standbyNetem(t *testing.T, loss int) {
	t.Helper()
	args := []string{"qdisc", "replace", "dev", "lo", "root", "netem", "limit", "10000", "delay", "20ms", "5ms", "loss", fmt.Sprintf("%d%%", loss)}
	if out, err := exec.Command("tc", args...).CombinedOutput(); err != nil {
		t.Fatalf("netem failed: %v %s", err, out)
	}
}

func standbyClearNetem(t *testing.T) {
	t.Helper()
	if out, err := exec.Command("tc", "qdisc", "del", "dev", "lo", "root").CombinedOutput(); err != nil {
		t.Fatalf("netem cleanup: %v %s", err, out)
	}
}

func standbyDropCount(t *testing.T, loss int) {
	t.Helper()
	out, err := exec.Command("tc", "-s", "qdisc", "show", "dev", "lo").CombinedOutput()
	if err != nil {
		t.Fatalf("qdisc statistics: %v %s", err, out)
	}
	m := regexp.MustCompile(`dropped ([0-9]+)`).FindStringSubmatch(string(out))
	if len(m) != 2 {
		t.Fatalf("missing kernel drop statistics: %s", out)
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || (loss > 0 && n == 0) {
		t.Errorf("no observed kernel packet drops at configured loss %d%%: %s", loss, out)
	}
	t.Logf("STANDBY_NETEM configured_loss_pct=%d kernel_dropped=%d", loss, n)
}

type standbySample struct {
	elapsed time.Duration
	err error
}

// All workers send unique payloads. No retry or substitution of a successful
// health check for a failed application connection. Each burst starts together.
func standbyLoad(t *testing.T, target, label string, workers int) {
	t.Helper()
	standbyLoadWithDial(t, label, workers, func() (net.Conn, error) {
		return net.DialTimeout("tcp", target, 8*time.Second)
	})
}

func standbyLoadWithDial(t *testing.T, label string, workers int, dial func() (net.Conn, error)) {
	t.Helper()
	const rounds = 3
	const payloadSize = 64 << 10
	samples := make(chan standbySample, workers*rounds)
	began := time.Now()
	for round := 0; round < rounds; round++ {
		var wg, ready sync.WaitGroup
		ready.Add(workers)
		gate := make(chan struct{})
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func(round, i int) {
				defer wg.Done()
				seed := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d", label, round, i)))
				payload := bytes.Repeat(seed[:], payloadSize/len(seed))
				ready.Done()
				<-gate
				start := time.Now()
				err := standbyDialEcho(dial, payload)
				samples <- standbySample{time.Since(start), err}
			}(round, i)
		}
		ready.Wait()
		close(gate)
		wg.Wait()
	}
	close(samples)
	var latencies []time.Duration
	errors := 0
	for s := range samples {
		if s.err != nil {
			errors++
			if errors <= 5 {
				t.Logf("load error: %v", s.err)
			}
		} else {
			latencies = append(latencies, s.elapsed)
		}
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	pct := func(q float64) float64 {
		if len(latencies) == 0 {
			return -1
		}
		return float64(latencies[int(q*float64(len(latencies)-1))].Microseconds()) / 1000
	}
	seconds := time.Since(began).Seconds()
	t.Logf("STANDBY_LOAD path=%s workers=%d attempts=%d ok=%d errors=%d p50_ms=%.2f p95_ms=%.2f p99_ms=%.2f echo_mbps=%.2f",
		label, workers, workers*rounds, len(latencies), errors, pct(.5), pct(.95), pct(.99),
		float64(len(latencies)*payloadSize*16)/seconds/1e6)
	if errors != 0 {
		t.Errorf("%s: %d of %d application connections failed", label, errors, workers*rounds)
	}
}

func standbyOneEcho(target string, payload []byte) error {
	return standbyDialEcho(func() (net.Conn, error) {
		return net.DialTimeout("tcp", target, 8*time.Second)
	}, payload)
}

func standbyDialEcho(dial func() (net.Conn, error), payload []byte) error {
	conn, err := dial()
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(25*time.Second)); err != nil {
		return err
	}
	return standbyExchange(conn, payload)
}

func standbyExchange(conn net.Conn, payload []byte) error {
	wrote := make(chan error, 1)
	go func() {
		n, err := conn.Write(payload)
		if err == nil && n != len(payload) {
			err = io.ErrShortWrite
		}
		wrote <- err
	}()
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, got); err != nil {
		_ = conn.Close()
		<-wrote
		return err
	}
	if err := <-wrote; err != nil {
		return err
	}
	if !bytes.Equal(payload, got) {
		return fmt.Errorf("payload corrupted")
	}
	return nil
}

// Test a clean path first, then independent load bursts at each loss level.
// The qdisc covers the entire synthetic loopback path, not just outer packets.
func standbyStressPath(t *testing.T, target, name string) {
	t.Helper()
	standbyLoad(t, target, name+"-clean", 64)
	standbyLoad(t, target, name+"-clean", 128)
	for _, loss := range []int{1, 3, 5} {
		standbyNetem(t, loss)
		standbyLoad(t, target, fmt.Sprintf("%s-loss%d", name, loss), 64)
		standbyLoad(t, target, fmt.Sprintf("%s-loss%d", name, loss), 128)
		if loss == 3 {
			standbySustained(t, target, name+"-loss3")
		}
		standbyDropCount(t, loss)
		standbyClearNetem(t)
	}
}

// 64 simultaneous long-lived synthetic streams, each with a 32KiB segment
// every second. A segment that takes >1s misses its playback-like deadline,
// even if TCP eventually delivers it correctly.
func standbySustained(t *testing.T, target, label string) {
	t.Helper()
	standbySustainedWithDial(t, label, 64, func() (net.Conn, error) {
		return net.DialTimeout("tcp", target, 8*time.Second)
	}, nil)
}

func standbySustainedWithDial(t *testing.T, label string, workers int, dial func() (net.Conn, error), probe func()) {
	t.Helper()
	const segments, payloadSize = 30, 32 << 10
	type streamResult struct {
		ok, slow int
		err error
	}
	out := make(chan streamResult, workers)
	var ready sync.WaitGroup
	ready.Add(workers)
	gate := make(chan struct{})
	for i := 0; i < workers; i++ {
		go func(i int) {
			ready.Done()
			<-gate
			var result streamResult
			defer func() { out <- result }()
			conn, err := dial()
			if err != nil {
				result.err = err
				return
			}
			defer conn.Close()
			for segment := 0; segment < segments; segment++ {
				started := time.Now()
				seed := sha256.Sum256([]byte(fmt.Sprintf("%s:stream:%d:%d", label, i, segment)))
				payload := bytes.Repeat(seed[:], payloadSize/len(seed))
				if err := conn.SetDeadline(started.Add(8*time.Second)); err != nil {
					result.err = err
					return
				}
				if err := standbyExchange(conn, payload); err != nil {
					result.err = err
					return
				}
				result.ok++
				elapsed := time.Since(started)
				if elapsed > time.Second {
					result.slow++
				}
				if segment < segments-1 {
					time.Sleep(max(0, time.Second-elapsed))
				}
			}
		}(i)
	}
	ready.Wait()
	close(gate)
	if probe != nil {
		// Fresh application connections compete with already active traffic.
		time.Sleep(2*time.Second)
		probe()
	}
	ok, slow, failed := 0, 0, 0
	for i := 0; i < workers; i++ {
		r := <-out
		ok, slow = ok+r.ok, slow+r.slow
		if r.err != nil {
			failed++
			if failed <= 5 {
				t.Logf("sustained stream: %v", r.err)
			}
		}
	}
	t.Logf("STANDBY_STREAM path=%s streams=%d segments_ok=%d segments_expected=%d slow_segments=%d failed_streams=%d", label, workers, ok, workers*segments, slow, failed)
	if failed != 0 || ok != workers*segments {
		t.Errorf("sustained synthetic stream failures: %d / %d", failed, workers)
	}
}
