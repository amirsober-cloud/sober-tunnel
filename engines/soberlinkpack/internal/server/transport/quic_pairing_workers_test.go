package transport

import "testing"

func TestQUICPairingWorkerBound(t *testing.T) {
	for _, tc := range []struct{ ordinary, want int }{{0,2},{1,2},{2,4},{3,6},{4,8},{8,8}} {
		if got:=quicPairingWorkers(tc.ordinary); got!=tc.want {
			t.Fatalf("ordinary=%d: got %d workers, want %d",tc.ordinary,got,tc.want)
		}
	}
}
