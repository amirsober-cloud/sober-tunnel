package ingress

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/config"
	"golang.org/x/crypto/ssh"
)

func dialSSHRelay(ctx context.Context, dialer net.Dialer, relay config.SSHRelay, target string) (net.Conn, error) {
	info, err := os.Stat(relay.IdentityFile)
	if err != nil {
		return nil, fmt.Errorf("stat SSH relay identity: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return nil, fmt.Errorf("SSH relay identity must be a regular private key file of at most 64 KiB")
	}
	key, err := os.Open(relay.IdentityFile)
	if err != nil {
		return nil, fmt.Errorf("open SSH relay identity: %w", err)
	}
	defer key.Close()
	data, err := io.ReadAll(io.LimitReader(key, 64<<10))
	if err != nil {
		return nil, fmt.Errorf("read SSH relay identity: %w", err)
	}
	signer, err := ssh.ParsePrivateKey(data)
	clear(data)
	if err != nil {
		return nil, fmt.Errorf("parse SSH relay identity: %w", err)
	}
	raw, err := dialer.DialContext(ctx, "tcp", relay.Address)
	if err != nil {
		return nil, fmt.Errorf("dial SSH relay: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	conn, channels, requests, err := ssh.NewClientConn(raw, relay.Address, &ssh.ClientConfig{
		User: relay.User,
		Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if ssh.FingerprintSHA256(key) != relay.HostKey {
				return fmt.Errorf("SSH relay host key does not match the configured fingerprint")
			}
			return nil
		},
	})
	if err != nil {
		raw.Close()
		return nil, fmt.Errorf("authenticate SSH relay: %w", err)
	}
	client := ssh.NewClient(conn, channels, requests)
	channel, err := client.DialContext(ctx, "tcp", target)
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("open SSH relay channel to %s: %w", target, err)
	}
	return &sshRelayConn{Conn: channel, raw: raw}, nil
}

// One SSH connection is owned by each Camouflage lane. Applying deadlines to
// its TCP socket gives the lane real deadlines even though SSH channels lack them.
type sshRelayConn struct {
	net.Conn
	raw net.Conn
}

func (c *sshRelayConn) Close() error                       { return c.raw.Close() }
func (c *sshRelayConn) SetDeadline(t time.Time) error      { return c.raw.SetDeadline(t) }
func (c *sshRelayConn) SetReadDeadline(t time.Time) error  { return c.raw.SetReadDeadline(t) }
func (c *sshRelayConn) SetWriteDeadline(t time.Time) error { return c.raw.SetWriteDeadline(t) }
