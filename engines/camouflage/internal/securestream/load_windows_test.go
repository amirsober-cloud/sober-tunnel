//go:build loadbench

package securestream

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestLocalLoad(t *testing.T) {
	dll := syscall.NewLazyDLL("kernel32.dll")
	query := dll.NewProc("QueryPerformanceCounter")
	var freq int64
	if ok, _, _ := dll.NewProc("QueryPerformanceFrequency").Call(uintptr(unsafe.Pointer(&freq))); ok == 0 || freq <= 0 {
		t.Fatal("timer unavailable")
	}
	ticks := func() int64 {
		var v int64
		ok, _, _ := query.Call(uintptr(unsafe.Pointer(&v)))
		if ok == 0 {
			panic("timer failure")
		}
		return v
	}
	for _, n := range []int{1, 4, 16} {
		start := make(chan struct{})
		stop := make(chan struct{})
		var ready, workers sync.WaitGroup
		ready.Add(n)
		workers.Add(n)
		var bulk atomic.Int64
		var samples []int64
		for i := range n {
			go func() {
				defer workers.Done()
				a, z := net.Pipe()
				defer a.Close()
				defer z.Close()
				const key = "local-benchmark-only-0123456789"
				size := 32768
				if i == 0 {
					size = 64
				}
				go func() {
					defer z.Close()
					srv, err := ServerHandshake(z, z, key, nil)
					buf := make([]byte, size)
					for err == nil {
						if _, err = io.ReadFull(srv, buf); err == nil {
							_, err = srv.Write(buf)
						}
					}
				}()
				c, err := ClientHandshake(a, a, key)
				if err != nil {
					ready.Done()
					t.Error(err)
					return
				}
				in := bytes.Repeat([]byte{0x51}, size)
				out := make([]byte, size)
				ready.Done()
				<-start
				var count int64
				for {
					select {
					case <-stop:
						if i != 0 {
							bulk.Add(count * int64(size*2))
						}
						return
					default:
					}
					var t0 int64
					if i == 0 {
						t0 = ticks()
					}
					if _, err := c.Write(in); err != nil {
						t.Error(err)
						return
					}
					if _, err := io.ReadFull(c, out); err != nil || !bytes.Equal(in, out) {
						t.Error("echo failed", err)
						return
					}
					count++
					if i == 0 {
						samples = append(samples, (ticks()-t0)*1000000000/freq)
						time.Sleep(time.Millisecond)
					}
				}
			}()
		}
		ready.Wait()
		began := time.Now()
		close(start)
		time.Sleep(3 * time.Second)
		close(stop)
		workers.Wait()
		seconds := time.Since(began).Seconds()
		if len(samples) == 0 {
			t.Fatal("missing samples")
		}
		sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
		p := func(q int) float64 { return float64(samples[(len(samples)*q+99)/100-1]) / 1000 }
		fmt.Printf("LOAD %d %d %.3f %.3f %.3f %.2f\n", n, len(samples), p(50), p(95), p(99), float64(bulk.Load())/seconds/1e6)
	}
}
