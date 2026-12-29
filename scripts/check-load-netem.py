#!/usr/bin/env python3
"""High-load Camouflage TCP application tests in a disposable loopback netns."""
import argparse
import concurrent.futures
import hashlib
import importlib.util
import json
import pathlib
import re
import socket
import struct
import subprocess
import threading
import time

spec = importlib.util.spec_from_file_location(
    "branding_helper", pathlib.Path(__file__).with_name("check-branding-mimic.py")
)
helper = importlib.util.module_from_spec(spec)
spec.loader.exec_module(helper)

ROUNDS = 3
PAYLOAD_BYTES = 64 * 1024


def tc(*args):
    return subprocess.check_output(["tc", *args], text=True, stderr=subprocess.STDOUT)


def verify_isolated():
    links = json.loads(subprocess.check_output(["ip", "-j", "link", "show"]))
    if [link["ifname"] for link in links] != ["lo"]:
        raise SystemExit("refusing impairment outside loopback-only network namespace")


def burst(port, target, processes, workers, label, roundtrip=helper.roundtrip):
    latencies, errors = [], []
    began = time.monotonic()
    before = helper.process_sample(processes)
    for round_no in range(ROUNDS):
        gate = threading.Barrier(workers + 1, timeout=15)

        def run(worker):
            payload = hashlib.sha256(f"{label}:{round_no}:{worker}".encode()).digest() * (PAYLOAD_BYTES // 32)
            gate.wait()
            start = time.monotonic()
            try:
                roundtrip(port, target, payload, timeout=25)
                return (time.monotonic() - start) * 1000, None
            except (OSError, AssertionError, KeyError) as err:
                return None, repr(err)

        with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
            jobs = [pool.submit(run, worker) for worker in range(workers)]
            gate.wait()
            for future in jobs:
                ms, error = future.result()
                if error is not None:
                    errors.append(error)
                else:
                    latencies.append(ms)
    end = helper.process_sample(processes)
    latencies.sort()

    def pct(q):
        return round(latencies[int(q * (len(latencies) - 1))], 2) if latencies else None

    print(json.dumps({
        "engine": "Camouflage", "profile": label, "workers": workers,
        "attempts": workers * ROUNDS, "ok": len(latencies), "errors": len(errors),
        "p50_ms": pct(.5), "p95_ms": pct(.95), "p99_ms": pct(.99),
        "echo_mbps": round(len(latencies) * PAYLOAD_BYTES * 16 / (time.monotonic() - began) / 1e6, 2),
        "rss_before_after_mib": [round(before[1], 2), round(end[1], 2)],
        "fds_before_after": [before[2], end[2]],
        "error_examples": errors[:5],
    }), flush=True)
    return len(errors)



def connect_socks(port, target):
    sock = socket.create_connection(("127.0.0.1", port), timeout=8)
    try:
        sock.sendall(b"\x05\x01\x00")
        assert helper.recv_exact(sock, 2) == b"\x05\x00"
        sock.sendall(b"\x05\x01\x00\x01" + socket.inet_aton(helper.DEST) + struct.pack(">H", target))
        version, result, _, atyp = helper.recv_exact(sock, 4)
        assert version == 5 and result == 0
        if atyp == 3:
            helper.recv_exact(sock, helper.recv_exact(sock, 1)[0])
        else:
            helper.recv_exact(sock, {1: 4, 4: 16}[atyp])
        helper.recv_exact(sock, 2)
        return sock
    except BaseException:
        sock.close()
        raise


def sustained(port, target, processes, label="loss3-sustained"):
    workers, segments, size = 64, 30, 32 * 1024
    gate = threading.Barrier(workers + 1, timeout=15)

    def stream(worker):
        ok, slow = 0, 0
        gate.wait()
        try:
            with connect_socks(port, target) as sock:
                for seq in range(segments):
                    start = time.monotonic()
                    payload = hashlib.sha256(f"stream:{worker}:{seq}".encode()).digest() * (size // 32)
                    sock.sendall(payload)
                    assert helper.recv_exact(sock, size) == payload
                    ok += 1
                    elapsed = time.monotonic() - start
                    slow += elapsed > 1
                    if seq < segments - 1:
                        time.sleep(max(0, 1 - elapsed))
            return ok, slow, None
        except (OSError, AssertionError, KeyError) as err:
            return ok, slow, repr(err)

    before = helper.process_sample(processes)
    with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
        jobs = [pool.submit(stream, i) for i in range(workers)]
        gate.wait()
        results = [job.result() for job in jobs]
    after = helper.process_sample(processes)
    failures = [r[2] for r in results if r[2] is not None]
    ok = sum(r[0] for r in results)
    print(json.dumps({
        "engine": "Camouflage", "profile": label,
        "streams": workers, "segments_ok": ok, "segments_expected": workers * segments,
        "slow_segments": sum(r[1] for r in results), "failed_streams": len(failures),
        "rss_before_after_mib": [round(before[1], 2), round(after[1], 2)],
        "fds_before_after": [before[2], after[2]], "error_examples": failures[:5],
    }), flush=True)
    return len(failures) + int(ok != workers * segments)


def run_profiles(port, target, processes):
    failures = 0
    for workers in (64, 128):
        failures += burst(port, target, processes, workers, "clean")
    for loss in (1, 3, 5):
        tc("qdisc", "replace", "dev", "lo", "root", "netem", "limit", "10000", "delay", "20ms", "5ms", "loss", f"{loss}%")
        try:
            for workers in (64, 128):
                failures += burst(port, target, processes, workers, f"loss{loss}")
            if loss == 3:
                failures += sustained(port, target, processes)
            stats = tc("-s", "qdisc", "show", "dev", "lo")
            count = re.search(r"dropped (\d+)", stats)
            if not count or int(count[1]) == 0:
                raise RuntimeError(f"no actual kernel drops at {loss}%: {stats}")
            print(json.dumps({"profile": f"loss{loss}", "kernel_dropped": int(count[1])}), flush=True)
        finally:
            tc("qdisc", "del", "dev", "lo", "root")
    # Verify cleanup/recovery after impairment using a fresh loaded burst.
    failures += burst(port, target, processes, 64, "recovered-clean")
    if failures:
        raise AssertionError(f"{failures} application connections failed; no retry or result suppression")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("binary")
    parser.add_argument("--isolated-netns", action="store_true", required=True)
    args = parser.parse_args()
    verify_isolated()
    binary = str(pathlib.Path(args.binary).resolve(strict=True))
    with helper.EchoServer((helper.DEST, 0), helper.Echo) as echo:
        thread = threading.Thread(target=echo.serve_forever, daemon=True)
        thread.start()
        try:
            helper.run_pair(binary, binary, echo.server_address[1], run_profiles)
        finally:
            echo.shutdown()
            thread.join(timeout=5)


if __name__ == "__main__":
    main()
