#!/usr/bin/env python3
"""Real old/new Camouflage TCP traffic. Run only in an isolated netns."""
import argparse
import concurrent.futures
import hashlib
import json
import os
import pathlib
import socket
import socketserver
import struct
import statistics
import subprocess
import sys
import tempfile
import threading
import time

DEST = "198.51.100.10"
TOKEN = "branding-test-only-0123456789abcdef"
PAYLOAD = hashlib.sha256(b"sober-branding").digest() * 1024


class EchoServer(socketserver.ThreadingTCPServer):
    daemon_threads = True
    request_queue_size = 128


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


def roundtrip(port, echo_port, payload=PAYLOAD, timeout=3, on_connect_request=None):
    with socket.create_connection(("127.0.0.1", port), timeout=timeout) as sock:
        sock.sendall(b"\x05\x01\x00")
        assert recv_exact(sock, 2) == b"\x05\x00"
        sock.sendall(b"\x05\x01\x00\x01" + socket.inet_aton(DEST) + struct.pack(">H", echo_port))
        if on_connect_request is not None:
            on_connect_request()
        version, result, _, atyp = recv_exact(sock, 4)
        assert version == 5 and result == 0, (version, result)
        if atyp == 3:
            recv_exact(sock, recv_exact(sock, 1)[0])
        else:
            recv_exact(sock, {1: 4, 4: 16}[atyp])
        recv_exact(sock, 2)
        sock.sendall(payload)
        assert recv_exact(sock, len(payload)) == payload


def run_pair(egress, ingress, echo_port, after_ready=None, relay=None, confirm_tcp=False, before_start=None, expect_ready=True):
    # Both configs remain the same bytes across execution, including the token.
    with tempfile.TemporaryDirectory(prefix="sober-branding-") as work:
        root = pathlib.Path(work)
        listen, socks, decoy = free_port(), free_port(), free_port()
        assert len({listen, socks, decoy}) == 3
        endpoint = relay.start(listen, {listen, socks, decoy}) if relay else listen
        foreign, hub = root / "foreign.json", root / "hub.json"
        foreign.write_text(json.dumps({
            "role": "foreign", "auth_token": TOKEN, "egress_ip_mode": "ipv4",
            "mimics": [{"type": "tls", "port": listen}], "decoy_port": decoy,
            "http_decoy_port": -1
        }))
        hub.write_text(json.dumps({
            "role": "iran", "foreign_nodes": [{
                "alias": "test", "auth_token": TOKEN, "local_socks_port": socks,
                "socks_bind": "127.0.0.1", "min_connections": 1, "max_connections": 1 if relay else 2,
                "bandwidth_limit_mbps": 100, "bandwidth_jitter_mbps": 0,
                "endpoints": [{"target": f"127.0.0.1:{endpoint}", "mimic": "tls"}]
            }]
        }))
        if confirm_tcp:
            cfg = json.loads(hub.read_text())
            cfg["foreign_nodes"][0]["confirm_tcp_connect"] = True
            hub.write_text(json.dumps(cfg))
        original = {p: p.read_bytes() for p in (foreign, hub)}
        processes = []
        try:
            if before_start is not None:
                before_start(listen)
            for binary, cfg in [(egress, foreign), (ingress, hub)]:
                subprocess.run([binary, "--check-config", "--config", str(cfg)], check=True)
                log = root / (cfg.stem + ".log")
                with log.open("wb") as stream:
                    processes.append(subprocess.Popen(
                        [binary, "--foreground", "--config", str(cfg)], cwd=work,
                        stdout=stream, stderr=subprocess.STDOUT,
                        env={**os.environ, "GOMAXPROCS": "2"} if after_ready else None))
            if expect_ready:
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
            if after_ready is not None:
                after_ready(socks, echo_port, processes)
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


def process_sample(processes):
    rss, fds, cpu = 0, 0, 0.0
    for p in processes:
        if p.poll() is not None:
            raise RuntimeError(f"daemon exited with code {p.returncode}")
        root = pathlib.Path(f"/proc/{p.pid}")
        status = dict(line.split(":", 1) for line in (root / "status").read_text().splitlines())
        stat = (root / "stat").read_text().rsplit(")", 1)[1].split()
        rss += int(status["VmRSS"].split()[0]) / 1024
        fds += len(list((root / "fd").iterdir()))
        cpu += (int(stat[11]) + int(stat[12])) / os.sysconf("SC_CLK_TCK")
    return time.monotonic(), rss, fds, cpu


