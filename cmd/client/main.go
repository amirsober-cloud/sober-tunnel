package main

import (
	"flag"
	"log"
	"net"
	"strconv"

	"github.com/amirsober-cloud/sober-tunnel/internal/config"
	"github.com/amirsober-cloud/sober-tunnel/internal/connection"
	"github.com/amirsober-cloud/sober-tunnel/internal/logger"
	"github.com/amirsober-cloud/sober-tunnel/internal/protocol"
	"github.com/amirsober-cloud/sober-tunnel/internal/transport"
)

func main() {

	logger.Init()

	configPath := flag.String(
		"config",
		"configs/client.json",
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

	logger.Info.Printf(
		"Role: %s",
		cfg.Role,
	)

	logger.Info.Printf(
		"Remote: %s:%d",
		cfg.RemoteHost,
		cfg.RemotePort,
	)

	logger.Info.Printf(
		"Transport: %s",
		cfg.Transport,
	)

	t, err := transport.NewTransport(
		cfg.Transport,
		cfg.KCP,
		cfg.QUIC,
	)

	if err != nil {
		log.Fatal(err)
	}

	auth, err := protocol.PeerTLS(false)
	if err != nil {
		log.Fatal(err)
	}
	manager := connection.New(t, auth)

	manager.Start(cfg)

	address := net.JoinHostPort(
		cfg.LocalAddr,
		strconv.Itoa(cfg.LocalPort),
	)

	listener, err := net.Listen(
		"tcp",
		address,
	)

	if err != nil {
		log.Fatal(err)
	}

	defer listener.Close()

	logger.Info.Printf(
		"Local listener started on %s",
		address,
	)

	go func() {

		for {

			conn, err := listener.Accept()

			if err != nil {
				return
			}

			session := manager.FreeSession()

			if session == nil {

				logger.Error.Println(
					"No available session",
				)

				conn.Close()
				continue
			}

			if !session.AcquireStream() {

				conn.Close()
				continue
			}

			target := net.JoinHostPort(
				cfg.TargetHost,
				strconv.Itoa(cfg.TargetPort),
			)

			go func() {

				defer session.ReleaseStream()

				session.Forwarder.HandleLocal(
					conn,
					target,
				)

			}()

		}

	}()

	connection.WaitForShutdown()

	manager.Stop()

}
