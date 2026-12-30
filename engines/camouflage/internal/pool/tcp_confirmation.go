package pool

import (
	"errors"
	"io"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
	"github.com/hashicorp/yamux"
)

const tcpConfirmationProbeTimeout = 3 * time.Second

// Probe exactly once per opted-in authenticated TCP pipe before admission.
// Only a clean close with no response is the legacy protocol's unknown-stream
// rejection. The caller admits only a positive version match in strict mode. The
// outer timer also bounds OpenStream, which has no context-taking API.
func probeTCPConfirmation(session *yamux.Session, timeout time.Duration) (bool, error) {
	type result struct {
		supported bool
		err       error
	}
	deadline := time.Now().Add(timeout)
	done := make(chan result, 1)
	go func() {
		stream, err := session.OpenStream()
		if err != nil {
			done <- result{err: err}
			return
		}
		defer stream.Close()
		if err = stream.SetDeadline(deadline); err != nil {
			done <- result{err: err}
			return
		}
		n, err := stream.Write([]byte{tunproto.StreamTCPConfirmCapability})
		if err != nil || n != 1 {
			if err == nil {
				err = io.ErrShortWrite
			}
			done <- result{err: err}
			return
		}
		var reply [1]byte
		n, err = io.ReadFull(stream, reply[:])
		if n == 0 && errors.Is(err, io.EOF) && !session.IsClosed() {
			done <- result{}
			return
		}
		if err != nil {
			done <- result{err: err}
			return
		}
		if reply[0] != tunproto.TCPConfirmationVersion {
			done <- result{err: errors.New("unknown TCP confirmation version")}
			return
		}
		done <- result{supported: true}
	}()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case r := <-done:
		return r.supported, r.err
	case <-timer.C:
		session.Close()
		return false, errors.New("TCP confirmation capability timed out")
	}
}
