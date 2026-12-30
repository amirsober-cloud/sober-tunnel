#!/usr/bin/env python3
"""Separate interpreter for authenticated HTTP and test-only bot traffic."""
import concurrent.futures as cf
import json
import os
from pathlib import Path
import subprocess
import sys
import threading
import time
import urllib.parse
import urllib.request

def pct(values,q):
    a=sorted(values)
    return round(a[int(q*(len(a)-1))],3) if a else None


def status_request(base,cookie,reveal=False):
    started=time.monotonic()
    url=base+"api/security-report"+("?reveal=1" if reveal else "")
    req=urllib.request.Request(url,headers={"Cookie":cookie})
    with urllib.request.urlopen(req,timeout=8) as response:
        assert response.headers.get("Cache-Control")=="no-store"
        body=json.load(response)
    assert body["fail2banOK"] and len(body["jails"])==3
    for jail in body["jails"]:
        assert jail["state"]=="available" and jail["banned"]==60
        assert jail["truncated"] and len(jail["addresses"])==50
        if reveal:
            assert all("/" not in ip and ip.startswith("192.0.2.") for ip in jail["addresses"])
        else:
            assert set(jail["addresses"])=={"192.0.2.0/24"}
    return body["jailsChecked"], (time.monotonic()-started)*1000


def security_burst(base,cookie,label):
    # Warm controls perform identical authenticated HTTP requests without
    # daemon reads. Cold panel and cold bot can also be measured independently.
    bot=None
    started=time.monotonic()
    if label in ("cold-both","cold-bot"):
        bot=subprocess.Popen(["taskset","-c",os.environ["SOBER_SERVER_CPUS"],"/lab/security-pressure.test","-test.v","-test.run","^TestSecurityMonitorBotSnapshotLab$"],
                             env=dict(os.environ,SOBER_F2B_LAB_READER="bot"))
    try:
        if label in ("warm-panel","cold-panel","cold-both"):
            gate=threading.Barrier(65,timeout=10)
            def call(i):
                gate.wait()
                return status_request(base,cookie,i%4==0)
            with cf.ThreadPoolExecutor(max_workers=64) as executor:
                pending=[executor.submit(call,i) for i in range(64)]
                gate.wait()
                results=[p.result() for p in pending]
            results.append(status_request(base,cookie))
            assert len({stamp for stamp,_ in results})==1
            print("SECURITY_BURST",json.dumps({"phase":label,"requests":len(results),
                  "p95_ms":pct([x[1] for x in results],.95),"max_ms":max(x[1] for x in results)}),flush=True)
        if bot is not None:
            assert bot.wait(timeout=10)==0
        return (time.monotonic()-started)*1000
    finally:
        if bot is not None and bot.poll() is None: bot.kill();bot.wait()


def main():
    assert Path("/.dockerenv").exists() and os.environ.get("SOBER_FAIL2BAN_LAB")=="isolated"
    assert [p["ifname"] for p in json.loads(subprocess.check_output(["ip","-j","link","show"]))]==["lo"]
    base,cookie,label=json.loads(sys.stdin.readline())
    url=urllib.parse.urlsplit(base)
    assert url.scheme=="http" and url.hostname=="127.0.0.1" and url.username is None
    assert label in ("idle","warm-panel","cold-panel","cold-bot","cold-both")
    print("SECURITY_CONTROL_READY",flush=True)
    assert sys.stdin.readline().strip()=="go"
    duration=0 if label=="idle" else security_burst(base,cookie,label)
    print("SECURITY_CONTROL_DONE",json.dumps({"duration_ms":duration}),flush=True)
    # Stay available for /proc sampling until the end of the transfer phase.
    assert sys.stdin.readline().strip()=="stop"


if __name__=="__main__":
    main()
