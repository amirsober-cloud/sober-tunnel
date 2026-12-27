package metrics

import "testing"

func TestTrafficCounterAllocationBudget(t *testing.T) {
	beforeIn, beforeOut := bytesIn.Load(), bytesOut.Load()
	defer bytesIn.Store(beforeIn)
	defer bytesOut.Store(beforeOut)
	if n := testing.AllocsPerRun(1000, func() { AddBytes(7, 13) }); n > 0 {
		t.Fatalf("counter allocated %.2f times per update", n)
	}
	// AllocsPerRun includes a warm-up call.
	if bytesIn.Load()-beforeIn != 7007 || bytesOut.Load()-beforeOut != 13013 {
		t.Fatal("directional counters drifted")
	}
}
func BenchmarkDirectionalCounters(b *testing.B) {
	defer bytesIn.Store(bytesIn.Load())
	defer bytesOut.Store(bytesOut.Load())
	b.ReportAllocs()
	for b.Loop() {
		AddBytes(7, 13)
	}
}
