#!/usr/bin/env python3
"""Matched synthetic SOCKS traffic; no external endpoints or runtime changes."""
import argparse
import importlib.util
import os
import pathlib
import re
import socket
import subprocess
import threading

spec = importlib.util.spec_from_file_location("load", pathlib.Path(__file__).with_name("check-load-netem.py"))
load = importlib.util.module_from_spec(spec)
spec.loader.exec_module(load)
helper = load.helper

def command(*args):
    return subprocess.check_output(["bash", str(pathlib.Path(__file__).with_name("quality-netem-port.sh")), *map(str,args)], text=True)

def direct_roundtrip(_port, target, payload, timeout):
    with socket.create_connection((helper.DEST, target), timeout=timeout) as sock:
        sock.sendall(payload)
        assert helper.recv_exact(sock, len(payload)) == payload

def measure(port, target, processes, outer, loss, label, direct=False):
    failures = 0
    # In case of partial setup failure, remove only our disposable namespace's qdisc.
    try:
        command("start", "tcp", outer, loss)
        for workers in (32, 64, 128):
            failures += load.burst(port, target, processes, workers, label,
                                   roundtrip=direct_roundtrip if direct else helper.roundtrip)
        if loss == 3 and not direct:
            failures += load.sustained(port,target,processes,label=label+"-sustained")
        stats = command("stats")
        dropped = re.search(r"dropped (\d+)", stats)
        packets = re.search(r"Sent \d+ bytes (\d+) pkt", stats)
        print(f"MATCHED_NETEM label={label} configured_loss={loss} port={outer} stats={stats}", flush=True)
        if not dropped or not packets or int(packets[1]) == 0 or (loss and int(dropped[1]) == 0):
            raise RuntimeError("no classified packet/drop evidence")
    finally:
        command("stop")
    return failures

class ApplicationLoadFailure(Exception):
    pass

def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("baseline")
    parser.add_argument("candidate")
    parser.add_argument("--loss", type=int, choices=(0,1,3,5), required=True)
    args = parser.parse_args()
    if os.environ.get("SOBER_MATCHED_LOAD") != "isolated":
        raise SystemExit("disposable netns only")
    load.verify_isolated()
    failures = 0
    builds = [("baseline",args.baseline),("candidate",args.candidate)]
    if args.loss % 2:
        builds.reverse()
    if pathlib.Path(args.baseline).resolve() == pathlib.Path(args.candidate).resolve():
        raise SystemExit("two distinct binaries required")
    with helper.EchoServer((helper.DEST,0),helper.Echo) as echo:
        thread=threading.Thread(target=echo.serve_forever,daemon=True)
        thread.start()
        try:
            target=echo.server_address[1]
            failures += measure(0,target,[],target,args.loss,f"direct-tcp-loss{args.loss}",direct=True)
            for name,binary in builds:
                label=f"{name}-camouflage-loss{args.loss}"
                binary=str(pathlib.Path(binary).resolve(strict=True))
                def after_ready(port, target, processes, outer):
                    errors = measure(port,target,processes,outer,args.loss,label)
                    if errors:
                        raise ApplicationLoadFailure(errors)
                try:
                    helper.run_pair(binary,binary,target,after_ready,include_outer_port=True)
                except ApplicationLoadFailure as error:
                    failures += int(error.args[0])
        finally:
            echo.shutdown()
            thread.join(timeout=5)
    if failures:
        raise AssertionError(f"{failures} failed applications/streams, no retries or suppression")
if __name__=="__main__":
    main()
