#!/usr/bin/env python3
"""Inject temporary phase timestamps into pinned lab builds, never release builds."""
import os
import pathlib
import sys

if os.environ.get("GITHUB_ACTIONS") != "true" or os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted":
    sys.exit("disposable GitHub-hosted CI only")

root = pathlib.Path("engines/soberlinkpack/internal")
def patch(name, edits):
    p = root / name
    s = p.read_text()
    for before, after in edits:
        if s.count(before) != 1:
            raise SystemExit(f"{name}: expected exactly one matching instrumentation site")
        s = s.replace(before, after, 1)
    p.write_text(s)
    print(f"lab instrumentation: {name}")

patch("utils/network/ws_dialer.go", [
    ('\t"net/http"\n', '\t"net/http"\n\t"os"\n'),
    ('\t// Socket setup, both possible TLS handshakes and HTTP Upgrade share one\n',
     '''\tlabTrace := mode == config.WSS && path == "/tunnel"
    labStart := time.Now()
    var labTCP, labTLS, labUpgrade time.Duration
    labLane := "-"
    defer func() {
        if labTrace {
            fmt.Fprintf(os.Stderr, "LAB_WSS_DIAL lane=%s start_ns=%d done_ns=%d tcp_ns=%d tls_ns=%d upgrade_ns=%d total_ns=%d ok=%t\\n", labLane, labStart.UnixNano(), time.Now().UnixNano(), labTCP.Nanoseconds(), labTLS.Nanoseconds(), labUpgrade.Nanoseconds(), time.Since(labStart).Nanoseconds(), resultErr == nil && result != nil)
        }
    }()
    // Socket setup, both possible TLS handshakes and HTTP Upgrade share one
'''),
    ('\t\t\trawConn, err := TcpDialerVia(ctx, out, edgeIP, timeout, keepalive, nodelay, 1, SO_RCVBUF, SO_SNDBUF, mss)\n',
     '''\t\t\tlabTCPStart := time.Now()
            rawConn, err := TcpDialerVia(ctx, out, edgeIP, timeout, keepalive, nodelay, 1, SO_RCVBUF, SO_SNDBUF, mss)
            labTCP += time.Since(labTCPStart)
'''),
    ('\t\t\treturn uTLSClientConn(ctx, rawConn, sni, timeout, http11Only)\n',
     '''\t\t\tlabLane = rawConn.LocalAddr().String()
            labTLSStart := time.Now()
            conn, err := uTLSClientConn(ctx, rawConn, sni, timeout, http11Only)
            labTLS += time.Since(labTLSStart)
            return conn, err
'''),
    ('\ttunnelWSConn, resp, err := dialer.DialContext(ctx, wsURL, headers)\n',
     '''\tlabUpgradeStart := time.Now()
    tunnelWSConn, resp, err := dialer.DialContext(ctx, wsURL, headers)
    labUpgrade = time.Since(labUpgradeStart)
'''),
])

patch("server/transport/ws.go", [
    ('\t"net/http"\n', '\t"net/http"\n\t"os"\n'),
    ('\t\t\t\tselect {\n\t\t\t\tcase g.tunnelChannel <- wsConn:\n',
     '''\t\t\t\tlabPoolReady := time.Now()
                select {
                case g.tunnelChannel <- wsConn:
                    fmt.Fprintf(os.Stderr, "LAB_WSS_POOL lane=%s ready_ns=%d\\n",conn.RemoteAddr(),labPoolReady.UnixNano())
'''),
    ('\t\tcase localConn := <-g.localChannel:\n',
     '''\t\tcase localConn := <-g.localChannel:
            labDequeued := time.Now()
            var labSelected time.Time
'''),
    ('\t\t\t\tannounce: func(c TunnelChannel, addr string) error {\n',
     '''\t\t\t\tannounce: func(c TunnelChannel, addr string) error {
                    labSelected = time.Now()
'''),
    ('\t\t\t\trelay: func(c TunnelChannel, local LocalTCPConn) {\n',
     '''\t\t\t\trelay: func(c TunnelChannel, local LocalTCPConn) {
                    if local.conn != nil {
                        now := time.Now()
                        fmt.Fprintf(os.Stderr, "LAB_WSS_PAIR entry=%s lane=%s created_ms=%d dequeued_ns=%d selected_ns=%d relayed_ns=%d entry_queue_ns=%d lane_wait_ns=%d announce_ns=%d\\n",local.conn.RemoteAddr(),c.conn.RemoteAddr(),local.timeCreated,labDequeued.UnixNano(),labSelected.UnixNano(),now.UnixNano(),labDequeued.Sub(time.UnixMilli(local.timeCreated)).Nanoseconds(),labSelected.Sub(labDequeued).Nanoseconds(),now.Sub(labSelected).Nanoseconds())
                    }
'''),
])

patch("client/transport/ws.go", [
    ('\t"fmt"\n', '\t"fmt"\n\t"os"\n'),
    ('\tbackend := c.dialBackend(remoteAddr, backendOpts{dialTimeout: c.config.DialTimeOut, keepAlive: c.config.KeepAlive})\n',
     '''\tlabBackendStart := time.Now()
    backend := c.dialBackend(remoteAddr, backendOpts{dialTimeout: c.config.DialTimeOut, keepAlive: c.config.KeepAlive})
    fmt.Fprintf(os.Stderr,"LAB_WSS_BACKEND lane=%s start_ns=%d done_ns=%d backend_ns=%d ok=%t\\n",tunnelCon.LocalAddr(),labBackendStart.UnixNano(),time.Now().UnixNano(),time.Since(labBackendStart).Nanoseconds(),backend != nil)
'''),
])

patch("client/transport/ws_demand.go", [
    ('\t"context"\n', '\t"context"\n\t"fmt"\n\t"os"\n'),
    ('\t\t\t\tif ok {\n', '''\t\t\t\tif ok {
                    fmt.Fprintf(os.Stderr,"LAB_WSS_DEMAND reserved_ns=%d wait_ns=%d\\n",time.Now().UnixNano(),time.Since(deadline.Add(-wsDemandAge)).Nanoseconds())
'''),
])
