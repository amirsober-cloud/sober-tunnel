package pool

import (
	"net"

	"golang.org/x/sys/unix"
)

func tcpReader(conn *net.TCPConn) sampleReader {
	raw, err := conn.SyscallConn()
	if err != nil {
		return nil
	}
	return func() (tcpSample, bool) {
		var info *unix.TCPInfo
		var sockErr error
		err := raw.Control(func(fd uintptr) {
			info, sockErr = unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO)
		})
		const tcpEstablished = 1
		if err != nil || sockErr != nil || info == nil || info.State != tcpEstablished {
			return tcpSample{}, false
		}
		return tcpSample{sent: info.Data_segs_out, retrans: info.Total_retrans, rttUS: info.Rtt, variationUS: info.Rttvar}, true
	}
}
