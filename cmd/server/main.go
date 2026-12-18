package main

import (
	"flag"
	"fmt"
	"log"
	"net"

	"github.com/amirsober-cloud/sober-tunnel/internal/admission"
	"github.com/amirsober-cloud/sober-tunnel/internal/config"
	"github.com/amirsober-cloud/sober-tunnel/internal/connection"
	"github.com/amirsober-cloud/sober-tunnel/internal/logger"
	"github.com/amirsober-cloud/sober-tunnel/internal/mux"
	"github.com/amirsober-cloud/sober-tunnel/internal/protocol"
	"github.com/amirsober-cloud/sober-tunnel/internal/transport"
)

func main() {

	logger.Init()

	configPath := flag.String(
		"config",
		"configs/server.json",
		"config file",
	)

	flag.Parse()

	cfg, err := config.Load(*configPath)

	if err != nil {
		log.Fatal(err)
	}

	if err := cfg.Validate(); err != nil {
		log.Fatal(err)
	}

	t, err := transport.NewTransport(
		cfg.Transport,
		cfg.KCP,
		cfg.QUIC,
	)

	if err != nil {
		log.Fatal(err)
	}

	addr := fmt.Sprintf(
		"%s:%d",
		cfg.ListenAddr,
		cfg.ListenPort,
	)

	auth, err := protocol.PeerTLS(true)
	if err != nil {
		log.Fatal(err)
	}
	listener, err := t.Listen(addr)

	if err != nil {
		log.Fatal(err)
	}

	defer listener.Close()

	logger.Info.Printf(
		"Server listening on %s via %s",
		addr,
		t.Name(),
	)

	go func() {

		connection.WaitForShutdown()

		logger.Info.Println(
			"Stopping server...",
		)

		listener.Close()

	}()

	var pending admission.Gate
	handle := func(raw net.Conn, release func()) {
		secure, err := protocol.Authenticate(raw, auth, true)
		release()
		if err != nil {
			raw.Close()
			return
		}
		logger.Info.Printf("Authenticated client connected: %s", raw.RemoteAddr())
		mux.NewHandler(mux.NewManager()).Handle(secure)
	}
	for {
		if err := transport.AcceptOne(listener, &pending, handle); err != nil {
			logger.Info.Println("Server stopped")
			return
		}
	}
}
