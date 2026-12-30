package transport

import "testing"

func TestQUICOverlapRequiresTestedPool(t *testing.T) {
	for _,pool:=range []int{-1,0,1,2,3,4,8,16} {
		if got:=quicOverlapEligible(pool); got!=(pool>=4) {
			t.Fatalf("pool %d eligible=%t",pool,got)
		}
	}
}