def measure_load(label, seconds, port, echo_port, processes):
    # Sequential levels, identical offered load on both builds, no pressure on
    # external hosts. Fresh SOCKS connections exercise allocation and cleanup.
    for workers in (4, 16, 32):
        samples = []
        warm = time.monotonic() + 10
        end = warm + seconds

        def load(i):
            latencies, errors = [], []
            sequence = 0
            while time.monotonic() < end:
                tick = time.monotonic()
                payload = hashlib.sha256(f"{i}:{sequence}".encode()).digest() * 1024
                sequence += 1
                try:
                    roundtrip(port, echo_port, payload)
                    if tick >= warm:
                        latencies.append((time.monotonic() - tick) * 1000)
                except (OSError, AssertionError, KeyError) as error:
                    errors.append(repr(error))
                time.sleep(max(0, .2 - (time.monotonic() - tick)))
            return latencies, errors

        with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as executor:
            jobs = [executor.submit(load, i) for i in range(workers)]
            while time.monotonic() < end:
                if time.monotonic() >= warm:
                    samples.append(process_sample(processes))
                time.sleep(1)
            results = [f.result() for f in jobs]
        latencies = sorted(x for values, _ in results for x in values)
        errors = [x for _, values in results for x in values]
        if not latencies or len(samples) < 10:
            raise RuntimeError("insufficient load samples")
        third = len(samples) // 3
        rss = [x[1] for x in samples]
        fd = [x[2] for x in samples]
        total_cpu = samples[-1][3] - samples[0][3]
        print(json.dumps({
            "build": label, "workers": workers, "seconds": seconds,
            "successful_round_trips": len(latencies), "errors": len(errors),
            "p95_ms": round(latencies[int(.95 * (len(latencies) - 1))], 2),
            "p99_ms": round(latencies[int(.99 * (len(latencies) - 1))], 2),
            "rss_median_mib": round(statistics.median(rss), 2),
            "rss_peak_mib": round(max(rss), 2),
            "rss_early_late_mib": [round(statistics.mean(rss[:third]), 2), round(statistics.mean(rss[-third:]), 2)],
            "fd_early_late": [round(statistics.mean(fd[:third]), 2), round(statistics.mean(fd[-third:]), 2)],
            "cpu_pct_one_core": round(100 * total_cpu / (samples[-1][0] - samples[0][0]), 2),
            "echo_mbps": round(len(latencies) * len(PAYLOAD) * 16 / seconds / 1e6, 2),
        }), flush=True)
        if errors:
            raise RuntimeError(f"{label}/{workers} had {len(errors)} errors: {errors[:5]}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("old")
    parser.add_argument("new")
    parser.add_argument("--isolated-netns", required=True, action="store_true")
    parser.add_argument("--soak-seconds", type=int, default=0)
    args = parser.parse_args()
    if args.soak_seconds and not 30 <= args.soak_seconds <= 600:
        parser.error("--soak-seconds must be 30–600")
    # Refuse to start a public listener on an ordinary host.
    links = subprocess.check_output(["ip", "-j", "link", "show"])
    if [x["ifname"] for x in json.loads(links)] != ["lo"]:
        raise SystemExit("expected an isolated network namespace containing only lo")
    old, new = (str(pathlib.Path(x).resolve(strict=True)) for x in (args.old, args.new))
    with EchoServer((DEST, 0), Echo) as echo:
        threading.Thread(target=echo.serve_forever, daemon=True).start()
        if args.soak_seconds:
            for label, egress, ingress in [("baseline", old, old), ("candidate", new, new)]:
                run_pair(egress, ingress, echo.server_address[1],
                         lambda port, target, processes: measure_load(label, args.soak_seconds, port, target, processes))
        else:
            for egress, ingress in [(old, new), (new, old)]:
                run_pair(egress, ingress, echo.server_address[1])
                print(f"PASS {pathlib.Path(egress).name} egress + {pathlib.Path(ingress).name} ingress: {len(PAYLOAD)} bytes; configs unchanged")
        echo.shutdown()
