//go:build linux

package manage

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/utils/network"
	"github.com/quic-go/quic-go"
)

// The native control uses the same QUIC library, single connection, packet
// size and socket buffers as the matched tunnel. It runs only in the isolated
// lab and accepts no external clients. Authenticated TLS is required.
func startMatchedNativeQUIC(t *testing.T, spec TunnelSpec) (string, func() (net.Conn, error)) {
	t.Helper()
	cert, key := testCertPair(t)
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	pem, err := os.ReadFile(cert)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		t.Fatal("invalid fixture certificate")
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	bind := func() *net.UDPConn {
		sock, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127,0,0,1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func(){ sock.Close() })
		if err := sock.SetReadBuffer(spec.SoRcvBuf); err != nil { t.Fatal(err) }
		if err := sock.SetWriteBuffer(spec.SoSndBuf); err != nil { t.Fatal(err) }
		return sock
	}
	config := func() *quic.Config {
		return &quic.Config{MaxIncomingStreams: 1<<16, InitialPacketSize: network.QUICInitialPacketSize,
			KeepAlivePeriod: time.Duration(spec.KeepAlive)*time.Second,
			MaxIdleTimeout: 3*time.Duration(spec.KeepAlive)*time.Second}
	}
	serverSock := bind()
	server, err := quic.Listen(serverSock, &tls.Config{Certificates: []tls.Certificate{pair},
		NextProtos: []string{"matched-native-quic"}, MinVersion: tls.VersionTLS13}, config())
	if err != nil { t.Fatal(err) }
	t.Cleanup(func(){ server.Close() })
	go func(){
		c, err := server.Accept(ctx)
		if err != nil { return }
		defer c.CloseWithError(0, "native test ended")
		for {
			st, err := c.AcceptStream(ctx)
			if err != nil { return }
			go func(){
				defer st.Close()
				defer st.CancelRead(0)
				_, _ = io.Copy(st, st)
			}()
		}
	}()
	clientSock := bind()
	setup, done := context.WithTimeout(ctx, 10*time.Second)
	defer done()
	conn, err := quic.Dial(setup, clientSock, serverSock.LocalAddr(), &tls.Config{
		RootCAs: roots, ServerName: "127.0.0.1", NextProtos: []string{"matched-native-quic"},
		MinVersion: tls.VersionTLS13}, config())
	if err != nil { t.Fatal(err) }
	t.Cleanup(func(){ conn.CloseWithError(0, "native test ended") })
	return serverSock.LocalAddr().String(), func()(net.Conn,error){
		attempt, finish := context.WithTimeout(ctx, 8*time.Second)
		defer finish()
		st, err := conn.OpenStreamSync(attempt)
		if err != nil { return nil,err }
		return network.NewQUICStreamConn(st,conn), nil
	}
}
