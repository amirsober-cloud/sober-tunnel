package ingress

import (
	"net"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/resumestream"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
)

// A TCP dial may take up to ten seconds on the egress, plus transport latency.
// Applies only before the destination is confirmed, not to established data.
const confirmedConnectTimeout = 15 * time.Second

func handleConfirmedTCPConnect(localConn, stream net.Conn, target string, timeout time.Duration) {
	err := stream.SetDeadline(time.Now().Add(timeout))
	if err == nil {
		err = tunproto.WriteConfirmedTCPHeader(stream, target)
	}
	if err == nil {
		err = tunproto.ReadTCPConfirmation(stream)
	}
	if err == nil {
		err = stream.SetDeadline(time.Time{})
	}
	if setErr := localConn.SetWriteDeadline(time.Now().Add(handshakeTimeout)); setErr != nil {
		return
	}
	if err != nil {
		_ = sendSocksReply(localConn, repGeneralFailure, net.IPv4zero, 0)
		return
	}
	if err := sendSocksReply(localConn, repSuccess, net.IPv4zero, 0); err != nil {
		return
	}
	if err := localConn.SetWriteDeadline(time.Time{}); err != nil {
		return
	}
	resumestream.Relay(localConn, stream)
}
