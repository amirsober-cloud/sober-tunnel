package transport

import (
	"crypto/subtle"
	"errors"
	"net"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/utils"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/utils/network"
	"github.com/quic-go/quic-go"
)

// Bound only incomplete announcements, not active user flows. This is
// independent of the existing client-opened idle-stream reservation cap.
const quicPendingServerAnnouncements = 256

func (c *QuicTransport) acceptServerStreams(peer *quic.Conn) {
	ctx := c.state.Ctx()
	want, err := network.QUICServerProof(peer, c.config.Token)
	if err != nil {
		return
	}
	pending := make(chan struct{}, quicPendingServerAnnouncements)
	for ctx.Err() == nil {
		stream, err := peer.AcceptStream(ctx)
		if err != nil {
			return
		}
		data := network.NewQUICStreamConn(stream, peer)
		select {
		case pending <- struct{}{}:
		default:
			_ = data.Close()
			continue
		}
		if !c.state.TryGo(func() {
			defer c.state.Own(data)()
			target, err := readQUICServerTarget(data, want)
			<-pending
			if err != nil || ctx.Err() != nil {
				return
			}
			c.relayStream(data, target, c.backend())
		}) {
			<-pending
			_ = data.Close()
			return
		}
	}
}

// A server-opened stream must prove the same server token bound to the
// connection's TLS session before any backend dial. Do not accept a raw token.
func readQUICServerTarget(data net.Conn, want string) (string, error) {
	if err := data.SetReadDeadline(time.Now().Add(controlAckTimeout)); err != nil {
		return "", err
	}
	proof, signal, err := utils.ReceiveBinaryTransportString(data)
	if err != nil {
		return "", err
	}
	if signal != utils.SG_TCP || want == "" || subtle.ConstantTimeCompare([]byte(proof), []byte(want)) != 1 {
		return "", errors.New("invalid QUIC server stream proof")
	}
	target, err := utils.ReceiveBinaryString(data)
	if err != nil {
		return "", err
	}
	if err := data.SetReadDeadline(time.Time{}); err != nil {
		return "", err
	}
	return target, nil
}
