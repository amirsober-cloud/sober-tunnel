package ingress

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/config"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/mimic"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/securestream"
	"github.com/hashicorp/yamux"
	"golang.org/x/crypto/ssh"
)

func TestProbeThroughSSHRelay(t *testing.T) {
	const token = "relay-test-token"
	exit := relayTestListener(t)
	go func() {
		raw, err := exit.Accept()
		if err != nil {
			return
		}
		defer raw.Close()
		server := &mimic.SSHMimic{Token: token, Filter: securestream.NewReplayFilter(0)}
		secure, _, err := server.Accept(raw)
		if err != nil {
			return
		}
		defer secure.Close()
		sess, err := yamux.Server(secure, hubYamuxConfig())
		if err != nil {
			return
		}
		defer sess.Close()
		_, _ = sess.AcceptStream()
	}()

	relay := startTestSSHRelay(t, exit.Addr().String())
	ep := config.Endpoint{Target: exit.Addr().String(), Mimic: "ssh", SSHRelay: &relay}
	if _, err := ProbeEndpoint(ep, token); err != nil {
		t.Fatalf("probe via authenticated relay: %v", err)
	}

	relay.HostKey = strings.Replace(relay.HostKey, "SHA256:", "SHA256:bad", 1)
	if _, err := ProbeEndpoint(ep, token); err == nil || !strings.Contains(err.Error(), "host key does not match") {
		t.Fatalf("mismatched relay key should be rejected, got %v", err)
	}
}

func relayTestListener(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func startTestSSHRelay(t *testing.T, target string) config.SSHRelay {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	client, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "relay-test")
	if err != nil {
		t.Fatal(err)
	}
	identity := filepath.Join(t.TempDir(), "id")
	if err := os.WriteFile(identity, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatal(err)
	}
	_, serverKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	host, err := ssh.NewSignerFromKey(serverKey)
	if err != nil {
		t.Fatal(err)
	}
	server := &ssh.ServerConfig{PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if meta.User() != "relay" || ssh.FingerprintSHA256(key) != ssh.FingerprintSHA256(client.PublicKey()) {
			return nil, os.ErrPermission
		}
		return nil, nil
	}}
	server.AddHostKey(host)
	listener := relayTestListener(t)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveTestRelay(conn, server, target)
		}
	}()
	return config.SSHRelay{Address: listener.Addr().String(), User: "relay", HostKey: ssh.FingerprintSHA256(host.PublicKey()), IdentityFile: identity}
}

func serveTestRelay(raw net.Conn, server *ssh.ServerConfig, target string) {
	defer raw.Close()
	_, channels, requests, err := ssh.NewServerConn(raw, server)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(requests)
	for request := range channels {
		var address struct {
			Host       string
			Port       uint32
			Origin     string
			OriginPort uint32
		}
		if request.ChannelType() != "direct-tcpip" || ssh.Unmarshal(request.ExtraData(), &address) != nil || net.JoinHostPort(address.Host, strconv.Itoa(int(address.Port))) != target {
			_ = request.Reject(ssh.Prohibited, "target denied")
			continue
		}
		downstream, err := net.Dial("tcp", target)
		if err != nil {
			_ = request.Reject(ssh.ConnectionFailed, "target unavailable")
			continue
		}
		channel, streamRequests, err := request.Accept()
		if err != nil {
			downstream.Close()
			continue
		}
		go ssh.DiscardRequests(streamRequests)
		go func() {
			defer downstream.Close()
			_, _ = io.Copy(downstream, channel)
		}()
		go func() {
			defer channel.Close()
			_, _ = io.Copy(channel, downstream)
		}()
	}
}
