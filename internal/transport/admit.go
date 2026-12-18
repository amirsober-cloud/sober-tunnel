package transport

import (
	"context"
	"net"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/internal/admission"
)

// AcceptOne reserves capacity before waiting for a QUIC stream or starting
// authentication. The handler releases it as soon as authentication returns.
func AcceptOne(l net.Listener, gate *admission.Gate, handle func(net.Conn, func())) error {
	if q, ok := l.(*quicListener); ok {
		session, err := q.listener.Accept(context.Background())
		if err != nil {
			return err
		}
		release, ok := gate.Enter(session.RemoteAddr())
		if !ok {
			session.CloseWithError(0, "busy")
			return nil
		}
		go func() {
			// Each prototype session owns one stream. Close the underlying
			// connection when the handler returns, including failed auth.
			defer session.CloseWithError(0, "")
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			stream, err := session.AcceptStream(ctx)
			cancel()
			if err != nil {
				release()
				return
			}
			handle(NewQUICConn(stream, session.RemoteAddr()), release)
		}()
		return nil
	}
	conn, err := l.Accept()
	if err != nil {
		return err
	}
	release, ok := gate.Enter(conn.RemoteAddr())
	if !ok {
		conn.Close()
		return nil
	}
	go handle(conn, release)
	return nil
}
