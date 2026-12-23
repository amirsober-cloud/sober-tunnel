package l3

// batchScratch reserves storage only for slots actually used. Each slot
// keeps its own backing array until the entire batch has been consumed.
// Large frames grow straight to the receive ceiling to avoid repeated
// allocations during MTU discovery. Oversize sends still get full space.
func batchScratch(buf []byte, need, initial int) []byte {
	if cap(buf) < need {
		if need > initial && need <= 2048 {
			initial = 2048
		} else if need > initial {
			initial = max(need, maxMTU+256)
		}
		return make([]byte, 0, initial)
	}
	return buf[:0]
}
