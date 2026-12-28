#!/usr/bin/env python3
"""Compare v1.0.0 and candidate after every physical pipe closes, locally only."""
import argparse
import concurrent.futures
import json
import importlib.util
import pathlib
import select
import socket
import socketserver
import subprocess
import threading
import time

helper_spec = importlib.util.spec_from_file_location("branding_helper", pathlib.Path(__file__).with_name("check-branding-mimic.py"))
helper = importlib.util.module_from_spec(helper_spec)
helper_spec.loader.exec_module(helper)
DEST, EchoServer, Echo, roundtrip, run_pair = (
    helper.DEST, helper.EchoServer, helper.Echo, helper.roundtrip, helper.run_pair
)

WORKERS = 8
ROUNDS = 3


class DropProxy:
    """A transparent TCP test relay; pause admissions and close both ends of all old pipes."""
    def __init__(self):
        self.lock = threading.Lock()
        self.gate = threading.Event()
        self.gate.set()
        self.sockets = set()
        self.generation = 0

    def start(self, target, reserved):
        proxy = self

        class Handler(socketserver.BaseRequestHandler):
            def handle(self):
                client = self.request
                remote = None
                with proxy.lock:
                    generation = proxy.generation
                    proxy.sockets.add(client)
                try:
                    if not proxy.gate.wait(10):
                        return
                    remote = socket.create_connection(("127.0.0.1", target), timeout=5)
                    remote.settimeout(None)
                    with proxy.lock:
                        if generation != proxy.generation:
                            return
                        proxy.sockets.add(remote)
                    while True:
                        readable, _, _ = select.select([client, remote], [], [], 5)
                        for src in readable:
                            data = src.recv(65536)
                            if not data:
                                return
                            (remote if src is client else client).sendall(data)
                except OSError:
                    pass
                finally:
                    with proxy.lock:
                        proxy.sockets.discard(client)
                        proxy.sockets.discard(remote)
                    if remote is not None:
                        remote.close()

        while True:
            self.server = socketserver.ThreadingTCPServer(("127.0.0.1", 0), Handler)
            if self.server.server_address[1] not in reserved:
                break
            self.server.server_close()
        self.server.daemon_threads = True
        self.server.request_queue_size = 128
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()
        return self.server.server_address[1]

    def drop_all(self):
        with self.lock:
            self.gate.clear()
            self.generation += 1
            old = list(self.sockets)
        for sock in old:
            try:
                sock.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass
        return len(old)

    def close(self):
        self.drop_all()
        self.gate.set()
        self.server.shutdown()
        self.server.server_close()
        self.thread.join(timeout=5)


def wait_healthy(port, target):
    deadline = time.monotonic() + 15
    while True:
        try:
            roundtrip(port, target)
            return
        except (OSError, AssertionError, KeyError):
            if time.monotonic() >= deadline:
                raise
            time.sleep(.2)


def compare_rounds(label, proxy, port, target, processes):
    failures = 0
    for n in range(ROUNDS):
        assert all(p.poll() is None for p in processes)
        wait_healthy(port, target)
        closed = proxy.drop_all()
        assert closed >= 2, "no established outer socket pair was dropped"
        time.sleep(.15)
        started = threading.Barrier(WORKERS + 1, timeout=5)
        sent = threading.Barrier(WORKERS + 1, timeout=5)

        def one(i):
            started.wait()
            began = time.monotonic()
            try:
                payload = bytes([i + 1]) * 32768
                roundtrip(port, target, payload, timeout=7, on_connect_request=sent.wait)
                return {"ok": True, "ms": round((time.monotonic() - began) * 1000, 1)}
            except (OSError, AssertionError, KeyError) as error:
                return {"ok": False, "error": repr(error)}

        with concurrent.futures.ThreadPoolExecutor(max_workers=WORKERS) as executor:
            jobs = [executor.submit(one, i) for i in range(WORKERS)]
            try:
                started.wait()
                sent.wait()
                # New connections cannot reach the real egress during the burst.
                time.sleep(.2)
            finally:
                proxy.gate.set()
            result = [job.result(timeout=10) for job in jobs]
        errors = sum(not r["ok"] for r in result)
        failures += errors
        print(json.dumps({"build": label, "round": n + 1, "closed_sockets": closed,
                          "success": WORKERS - errors, "errors": errors,
                          "results": result}), flush=True)
        # Separate from the measured burst: ordinary watchdog must restore traffic.
        wait_healthy(port, target)
    return failures


def verify_quality_snapshot(processes):
    """After the measured burst, wait for the existing periodic local snapshot."""
    path = pathlib.Path(f"/proc/{processes[1].pid}/cwd/hub.json.traffic.json")
    deadline = time.monotonic() + 15
    while time.monotonic() < deadline:
        try:
            snapshot = json.loads(path.read_text())
            q = snapshot["hub"]["quality"]
            node, = q["nodes"]
            tcp, udp = node["tcp"], node["udp"]
            assert tcp["active"] >= 1 and udp["active"] >= 1
            assert tcp["admission_ok"] >= WORKERS * ROUNDS
            assert tcp["empty_episodes"] >= ROUNDS
            assert tcp["recoveries"] >= ROUNDS
            assert tcp["last_recovery_ms"] >= 0
            assert q["tcp_unavailable"] == q["udp_unavailable"] == 0
            assert 0 <= snapshot["timestamp"] - q["taken"] <= 20000
            print(json.dumps({"quality_snapshot_ok": True, "tcp": tcp, "udp": udp}), flush=True)
            return
        except (OSError, KeyError, ValueError, AssertionError, TypeError):
            time.sleep(.2)
    raise AssertionError("fresh separate TCP/UDP quality and recovery counters not published")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("baseline")
    parser.add_argument("candidate")
    parser.add_argument("--isolated-netns", action="store_true", required=True)
    parser.add_argument("--verify-telemetry", action="store_true")
    args = parser.parse_args()
    links = json.loads(subprocess.check_output(["ip", "-j", "link", "show"]))
    if [x["ifname"] for x in links] != ["lo"]:
        raise SystemExit("test requires isolated network namespace containing only lo")
    old, new = (str(pathlib.Path(p).resolve(strict=True)) for p in (args.baseline, args.candidate))
    results = {}
    with EchoServer((DEST, 0), Echo) as echo:
        threading.Thread(target=echo.serve_forever, daemon=True).start()
        for label, binary in (("baseline", old), ("candidate", new)):
            proxy = DropProxy()
            try:
                def after_ready(port, target, processes):
                    results[label] = compare_rounds(label, proxy, port, target, processes)
                    # Only new telemetry builds support this optional assertion.
                    if label == "candidate" and args.verify_telemetry and results[label] == 0:
                        verify_quality_snapshot(processes)
                run_pair(binary, binary, echo.server_address[1], after_ready, relay=proxy)
            finally:
                if hasattr(proxy, "server"):
                    proxy.close()
        echo.shutdown()
    print(json.dumps({"summary": results, "attempts_per_build": ROUNDS * WORKERS}), flush=True)
    if not results["baseline"]:
        raise SystemExit("baseline did not reproduce the admission failure")
    if results["candidate"]:
        raise SystemExit("candidate failed one or more fresh requests during refill")


if __name__ == "__main__":
    main()
