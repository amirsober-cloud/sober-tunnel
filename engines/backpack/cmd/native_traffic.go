package cmd

import "sync/atomic"

// Native devices report cumulative counters. Each device instance starts at
// zero, while one collector spans every retry until the engine is stopped.
type nativeTraffic struct{ rx, tx atomic.Uint64 }

// session is called once per device. Its callback runs on the device loop.
func (t *nativeTraffic) session() func(uint64, uint64) {
	var lastRX, lastTX uint64
	return func(rx, tx uint64) {
		if rx < lastRX {
			lastRX = 0
		}
		if tx < lastTX {
			lastTX = 0
		}
		t.rx.Add(rx - lastRX)
		t.tx.Add(tx - lastTX)
		lastRX, lastTX = rx, tx
	}
}
