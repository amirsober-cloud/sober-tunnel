//go:build manualvalidation

package pool

import (
	"bytes"
	"io"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestNetemRetransmission(t *testing.T) {
	if os.Getenv("SOBER_NETEM") != "isolated" {
		t.Skip("requires a disposable network namespace")
	}
	interfaces, err := net.Interfaces()
	if err != nil || len(interfaces) != 1 || interfaces[0].Name != "lo" {
		t.Fatalf("expected isolated loopback: %v %v", interfaces, err)
	}
	tc := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("tc", args...).CombinedOutput(); err != nil {
			t.Fatalf("tc %v: %s %v", args, out, err)
		}
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	sender, err := net.DialTimeout("tcp4", listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()
	receiver, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.Close()
	read := tcpReader(sender.(*net.TCPConn))
	if read == nil {
		t.Fatal("missing TCP_INFO reader")
	}
	before, ok := read()
	if !ok {
		t.Fatal("TCP_INFO unavailable")
	}
	tc("qdisc", "add", "dev", "lo", "root", "netem", "loss", "100%")
	dropping := true
	defer func() {
		if dropping {
			tc("qdisc", "del", "dev", "lo", "root")
		}
	}()
	data := bytes.Repeat([]byte("netem"), 512)
	if n, err := sender.Write(data); err != nil || n != len(data) {
		t.Fatal(n, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		current, ok := read()
		if !ok {
			t.Fatal("lost TCP_INFO")
		}
		if current.retrans > before.retrans {
			t.Logf("kernel retransmissions: %d", current.retrans-before.retrans)
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no retransmissions under loss")
		}
		time.Sleep(25 * time.Millisecond)
	}
	tc("-s", "qdisc", "show", "dev", "lo")
	tc("qdisc", "del", "dev", "lo", "root")
	dropping = false
	receiver.SetReadDeadline(time.Now().Add(10 * time.Second))
	got := make([]byte, len(data))
	if _, err := io.ReadFull(receiver, got); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("TCP recovery: %v", err)
	}
}
