package pool

import (
	"net"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
	"github.com/hashicorp/yamux"
)

func TestTCPConfirmationCapabilityPerSession(t *testing.T) {
	for _, mode := range []string{"supported", "legacy", "malformed", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			a, b := net.Pipe()
			cfg := yamux.DefaultConfig()
			cfg.EnableKeepAlive = false
			server, err := yamux.Server(b, cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer server.Close()
			client, err := yamux.Client(a, cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			stop := make(chan struct{})
			defer close(stop)
			go func() {
				st, e := server.AcceptStream()
				if e != nil {
					return
				}
				defer st.Close()
				kind, e := tunproto.ReadStreamType(st)
				if e != nil || kind != tunproto.StreamTCPConfirmCapability {
					return
				}
				switch mode {
				case "supported":
					_ = tunproto.WriteTCPConfirmationCapability(st)
				case "malformed":
					_, _ = st.Write([]byte{0xff})
				case "timeout":
					<-stop
				}
			}()
			supported, err := probeTCPConfirmation(client, 200*time.Millisecond)
			switch mode {
			case "supported":
				if err != nil || !supported {
					t.Fatalf("supported=%v err=%v", supported, err)
				}
			case "legacy":
				if err != nil || supported || client.IsClosed() {
					t.Fatalf("legacy supported=%v err=%v closed=%v", supported, err, client.IsClosed())
				}
			default:
				if err == nil || supported {
					t.Fatalf("ambiguous result: supported=%v err=%v", supported, err)
				}
			}
		})
	}
}

func TestTCPConfirmationStrictPoolRejectsLegacy(t *testing.T) {
	for _, supports := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "supported"}[supports], func(t *testing.T) {
			p := &NodePool{
				Alias: "test", label: "tcp", confirmTCPConnect: true,
				minConnections: 1, maxConnections: 1, baseLimitMbps: Unlimited,
				shutdown: make(chan struct{}), streamReady: make(chan struct{}),
				lifecycle: NewLifecyclePolicy("test"),
				dialer: func() (*yamux.Session, string, error) {
					a, b := net.Pipe()
					cfg := yamux.DefaultConfig()
					cfg.EnableKeepAlive = false
					server, e := yamux.Server(b, cfg)
					if e != nil {
						return nil, "", e
					}
					client, e := yamux.Client(a, cfg)
					if e != nil {
						server.Close()
						return nil, "", e
					}
					t.Cleanup(func() { client.Close(); server.Close() })
					go func() {
						defer server.Close()
						for {
							stream, e := server.AcceptStream()
							if e != nil {
								return
							}
							go func() {
								defer stream.Close()
								kind, e := tunproto.ReadStreamType(stream)
								if e != nil {
									return
								}
								if kind == tunproto.StreamTCPConfirmCapability && supports {
									_ = tunproto.WriteTCPConfirmationCapability(stream)
								}
							}()
						}
					}()
					return client, "test", nil
				},
			}
			defer p.cleanup()
			if got := p.dialOne(); got != supports {
				t.Fatalf("admission=%v want=%v", got, supports)
			}
			if n := len(p.sessions); n != map[bool]int{false: 0, true: 1}[supports] {
				t.Fatalf("sessions=%d", n)
			}
			if supports {
				stream, e := p.getStreamLeastLoaded()
				if e != nil {
					t.Fatal(e)
				}
				defer stream.Close()
				if !stream.(interface{ TCPConnectConfirmed() bool }).TCPConnectConfirmed() {
					t.Fatal("stream lost physical capability")
				}
			}
		})
	}
}
