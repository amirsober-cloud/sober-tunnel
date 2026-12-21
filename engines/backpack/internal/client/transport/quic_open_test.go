package transport

import (
	"context"
	"errors"
	"github.com/quic-go/quic-go"
	"testing"
	"time"
)

func TestQUICStreamCreditWaitEnds(t *testing.T) {
	wait := func(ctx context.Context) (*quic.Stream, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded stream admission")
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := openQUICStream(ctx, 10*time.Millisecond, wait); !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := openQUICStream(ctx, 0, wait); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
