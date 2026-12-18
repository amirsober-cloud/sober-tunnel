package protocol

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"errors"
	"math/big"
	"net"
	"os"
	"time"
)

// PeerTLS builds role-specific identities once at startup. Both endpoints
// independently reproduce the exact peer certificate from the shared key.
func PeerTLS(server bool) (*tls.Config, error) {
	key, err := hex.DecodeString(os.Getenv("SOBER_TUNNEL_KEY"))
	if err != nil || len(key) != 32 {
		return nil, errors.New("SOBER_TUNNEL_KEY must contain 32 random bytes encoded as 64 hex characters")
	}
	local, remote := "client.prototype.invalid", "server.prototype.invalid"
	if server {
		local, remote = remote, local
	}
	own, err := identity(key, local)
	if err != nil {
		return nil, err
	}
	peer, err := identity(key, remote)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	roots.AddCert(peer.Leaf)
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{own}, SessionTicketsDisabled: true}
	if server {
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
		cfg.ClientCAs = roots
	} else {
		cfg.RootCAs = roots
		cfg.ServerName = remote
	}
	return cfg, nil
}

func identity(key []byte, name string) (tls.Certificate, error) {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("sober-tunnel/prototype/v1/" + name))
	private := ed25519.NewKeyFromSeed(mac.Sum(nil))
	// Fixed fields and deterministic Ed25519 signatures make the end-entity
	// certificate reproducible. It cannot issue certificates for other peers.
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: time.Unix(0, 0).UTC(), NotAfter: time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC),
		KeyUsage: x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, private.Public(), private)
	if err != nil {
		return tls.Certificate{}, err
	}
	leaf, err := x509.ParseCertificate(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: private, Leaf: leaf}, err
}

func Authenticate(raw net.Conn, cfg *tls.Config, server bool) (net.Conn, error) {
	conn := tls.Client(raw, cfg)
	if server {
		conn = tls.Server(raw, cfg)
	}
	if err := raw.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return nil, err
	}
	if err := conn.Handshake(); err != nil {
		return nil, err
	}
	// TLS 1.3 clients can finish before the server checks their certificate.
	var ready [1]byte
	if server {
		if _, err := conn.Write([]byte{1}); err != nil {
			return nil, err
		}
	} else {
		if _, err := conn.Read(ready[:]); err != nil {
			return nil, err
		}
		if ready[0] != 1 {
			return nil, errors.New("invalid peer acknowledgement")
		}
	}
	if err := raw.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	return conn, nil
}
