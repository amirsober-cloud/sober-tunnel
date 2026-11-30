//go:build linux

package network

import (
	"errors"
	"os"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func TestDirectXdiSocketEnablesPathMTUProbing(t *testing.T) {
	for _, direct := range []bool{false, true} {
		pc, err := listenICMP(0, direct)
		if errors.Is(err, os.ErrPermission) {
			t.Skip("raw ICMP requires CAP_NET_RAW")
		}
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pc.Close() })
		raw, err := pc.IPv4PacketConn().PacketConn.(syscall.Conn).SyscallConn()
		if err != nil {
			t.Fatal(err)
		}
		var mode int
		var optionErr error
		if err := raw.Control(func(fd uintptr) {
			mode, optionErr = unix.GetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_MTU_DISCOVER)
		}); err != nil {
			t.Fatal(err)
		}
		if optionErr != nil {
			t.Fatal(optionErr)
		}
		if probing := mode == unix.IP_PMTUDISC_PROBE; probing != direct {
			t.Fatalf("direct=%v: unexpected IP_MTU_DISCOVER mode %d", direct, mode)
		}
	}
}
