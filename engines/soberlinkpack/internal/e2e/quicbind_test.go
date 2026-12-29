package e2e

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/server"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/utils"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/utils/network"
)

// The reverse QUIC transport does not verify the server's certificate, so
// anything on the path can terminate the TLS. It used to be handed the token
// for its trouble: the client sent it as the control claim and on every data
// stream, and the server echoed it back. These put a real man in the middle —
// one that terminates QUIC on both sides and relays every stream byte for
// byte — and check that it learns nothing and gets nowhere.

// quicMITM accepts the client's QUIC connection with its own certificate, dials
// the real server with a second connection, and pipes each stream the client
// opens onto a fresh stream to the server. Everything the client sends is kept.
type quicMITM struct {
	addr string
	mu   sync.Mutex
	seen bytes.Buffer
}

func (m *quicMITM) saw() []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]byte(nil), m.seen.Bytes()...)
}

type recordingWriter struct{ m *quicMITM }

func (w recordingWriter) Write(p []byte) (int, error) {
	w.m.mu.Lock()
	w.m.seen.Write(p)
	w.m.mu.Unlock()
	return len(p), nil
}

func startQUICMITM(t *testing.T, upstream string) *quicMITM {
	t.Helper()
	ln, err := network.QUICListen("127.0.0.1:0", network.QUICSettings{MaxIdleTimeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); ln.Close() })
	m := &quicMITM{addr: ln.Addr().String()}

	go func() {
		for {
			in, err := ln.Accept(ctx)
			if err != nil {
				return
			}
			go func(in *quic.Conn) {
				out, err := network.QUICDial(ctx, upstream, network.QUICSettings{MaxIdleTimeout: 30 * time.Second})
				if err != nil {
					in.CloseWithError(0, "")
					return
				}
				for {
					s, err := in.AcceptStream(ctx)
					if err != nil {
						out.CloseWithError(0, "")
						return
					}
					u, err := out.OpenStreamSync(ctx)
					if err != nil {
						s.Close()
						continue
					}
					go func() { io.Copy(io.MultiWriter(u, recordingWriter{m}), s); u.Close() }()
					go func() { io.Copy(s, u); s.Close() }()
				}
			}(in)
		}
	}()
	return m
}

func startQUICServer(t *testing.T, tunnelPort, entryPort int, backend, token string) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	srv := server.NewServer(baseServerConfig("quic", tunnelPort, entryPort, backend, token), ctx)
	wg.Add(1)
	go func() { defer wg.Done(); srv.Start() }()
	t.Cleanup(func() { stop(); srv.Stop(); wg.Wait() })
	time.Sleep(300 * time.Millisecond)
}

func TestAQUICManInTheMiddleNeverSeesTheToken(t *testing.T) {
	backend := startEchoBackend(t)
	tunnelPort, entryPort := freePort(t), freePort(t)
	const token = "quic-mitm-token-must-never-leak-0123"
	startQUICServer(t, tunnelPort, entryPort, backend.addr, token)

	mitm := startQUICMITM(t, fmt.Sprintf("127.0.0.1:%d", tunnelPort))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tun := startClientAgainst(t, ctx, baseClientConfig("quic", mitm.addr, token, nil), entryPort, tunnelPort)

	// Long enough for several full claim attempts through the relay.
	if err := tun.waitReady(8 * time.Second); err == nil {
		t.Fatal("the tunnel came up through a man in the middle that holds a different TLS session")
	}
	seen := mitm.saw()
	if len(seen) == 0 {
		t.Fatal("the relay saw nothing, so this proved nothing — the client never reached it")
	}
	if bytes.Contains(seen, []byte(token)) {
		t.Fatalf("the man in the middle read the token off the wire (%d bytes relayed)", len(seen))
	}
}

