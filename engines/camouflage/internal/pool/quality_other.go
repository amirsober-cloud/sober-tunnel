//go:build !linux

package pool

import "net"

func tcpReader(*net.TCPConn) sampleReader { return nil }
