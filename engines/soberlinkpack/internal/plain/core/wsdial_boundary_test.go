package core

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/config"
	"github.com/gorilla/websocket"
)

// The server writes the first raw mux bytes in the same write as its Upgrade
// response. Exercise the actual plain dial path, including TLS, not only the
// shared boundary wrapper. The later bytes must still follow in order.
func TestPlainMuxKeepsCoalescedUpgradeBytes(t *testing.T) {
	for _, mode := range []config.TransportType{config.WSMUX, config.WSSMUX} {
		t.Run(string(mode), func(t *testing.T) {
			serverErr := make(chan error, 1)
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				c, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					serverErr <- err
					return
				}
				defer c.Close()
				hash := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
				_, err = fmt.Fprintf(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\nfirst", base64.StdEncoding.EncodeToString(hash[:]))
				if err != nil {
					serverErr <- err
					return
				}
				time.Sleep(100 * time.Millisecond)
				_, err = io.WriteString(c, " then")
				serverErr <- err
			})
			var srv *httptest.Server
			if mode == config.WSSMUX {
				srv = httptest.NewTLSServer(handler)
			} else {
				srv = httptest.NewServer(handler)
			}
			defer srv.Close()
			conn, err := WebSocketDialer(context.Background(), nil, srv.Listener.Addr().String(), "", "/tunnel", time.Second, 30*time.Second, true, "test-token", mode, 1, 0, 0)
			if err != nil {
				t.Fatalf("dial: %v", err)
			}
			defer conn.Close()
			raw := conn.NetConn()
			_ = raw.SetReadDeadline(time.Now().Add(2 * time.Second))
			got := make([]byte, len("first then"))
			n, err := io.ReadFull(raw, got)
			if err != nil || string(got) != "first then" {
				t.Errorf("read %q, %v; want %q", got[:n], err, "first then")
			}
			select {
			case err := <-serverErr:
				if err != nil {
					t.Fatalf("server: %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("server did not finish")
			}
		})
	}
}

// Control briefly shares the same dialer but remains a real WebSocket and its
// TLS state is used to bind peer authentication. Do not wrap it as raw mux.
func TestPlainMuxControlKeepsTLSStateAndFrames(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		_ = ws.WriteMessage(websocket.BinaryMessage, []byte("control"))
	}))
	defer srv.Close()
	conn, err := WebSocketDialer(context.Background(), nil, srv.Listener.Addr().String(), "", "/channel", time.Second, 30*time.Second, true, "test-token", config.WSSMUX, 1, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if state := TLSState(conn); state == nil || !state.HandshakeComplete {
		t.Fatal("control channel lost TLS state")
	}
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	kind, data, err := conn.ReadMessage()
	if err != nil || kind != websocket.BinaryMessage || string(data) != "control" {
		t.Fatalf("read control frame %d %q: %v", kind, data, err)
	}
}
