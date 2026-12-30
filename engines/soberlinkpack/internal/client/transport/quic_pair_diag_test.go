package transport

import (
	"context"
	"testing"
	"time"
)

func TestQUICPairDiagnosticObservesDemandWithoutChangingLaunch(t *testing.T) {
	requests := make(chan time.Time, 2)
	requests <- time.Now().Add(-time.Second)
	requests <- time.Now().Add(time.Second)
	close(requests)
	var reservations, launches, releases int
	var events []string
	var attempts []int
	serveWSDemandObserved(context.Background(), requests,
		func() (func(), bool) {
			reservations++
			if reservations == 1 { return nil, false }
			return func() { releases++ }, true
		},
		func(release func()) bool {
			launches++
			release()
			return true
		},
		func(event string, age time.Duration, n int) {
			if age < 0 { t.Errorf("negative demand age: %v", age) }
			events = append(events,event)
			attempts = append(attempts,n)
		})
	if len(events)!=2 || events[0]!="expired" || events[1]!="launched" ||
		attempts[0]!=0 || attempts[1]!=2 || launches!=1 || releases!=1 {
		t.Fatalf("events=%v attempts=%v launches=%d releases=%d",events,attempts,launches,releases)
	}
}
