package transport

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/config"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/utils"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/utils/network"
	"github.com/gorilla/websocket"
)

func idleTestCertificate(t *testing.T) (string, string, *tls.Config) {
	t.Helper()
	cert, err := network.GenerateSelfSigned("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cp, kp := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})
	if err = os.WriteFile(cp, certPEM, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(kp, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0600); err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(certPEM) {
		t.Fatal("bad test cert")
	}
	return cp, kp, &tls.Config{RootCAs: roots, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}
}

func TestOrdinaryHTTPIdleClosesWithoutClosingUpgradedWSS(t *testing.T) {
	old := tunnelHTTPIdleTimeout
	tunnelHTTPIdleTimeout = 200 * time.Millisecond
	defer func() { tunnelHTTPIdleTimeout = old }()
	cert, key, tlsClient := idleTestCertificate(t)
	for _, mode := range []config.TransportType{config.WS, config.WSS, config.WSMUX, config.WSSMUX} {
		t.Run(string(mode), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			addr := freeAddr(t)
			token := "audit-local-token"
			var srv interface {
				Start()
				Wait(context.Context)
			}
			if mode == config.WS || mode == config.WSS {
				srv = NewWSServer(ctx, &WsConfig{BindAddr: addr, Token: token, ChannelSize: 8, Heartbeat: 600 * time.Millisecond, KeepAlive: time.Second, Mode: mode, TLSCertFile: cert, TLSKeyFile: key, SimpleAuth: true}, silentLogger())
			} else {
				srv = NewWSMuxServer(ctx, &WsMuxConfig{BindAddr: addr, Token: token, ChannelSize: 8, Heartbeat: 600 * time.Millisecond, KeepAlive: time.Second, Mode: mode, TLSCertFile: cert, TLSKeyFile: key, SimpleAuth: true, MuxCon: 2, MuxVersion: 2, MaxFrameSize: 4096, MaxReceiveBuffer: 1 << 16, MaxStreamBuffer: 4096}, silentLogger())
			}
			go srv.Start()
			defer func() { cancel(); srv.Wait(context.Background()) }()
			var c net.Conn = dialRetry(t, addr)
			defer c.Close()
			if mode == config.WSS || mode == config.WSSMUX {
				tc := tls.Client(c, tlsClient.Clone())
				_ = tc.SetDeadline(time.Now().Add(2 * time.Second))
				if err := tc.Handshake(); err != nil {
					t.Fatal(err)
				}
				c = tc
			}
			br := bufio.NewReader(c)
			get := func() {
				t.Helper()
				_ = c.SetDeadline(time.Now().Add(2 * time.Second))
				if _, err := fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n"); err != nil {
					t.Fatal(err)
				}
				r, err := http.ReadResponse(br, nil)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = io.Copy(io.Discard, r.Body); err != nil {
					t.Fatal(err)
				}
				r.Body.Close()
				if r.StatusCode != 200 {
					t.Fatal(r.StatusCode)
				}
			}
			get()
			get() // ordinary persistent requests still work before the idle deadline.
			_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
			if _, err := br.ReadByte(); err == nil {
				t.Fatal("unexpected response on idle connection")
			} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
				t.Fatal("ordinary HTTP socket remained idle without server closure")
			}
			if mode == config.WSS {
				d := websocket.Dialer{TLSClientConfig: tlsClient.Clone(), HandshakeTimeout: 2 * time.Second}
				// An explicitly authenticated test pool channel. This fixture uses
				// simple_auth only; regular bound authentication is covered by e2e.
				h := http.Header{"Authorization": {"Bearer " + token}}
				ws, _, err := d.Dial("wss://"+addr+"/tunnel", h)
				if err != nil {
					t.Fatal(err)
				}
				defer ws.Close()
				_ = ws.SetReadDeadline(time.Now().Add(2 * time.Second))
				// First application-level keepalive is after the shortened HTTP idle
				// deadline: the upgraded connection must still receive it.
				_, msg, err := ws.ReadMessage()
				if err != nil || len(msg) != 1 || msg[0] != utils.SG_Ping {
					t.Fatalf("upgraded WSS affected by HTTP idle timeout: %x %v", msg, err)
				}
			}
		})
	}
}