// Without anything in between, the bound handshake works end to end.
func TestAQUICTunnelWithoutAManInTheMiddleComesUp(t *testing.T) {
	backend := startEchoBackend(t)
	tunnelPort, entryPort := freePort(t), freePort(t)
	const token = "quic-direct-token-0123456789abcd"
	startQUICServer(t, tunnelPort, entryPort, backend.addr, token)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tun := startClientAgainst(t, ctx,
		baseClientConfig("quic", fmt.Sprintf("127.0.0.1:%d", tunnelPort), token, nil), entryPort, tunnelPort)
	if err := tun.waitReady(tunnelReadyTimeout); err != nil {
		t.Fatalf("a bound quic tunnel never came up: %v", err)
	}
	if err := tun.roundTrip(randomPayload(t, 64*1024)); err != nil {
		t.Fatal(err)
	}
}

// A client from before the binding sends the token itself, and a new server
// still takes it — which is what lets the server be upgraded first. It must get
// the token back, which is the answer that client checks for.
func TestANewQUICServerStillAcceptsAnOldClient(t *testing.T) {
	backend := startEchoBackend(t)
	tunnelPort, entryPort := freePort(t), freePort(t)
	const token = "quic-legacy-token-0123456789abcd"
	startQUICServer(t, tunnelPort, entryPort, backend.addr, token)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := network.QUICDial(ctx, fmt.Sprintf("127.0.0.1:%d", tunnelPort), network.QUICSettings{})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseWithError(0, "")
	st, err := conn.OpenStreamSync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	control := network.NewQUICStreamConn(st, conn)
	if err := utils.SendBinaryTransportString(control, token, utils.SG_Chan); err != nil {
		t.Fatal(err)
	}
	control.SetReadDeadline(time.Now().Add(5 * time.Second))
	got, sig, err := utils.ReceiveBinaryTransportString(control)
	if err != nil {
		t.Fatalf("an old-style claim got no answer: %v", err)
	}
	if sig != utils.SG_Chan || got != token {
		t.Fatalf("an old-style claim got %q (signal %d), want the token back", got, sig)
	}
	_ = net.Conn(control)
}

// A token-bound client can opt in without opening a single idle data stream.
// The server must initiate a stream on that very connection, prove itself,
// and deliver the application bytes without an SG_Chan request round trip.
func TestQUICServerInitiatesAuthenticatedDataStream(t *testing.T) {
	backend := startEchoBackend(t)
	tunnelPort, entryPort := freePort(t), freePort(t)
	for entryPort == tunnelPort {
		entryPort = freePort(t)
	}
	const token = "quic-native-server-proof-test"
	startQUICServer(t, tunnelPort, entryPort, backend.addr, token)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	qc, err := network.QUICDial(ctx, fmt.Sprintf("127.0.0.1:%d", tunnelPort), network.QUICSettings{})
	if err != nil {t.Fatal(err)}
	defer qc.CloseWithError(0, "")
	st, err := qc.OpenStreamSync(ctx)
	if err != nil {t.Fatal(err)}
	control := network.NewQUICStreamConn(st, qc)
	proof, err := network.QUICClientProof(qc, token)
	if err != nil {t.Fatal(err)}
	if err := utils.SendBinaryTransportString(control, proof, utils.SG_Chan); err != nil {t.Fatal(err)}
	if err := control.SetReadDeadline(time.Now().Add(5*time.Second)); err != nil {t.Fatal(err)}
	got, sig, err := utils.ReceiveBinaryTransportString(control)
	want, proofErr := network.QUICServerProof(qc, token)
	if err != nil || proofErr != nil || sig != utils.SG_Chan || got != want {
		t.Fatal("server did not prove its bound token")
	}
	if err := utils.SendBinaryByteWithin(control, utils.SG_QUICServerStreams, 5*time.Second); err != nil {t.Fatal(err)}
	ack,err:=utils.ReceiveBinaryByte(control)
	if err != nil || ack != utils.SG_QUICServerStreams {t.Fatalf("capability acknowledgement: %d %v",ack,err)}
	// Wait for the forwarded listener to bind, but never retry an admitted
	// connection or replay its payload.
	var local net.Conn
	until:=time.Now().Add(3*time.Second)
	for time.Now().Before(until) {
		local,err=net.DialTimeout("tcp",fmt.Sprintf("127.0.0.1:%d",entryPort),100*time.Millisecond)
		if err==nil {break}
		time.Sleep(10*time.Millisecond)
	}
	if err != nil || local == nil {t.Fatal("entry listener failed to bind",err)}
	defer local.Close()
	_ = local.SetDeadline(time.Now().Add(5*time.Second))
	payload := []byte("authenticated-server-stream-echo")
	if _,err:=local.Write(payload);err!=nil {t.Fatal(err)}
	stream,err:=qc.AcceptStream(ctx)
	if err!=nil {t.Fatal(err)}
	data:=network.NewQUICStreamConn(stream,qc)
	defer data.Close()
	_ = data.SetDeadline(time.Now().Add(5*time.Second))
	got,sig,err=utils.ReceiveBinaryTransportString(data)
	if err!=nil || sig!=utils.SG_TCP || got!=want {t.Fatal("server stream proof failed")}
	target,err:=utils.ReceiveBinaryString(data)
	if err!=nil || target!=backend.addr {t.Fatalf("target %q, err %v",target,err)}
	buf:=make([]byte,len(payload))
	if _,err:=io.ReadFull(data,buf);err!=nil || !bytes.Equal(buf,payload) {t.Fatalf("data mismatch: %v",err)}
	if _,err:=data.Write(buf);err!=nil {t.Fatal(err)}
	if _,err:=io.ReadFull(local,buf);err!=nil || !bytes.Equal(buf,payload) {t.Fatalf("echo mismatch: %v",err)}
}

