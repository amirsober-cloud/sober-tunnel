package egress

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
)

func TestLogicalStreamIncompleteHeaderTimesOut(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"waiting for type", nil},
		{"TCP incomplete target", []byte{tunproto.StreamTCP, 0, 10, 'a'}},
		{"speedtest incomplete header", []byte{tunproto.StreamSpeedtest, tunproto.SpeedDown}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, server := net.Pipe()
			defer client.Close()
			defer server.Close()
			done := make(chan struct{})
			go func() { handleLogicalStreamWithHeaderTimeout(server, nil, 80*time.Millisecond); close(done) }()
			if len(tc.data) > 0 {
				_ = client.SetWriteDeadline(time.Now().Add(time.Second))
				if _, err := client.Write(tc.data); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("incomplete header was not released")
			}
		})
	}
}

// A complete UDP header removes the initial deadline rather than inheriting
// it into the association's established data flow.
func TestLogicalUDPStreamSurvivesHeaderDeadline(t *testing.T) {
	echo, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, src, err := echo.ReadFromUDP(buf)
			if err != nil {
				return
			}
			echo.WriteToUDP(buf[:n], src)
		}
	}()
	old := dialUDP
	dialUDP = func(string) (*net.UDPConn, error) { return net.DialUDP("udp", nil, echo.LocalAddr().(*net.UDPAddr)) }
	defer func() { dialUDP = old }()
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	done := make(chan struct{})
	go func() { handleLogicalStreamWithHeaderTimeout(server, nil, 100*time.Millisecond); close(done) }()
	defer func() {
		client.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("relay did not stop")
		}
	}()
	_ = client.SetDeadline(time.Now().Add(2 * time.Second))
	if err = tunproto.WriteUDPHeader(client); err != nil {
		t.Fatal(err)
	}
	target := tunproto.Addr{IP: net.IPv4(192, 0, 2, 1), Port: 443}
	var tx, rx tunproto.DatagramBuffer
	for i := 0; i < 2; i++ {
		if i == 1 {
			time.Sleep(250 * time.Millisecond)
		}
		want := []byte{byte(i), 1, 2, 3}
		if err = tx.Write(client, target, want); err != nil {
			t.Fatal(err)
		}
		got, payload, err := rx.Read(client)
		if err != nil || got.HostPort() != target.HostPort() || !bytes.Equal(payload, want) {
			t.Fatalf("datagram %d: %v %x %v", i, got, payload, err)
		}
	}
}

// Observe the exact read-deadline transitions. The target is deliberately
// blocked by existing egress policy; no backend dial or external network is
// used. Matched end-to-end TCP load covers actual relayed payload.
type headerDeadlineRecorder struct {
	net.Conn
	readDeadlines []time.Time
}

func (c *headerDeadlineRecorder) SetReadDeadline(deadline time.Time) error {
	c.readDeadlines = append(c.readDeadlines, deadline)
	return c.Conn.SetReadDeadline(deadline)
}
func TestLogicalTCPHeaderClearsDeadlineBeforeDial(t *testing.T) {
	client, edge := net.Pipe()
	defer client.Close()
	defer edge.Close()
	wrapped := &headerDeadlineRecorder{Conn: edge}
	done := make(chan struct{})
	go func() { handleLogicalStreamWithHeaderTimeout(wrapped, nil, time.Second); close(done) }()
	_ = client.SetWriteDeadline(time.Now().Add(time.Second))
	if err := tunproto.WriteTCPHeader(client, "127.0.0.1:9"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("blocked target handler did not return")
	}
	if len(wrapped.readDeadlines) != 2 || wrapped.readDeadlines[0].IsZero() || !wrapped.readDeadlines[1].IsZero() {
		t.Fatalf("expected a bounded header then a cleared read deadline: %v", wrapped.readDeadlines)
	}
}
