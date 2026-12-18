package securestream

import (
	"testing"
	"time"
)

func TestReplayRotation(t *testing.T) {
	f := NewReplayFilter(3)
	accept := func(key string) bool { return f.Accept([]byte(key)) }
	for _, key := range []string{"a", "b", "c", "d"} {
		if !accept(key) {
			t.Fatal(key)
		}
	}
	if accept("b") || accept("c") || accept("d") || len(f.seen) != 3 {
		t.Fatal("recent entries lost")
	}
	f.order[f.seen["d"]].until = time.Now().Add(-time.Minute)
	if !accept("d") || !accept("e") || !accept("f") || accept("d") {
		t.Fatal("old slot evicted refreshed entry")
	}
}