// Legacy raw-token clients are supported only in their old direction. Even
// if one sends the extension byte, it must not receive the new capability.
func TestQUICLegacyCannotNegotiateServerStreams(t *testing.T) {
	backend:=startEchoBackend(t)
	tunnelPort,entryPort:=freePort(t),freePort(t)
	for entryPort==tunnelPort {entryPort=freePort(t)}
	const token="legacy-quic-capability-refused"
	startQUICServer(t,tunnelPort,entryPort,backend.addr,token)
	ctx,cancel:=context.WithTimeout(context.Background(),12*time.Second)
	defer cancel()
	qc,err:=network.QUICDial(ctx,fmt.Sprintf("127.0.0.1:%d",tunnelPort),network.QUICSettings{})
	if err!=nil {t.Fatal(err)}
	defer qc.CloseWithError(0,"")
	st,err:=qc.OpenStreamSync(ctx)
	if err!=nil {t.Fatal(err)}
	control:=network.NewQUICStreamConn(st,qc)
	if err:=utils.SendBinaryTransportString(control,token,utils.SG_Chan);err!=nil {t.Fatal(err)}
	_ = control.SetReadDeadline(time.Now().Add(5*time.Second))
	got,sig,err:=utils.ReceiveBinaryTransportString(control)
	if err!=nil || got!=token || sig!=utils.SG_Chan {t.Fatal("legacy claim did not work")}
	if err:=utils.SendBinaryByteWithin(control,utils.SG_QUICServerStreams,time.Second);err!=nil {t.Fatal(err)}
	var local net.Conn
	until:=time.Now().Add(3*time.Second)
	for time.Now().Before(until) {
		local,err=net.DialTimeout("tcp",fmt.Sprintf("127.0.0.1:%d",entryPort),100*time.Millisecond)
		if err==nil {break}
		time.Sleep(10*time.Millisecond)
	}
	if err!=nil || local==nil {t.Fatal("entry listener failed to bind",err)}
	defer local.Close()
	sig,err=utils.ReceiveBinaryByte(control)
	if err!=nil || sig!=utils.SG_Chan {t.Fatalf("expected legacy stream request; got %d %v",sig,err)}
}
