package l3

import "testing"

func TestBatchScratch(t *testing.T) {
	var slots [batchSize][]byte
	for i := range slots {
		slots[i] = append(batchScratch(nil, 1400, 2048), byte(i))
	}
	for i, slot := range slots {
		if cap(slot) != 2048 || slot[0] != byte(i) {
			t.Fatal("unexpected capacity or shared storage", i)
		}
		reused := batchScratch(slot, 2048, 2048)
		if len(reused) != 0 || &reused[:1][0] != &slot[0] {
			t.Fatal("did not reuse slot")
		}
	}
	grown := batchScratch(slots[0], 2049, 2048)
	if cap(grown) < maxMTU+256 {
		t.Fatal("insufficient jumbo capacity")
	}
	if cap(batchScratch(grown, 65535, 2048)) < 65535 {
		t.Fatal("oversize send truncated")
	}
}

func BenchmarkReceiveScratch(b *testing.B) {
	for _, tc := range []struct {
		name   string
		active int
		eager  bool
	}{
		{"eager", batchSize, true}, {"single", 1, false}, {"full", batchSize, false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var slots [batchSize][]byte
				for i := 0; i < tc.active; i++ {
					if tc.eager {
						slots[i] = make([]byte, 0, maxMTU+256)
					} else {
						slots[i] = batchScratch(nil, 1400, 2048)
					}
				}
				scratchSink = slots[tc.active-1]
			}
			scratchSink = nil
		})
	}
}

var scratchSink []byte
