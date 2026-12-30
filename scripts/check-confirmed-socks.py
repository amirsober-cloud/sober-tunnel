#!/usr/bin/env python3
"""Compare verified target confirmation with legacy SOCKS only in a disposable netns."""
import argparse
import concurrent.futures
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import socket
import struct
import subprocess
import threading
import time

ROOT = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("branding_lab", ROOT / "check-branding-mimic.py")
lab = importlib.util.module_from_spec(spec)
spec.loader.exec_module(lab)


def connect_result(port, dest, target, timeout=20):
    sock = socket.create_connection(("127.0.0.1", port), timeout=timeout)
    sock.settimeout(timeout)
    try:
        sock.sendall(b"\x05\x01\x00")
        assert lab.recv_exact(sock, 2) == b"\x05\x00"
        start = time.monotonic()
        sock.sendall(b"\x05\x01\x00\x01" + socket.inet_aton(dest) + struct.pack(">H", target))
        version, status, _, atyp = lab.recv_exact(sock, 4)
        assert version == 5 and atyp in (1, 4)
        lab.recv_exact(sock, {1: 4, 4: 16}[atyp] + 2)
        return sock, status, (time.monotonic() - start) * 1000
    except BaseException:
        sock.close()
        raise


def refused_checks(port, expect_confirmed):
    # The socket is bound but not listening: a known local refused destination,
    # and never a probe of any outside address. Keep the port reserved throughout.
    with socket.socket() as reserved:
        reserved.bind((lab.DEST, 0))
        targets = [(lab.DEST, reserved.getsockname()[1]), ("127.0.0.1", reserved.getsockname()[1])]
        for dest, target in targets:
            for _ in range(4):
                sock, status, _ = connect_result(port, dest, target)
                with sock:
                    if expect_confirmed:
                        assert status == 1, ("false success", dest, status)
                    else:
                        assert status == 0, ("legacy protocol changed", status)
                        try:
                            assert sock.recv(1) == b"", "unexpected target payload"
                        except ConnectionResetError:
                            pass
    print(json.dumps({"event":"refused_and_blocked", "confirmed":expect_confirmed,"checks":8}), flush=True)


def percentile(values, fraction):
    return round(sorted(values)[int((len(values)-1)*fraction)], 2) if values else None


def matched_load(label, loss, port, target):
    total_errors = 0
    for workers in (32, 64, 128):
        def request(i):
            try:
                start = time.monotonic()
                sock, status, handshake = connect_result(port, lab.DEST, target)
                with sock:
                    assert status == 0, ("valid target failed", status)
                    data = hashlib.sha256(f"{i}".encode()).digest()*128
                    sock.sendall(data)
                    assert lab.recv_exact(sock,len(data)) == data
                return handshake, (time.monotonic()-start)*1000, None
            except (OSError, AssertionError) as err:
                return None, None, str(err)[:100]
        with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as executor:
            results = list(executor.map(request, range(workers * 3)))
        good = [r for r in results if r[2] is None]
        errors = [r[2] for r in results if r[2] is not None]
        print(json.dumps({"event":"confirmed_socks_load","build":label,"loss":loss,"workers":workers,
                          "attempts":len(results),"ok":len(good),"errors":len(errors),
                          "handshake_p95_ms":percentile([r[0] for r in good],.95),
                          "total_p95_ms":percentile([r[1] for r in good],.95),
                          "total_p99_ms":percentile([r[1] for r in good],.99),
                          "sample_errors":errors[:3]}),flush=True)
        total_errors += len(errors)
    return total_errors

def sustained(label, loss, port, target):
    def connection(i):
        ok = slow = 0
        try:
            sock, status, _ = connect_result(port,lab.DEST,target)
            with sock:
                assert status == 0
                for seq in range(30):
                    payload = hashlib.sha256(f"{i}:{seq}".encode()).digest()*128
                    start = time.monotonic()
                    sock.sendall(payload)
                    assert lab.recv_exact(sock,len(payload)) == payload
                    slow += time.monotonic()-start > 1
                    ok += 1
                    time.sleep(.1)
            return ok,slow,0
        except (AssertionError,OSError):
            return ok,slow,1
    with concurrent.futures.ThreadPoolExecutor(max_workers=32) as executor:
        rows=list(executor.map(connection,range(32)))
    good,slow,failed=(sum(r[i] for r in rows) for i in range(3))
    print(json.dumps({"event":"confirmed_socks_sustained","build":label,"loss":loss,"expected":960,
                      "ok":good,"slow_segments":slow,"failed_streams":failed}),flush=True)
    return failed



def main():
    parser=argparse.ArgumentParser()
    parser.add_argument("old")
    parser.add_argument("new")
    parser.add_argument("--isolated-netns", action="store_true", required=True)
    parser.add_argument("--loss", type=int, choices=(0,1,3,5), required=True)
    args=parser.parse_args()
    if [x["ifname"] for x in json.loads(subprocess.check_output(["ip","-j","link","show"]))] != ["lo"]:
        raise SystemExit("expected isolated loopback-only network namespace")
    old,new=(str(Path(x).resolve(strict=True)) for x in (args.old,args.new))
    env={**os.environ,"SOBER_MATCHED_LOAD":"isolated"}
    netem=ROOT/"quality-netem-port.sh"
    with lab.EchoServer((lab.DEST,0),lab.Echo) as echo:
        threading.Thread(target=echo.serve_forever,daemon=True).start()
        failures=[]
        for label,egress,ingress,confirm,want_confirmed in [
            ("baseline",old,old,False,False),
            ("candidate-legacy-mode",new,new,False,False),
            ("candidate",new,new,True,True),
            ("mixed-new-ingress",old,new,False,False),
            ("mixed-new-egress",new,old,False,False),
        ]:
            def before_start(endpoint):
                subprocess.run(["bash",str(netem),"start","tcp",str(endpoint),str(args.loss)],env=env,check=True)
            def verify(port,target,processes):
                print(json.dumps({"event":"confirmed_socks_pair","build":label,"loss":args.loss}),flush=True)
                refused_checks(port,want_confirmed)
                failures_count=matched_load(label,args.loss,port,target) + sustained(label,args.loss,port,target)
                if failures_count: raise RuntimeError(f"{failures_count} failed requests or streams")
            try:
                lab.run_pair(egress,ingress,echo.server_address[1],verify,confirm_tcp=confirm,before_start=before_start)
            except (RuntimeError, AssertionError, OSError, subprocess.CalledProcessError) as err:
                failures.append((label,str(err)))
                print(json.dumps({"event":"confirmed_socks_pair_failure","build":label,"error":str(err)}),flush=True)
            finally:
                subprocess.run(["bash",str(netem),"stats"],env=env,check=True)
                subprocess.run(["bash",str(netem),"stop"],env=env,check=True)
        if args.loss == 0:
            def reject_legacy(port,target,processes):
                # Allow the pool to attempt several authenticated admissions.
                time.sleep(8)
                for _ in range(3):
                    sock,status,_=connect_result(port,lab.DEST,target)
                    with sock:
                        assert status==1, "strict mode downgraded to unconfirmed legacy success"
                assert all(p.poll() is None for p in processes)
                print(json.dumps({"event":"strict_legacy_refused","checks":3}),flush=True)
            lab.run_pair(old,new,echo.server_address[1],reject_legacy,confirm_tcp=True,expect_ready=False)
        if failures: raise RuntimeError(f"matched SOCKS failures: {failures}")


if __name__=="__main__":
    main()
