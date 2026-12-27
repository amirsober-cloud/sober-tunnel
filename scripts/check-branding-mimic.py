#!/usr/bin/env python3
"""Real old/new Camouflage TCP traffic. Run only in an isolated netns."""
import hashlib
import json
import os
import pathlib
import socket
import socketserver
import struct
import subprocess
import sys
import tempfile
import threading
import time

DEST = "198.51.100.10"
TOKEN = "branding-test-only-0123456789abcdef"
PAYLOAD = hashlib.sha256(b"sober-branding").digest() * 1024


class Echo(socketserver.BaseRequestHandler):
    def handle(self):
        while data := self.request.recv(65536):
            self.request.sendall(data)


def recv_exact(sock, size):
    body = bytearray()
    while len(body) < size:
        part = sock.recv(size - len(body))
        if not part:
            raise ConnectionError("unexpected EOF")
        body.extend(part)
    return bytes(body)


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def roundtrip(port, echo_port):
    with socket.create_connection(("127.0.0.1", port), timeout=3) as sock:
        sock.sendall(b"\x05\x01\x00")
        assert recv_exact(sock, 2) == b"\x05\x00"
        sock.sendall(b"\x05\x01\x00\x01" + socket.inet_aton(DEST) + struct.pack(">H", echo_port))
        version, result, _, atyp = recv_exact(sock, 4)
        assert version == 5 and result == 0, (version, result)
        if atyp == 3:
            recv_exact(sock, recv_exact(sock, 1)[0])
        else:
            recv_exact(sock, {1: 4, 4: 16}[atyp])
        recv_exact(sock, 2)
        sock.sendall(PAYLOAD)
        assert recv_exact(sock, len(PAYLOAD)) == PAYLOAD


def run_pair(egress, ingress, echo_port):
    # Both configs remain the same bytes across execution, including the token.
    with tempfile.TemporaryDirectory(prefix="sober-branding-") as work:
        root = pathlib.Path(work)
        listen, socks, decoy = free_port(), free_port(), free_port()
        assert len({listen, socks, decoy}) == 3
        foreign, hub = root / "foreign.json", root / "hub.json"
        foreign.write_text(json.dumps({
            "role": "foreign", "auth_token": TOKEN, "egress_ip_mode": "ipv4",
            "mimics": [{"type": "tls", "port": listen}], "decoy_port": decoy,
            "http_decoy_port": -1
        }))
        hub.write_text(json.dumps({
            "role": "iran", "foreign_nodes": [{
                "alias": "test", "auth_token": TOKEN, "local_socks_port": socks,
                "socks_bind": "127.0.0.1", "min_connections": 1, "max_connections": 2,
                "bandwidth_limit_mbps": 100, "bandwidth_jitter_mbps": 0,
                "endpoints": [{"target": f"127.0.0.1:{listen}", "mimic": "tls"}]
            }]
        }))
        original = {p: p.read_bytes() for p in (foreign, hub)}
        processes = []
        try:
            for binary, cfg in [(egress, foreign), (ingress, hub)]:
                subprocess.run([binary, "--check-config", "--config", str(cfg)], check=True)
                log = root / (cfg.stem + ".log")
                with log.open("wb") as stream:
                    processes.append(subprocess.Popen(
                        [binary, "--foreground", "--config", str(cfg)], cwd=work,
                        stdout=stream, stderr=subprocess.STDOUT))
            deadline = time.monotonic() + 30
            while True:
                assert all(p.poll() is None for p in processes), "daemon exited"
                try:
                    roundtrip(socks, echo_port)
                    break
                except (OSError, AssertionError, KeyError) as error:
                    if time.monotonic() > deadline:
                        raise AssertionError("old/new SOCKS traffic did not recover") from error
                    time.sleep(.2)
            for p, expected in original.items():
                assert p.read_bytes() == expected, f"configuration rewritten: {p.name}"
        except Exception:
            for log in root.glob("*.log"):
                print(log.name, log.read_text(errors="replace")[-4000:], file=sys.stderr)
            raise
        finally:
            for p in processes:
                p.terminate()
            for p in processes:
                try:
                    p.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    p.kill()
                    p.wait()


if __name__ == "__main__":
    if len(sys.argv) != 4 or sys.argv[3] != "--isolated-netns":
        raise SystemExit("usage: check-branding-mimic.py OLD_BINARY NEW_BINARY --isolated-netns")
    # Refuse to start a public listener on an ordinary host.
    links = subprocess.check_output(["ip", "-j", "link", "show"])
    if [x["ifname"] for x in json.loads(links)] != ["lo"]:
        raise SystemExit("expected an isolated network namespace containing only lo")
    old, new = (str(pathlib.Path(x).resolve(strict=True)) for x in sys.argv[1:3])
    with socketserver.ThreadingTCPServer((DEST, 0), Echo) as echo:
        threading.Thread(target=echo.serve_forever, daemon=True).start()
        for egress, ingress in [(old, new), (new, old)]:
            run_pair(egress, ingress, echo.server_address[1])
            print(f"PASS {pathlib.Path(egress).name} egress + {pathlib.Path(ingress).name} ingress: {len(PAYLOAD)} bytes; configs unchanged")
        echo.shutdown()
