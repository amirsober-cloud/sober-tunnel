package tunproto

import (
	"errors"
	"io"
	"net"
	"time"
)

const (
	TCPConfirmationVersion   byte = 1
	TCPConfirmationOK        byte = 0
	TCPConfirmationFailed    byte = 1
	confirmationWriteTimeout      = 3 * time.Second
)

// ReadTCPConfirmation distinguishes definitive target success from failure,
// malformed status, or a disconnected stream. Never try a legacy header
// after sending a confirmed header: the egress may already have dialed.
func ReadTCPConfirmation(r io.Reader) error {
	var status [1]byte
	if _, err := io.ReadFull(r, status[:]); err != nil {
		return err
	}
	if status[0] != TCPConfirmationOK {
		return errors.New("target connection not confirmed")
	}
	return nil
}

func WriteTCPConfirmationCapability(c net.Conn) error {
	return writeConfirmationByte(c, TCPConfirmationVersion)
}

func WriteTCPConfirmation(c net.Conn, success bool) error {
	status := TCPConfirmationFailed
	if success {
		status = TCPConfirmationOK
	}
	return writeConfirmationByte(c, status)
}

func writeConfirmationByte(c net.Conn, value byte) error {
	if err := c.SetWriteDeadline(time.Now().Add(confirmationWriteTimeout)); err != nil {
		return err
	}
	n, err := c.Write([]byte{value})
	if err == nil && n != 1 {
		err = io.ErrShortWrite
	}
	if err != nil {
		return err
	}
	// Established data must not inherit the handshake deadline.
	return c.SetWriteDeadline(time.Time{})
}
