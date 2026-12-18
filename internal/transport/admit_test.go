package transport

import (
	"github.com/amirsober-cloud/sober-tunnel/internal/admission"
	"github.com/amirsober-cloud/sober-tunnel/internal/config"
	"net"
	"testing"
	"time"
)

func TestQUICIdlePeerDoesNotDelayNextStream(t *testing.T) {
	q := NewQUIC(config.QUICConfig{})
	l, err := q.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var g admission.Gate
	received := make(chan byte, 2)
	handle := func(c net.Conn, release func()) {
		defer c.Close()
		defer release()
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		var b [1]byte
		if _, err := c.Read(b[:]); err == nil {
			received <- b[0]
		}
	}
	for i := 0; i < 2; i++ {
		c, err := q.Connect(l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if err := AcceptOne(l, &g, handle); err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			if _, err := c.Write([]byte{7}); err != nil {
				t.Fatal(err)
			}
		}
	}
	select {
	case b := <-received:
		if b != 7 {
			t.Fatal(b)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second stream delayed")
	}
}
