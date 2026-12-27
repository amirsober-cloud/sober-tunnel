package alerthist

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestConcurrentWatchdogEventsDeliveredOnce(t *testing.T) {
	old := Dir
	Dir = t.TempDir()
	defer func() { Dir = old }()
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() { RecordEvent(fmt.Sprint(i)) })
	}
	events, cursor := CollectAndRecord(time.Time{}, []string{"own"}, nil, true)
	wg.Wait()
	tail, _ := CollectAndRecord(cursor, nil, nil, true)
	if len(events)+len(tail) != 12 || len(Load().Events) != 13 {
		t.Fatal(events, tail, Load())
	}
}
