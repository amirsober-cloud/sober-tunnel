#!/usr/bin/env python3
"""Compare idle and concurrent security reads on the same candidate.
Run only in a disposable, loopback-only container with a non-firewall jail.
"""
import concurrent.futures as cf
import contextlib
import hashlib
import http.cookiejar
import importlib.util
import json
import os
from pathlib import Path
import secrets
import socket
import struct
import subprocess
import sys
import tempfile
import threading
import time
import urllib.parse
import urllib.request

spec = importlib.util.spec_from_file_location("mimiclab", "/scripts/check-branding-mimic.py")
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
assert Path("/.dockerenv").exists()
assert os.environ.get("SOBER_FAIL2BAN_LAB") == "isolated"
assert [p["ifname"] for p in json.loads(subprocess.check_output(["ip","-j","link","show"]))] == ["lo"]
JAILS = ("sshd","pasarguard","sober-tunnel")
CALLS = Path("/tmp/sober-security-status-calls")
TIMES = Path("/tmp/sober-security-client-time")
TIMES.write_text("")
CLIENT = "/usr/bin/fail2ban-client"
BIN = "/lab/sober-tunnel"
MIMIC = "/lab/sober-tunnel-mimic"
SERVER_CPUS = {int(x) for x in os.environ["SOBER_SERVER_CPUS"].split(",")}
LOAD_CPUS = {int(x) for x in os.environ["SOBER_LOAD_CPUS"].split(",")}
assert len(SERVER_CPUS)==len(LOAD_CPUS)==2 and not SERVER_CPUS & LOAD_CPUS
assert os.sched_getaffinity(0)==LOAD_CPUS
SERVER_PREFIX = ["taskset","-c",os.environ["SOBER_SERVER_CPUS"]]
WRAPPER = Path("/tmp/security-lab-bin")
WRAPPER.mkdir()
CALLS.write_text("")
(WRAPPER/"fail2ban-client").write_text("""#!/bin/sh
case "$*" in
  '-i status') ;;
  *) exit 99 ;;
esac
printf '%s\\n' "$*" >> /tmp/sober-security-status-calls
exec /usr/bin/time -a -o /tmp/sober-security-client-time -f "${SOBER_F2B_LAB_READER:-unknown} %e %U %S %M" /usr/bin/fail2ban-client "$@"
""")
(WRAPPER/"fail2ban-client").chmod(0o755)
env = dict(os.environ, PATH=str(WRAPPER)+":"+os.environ["PATH"], GOMAXPROCS="2")


def f2b(*args):
    return subprocess.check_output([*SERVER_PREFIX,CLIENT,*args], text=True, timeout=30)


@contextlib.contextmanager
def daemon():
    root = Path("/etc/fail2ban")
    # Explicit no-op action: no iptables/nftables or external communication.
    (root/"action.d/sober-lab-noop.conf").write_text("[Definition]\nactionstart = /bin/true\nactionstop = /bin/true\nactioncheck = /bin/true\nactionban = /bin/true\nactionunban = /bin/true\n")
    (root/"filter.d/sober-lab.conf").write_text("[Definition]\nfailregex = ^Failed test from <HOST>$\nignoreregex =\n")
    settings = "[DEFAULT]\nenabled = false\nbackend = polling\naction = sober-lab-noop\nbantime = 3600\nfindtime = 600\nmaxretry = 3\n"
    for j in JAILS:
        log = Path("/tmp")/(j+".lab.log")
        log.touch()
        settings += f"\n[{j}]\nenabled = true\nfilter = sober-lab\nbackend = polling\naction = sober-lab-noop\nlogpath = {log}\n"
    (root/"jail.local").write_text(settings)
    (root/"fail2ban.local").write_text("[Definition]\nlogtarget = /tmp/fail2ban-lab.log\ndbfile = None\n")
    started = False
    try:
        f2b("-x","start")
        started = True
        for _ in range(100):
            try:
                status = f2b("status")
                if all(j in status for j in JAILS): break
            except subprocess.CalledProcessError:
                pass
            time.sleep(.1)
        else: raise RuntimeError("real Fail2Ban jails did not start")
        # Reserved documentation addresses, only in the daemon's synthetic
        # ban list. No firewall actions are implemented in this container.
        addresses = [f"192.0.2.{i}" for i in range(1,61)]
        for j in JAILS:
            f2b("set",j,"banip",*addresses)
            state = f2b("status",j)
            assert "Currently banned:" in state and "192.0.2.60" in state, state
        print("REAL_FAIL2BAN_READY: three no-op jails, sixty synthetic bans each", flush=True)
        yield
    finally:
        if started:
            subprocess.run([*SERVER_PREFIX,CLIENT,"stop"],capture_output=True,timeout=30,check=False)


@contextlib.contextmanager
def panel(root):
    cfg = Path("/etc/sober-tunnel")
    cfg.mkdir(exist_ok=True,mode=0o700)
    port = m.free_port()
    password, prefix = secrets.token_hex(24), secrets.token_hex(12)
    path=cfg/"webui.json"
    path.write_text(json.dumps({"port":port,"password":password,"base_path":prefix,"https":False}))
    path.chmod(0o600)
    origin=f"http://127.0.0.1:{port}"
    base=f"{origin}/{prefix}/"
    jar=http.cookiejar.CookieJar()
    opener=urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
    with (root/"panel.log").open("wb") as out:
        proc=subprocess.Popen([*SERVER_PREFIX,BIN,"--webui"],stdout=out,stderr=out,env=dict(env,SOBER_F2B_LAB_READER="panel"))
        try:
            for _ in range(100):
                try:
                    opener.open(base+"login",timeout=1).close()
                    break
                except OSError:
                    if proc.poll() is not None: raise RuntimeError("panel exited")
                    time.sleep(.1)
            else: raise RuntimeError("panel unavailable")
            req=urllib.request.Request(base+"login",urllib.parse.urlencode({"password":password}).encode(),{"Origin":origin})
            opener.open(req,timeout=10).close()
            # Copy the authenticated cookie once. Every concurrent request
            # uses its own HTTP connection, not a shared cookie-jar lock.
            cookie="; ".join(c.name+"="+c.value for c in jar)
            assert cookie, "missing authenticated panel cookie"
            yield proc,base,cookie
        finally:
            proc.terminate()
            try: proc.wait(timeout=5)
            except subprocess.TimeoutExpired: proc.kill();proc.wait()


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
        bot=subprocess.Popen([*SERVER_PREFIX,"/lab/security-pressure.test","-test.v","-test.run","^TestSecurityMonitorBotSnapshotLab$"],
                             env=dict(env,SOBER_F2B_LAB_READER="bot"))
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


def assert_cpu_isolation(groups):
    # All persistent threads, not just their process leaders, must have
    # non-overlapping logical-CPU masks. Children inherit the launcher mask.
    for role,pids in groups.items():
        expected=LOAD_CPUS if role in ("python_harness_and_echo","go_test_echo") else SERVER_CPUS
        for pid in pids:
            assert os.sched_getaffinity(pid)==expected,(role,pid,os.sched_getaffinity(pid),expected)
            for task in Path(f"/proc/{pid}/task").iterdir():
                try:
                    actual=os.sched_getaffinity(int(task.name))
                except ProcessLookupError:
                    # A transient thread may exit during enumeration.
                    continue
                assert actual==expected,(role,task.name,actual,expected)
    print("SECURITY_CPU_ISOLATION_OK",json.dumps({"server":sorted(SERVER_CPUS),"load":sorted(LOAD_CPUS),"groups":sorted(groups)}),flush=True)


def process_metrics(groups):
    # Every listed PID is a process in this isolated container. RSS sums
    # include shared pages; these figures are not unique memory or host load.
    out={}
    for role,pids in groups.items():
        cpu,rss=0.,0.
        for pid in pids:
            root=Path(f"/proc/{pid}")
            stat=(root/"stat").read_text().rsplit(")",1)[1].split()
            cpu+=(int(stat[11])+int(stat[12]))/os.sysconf("SC_CLK_TCK")
            status=dict(line.split(":",1) for line in (root/"status").read_text().splitlines())
            rss+=int(status["VmRSS"].split()[0])/1024
        out[role]=(cpu,rss)
    return out


def wss_pids(panel_pid):
    found=[]
    for p in Path("/proc").iterdir():
        if not p.name.isdigit(): continue
        try:
            if int(p.name)!=panel_pid and (p/"cmdline").read_bytes().split(b"\0")[0]==BIN.encode():
                found.append(int(p.name))
        except (FileNotFoundError,ProcessLookupError):
            pass
    assert len(found)==2, ("expected exactly the two WSS engines",found)
    return found


def client_times():
    rows=[]
    for line in TIMES.read_text().splitlines():
        # GNU time captures even a short-lived real client interpreter.
        role,elapsed,user,system,rss=line.split()
        assert role in ("panel","bot")
        rows.append({"reader":role,"elapsed_ms":float(elapsed)*1000,
                     "cpu_ms":(float(user)+float(system))*1000,"max_rss_mib":round(int(rss)/1024,2)})
    return rows


def pct(values,q):
    a=sorted(values)
    return round(a[int(q*(len(a)-1))],3) if a else None


def socks_dial(port,target):
    sock=socket.create_connection(("127.0.0.1",port),timeout=10)
    try:
        sock.sendall(b"\x05\x01\x00")
        assert m.recv_exact(sock,2)==b"\x05\x00"
        sock.sendall(b"\x05\x01\x00\x01"+socket.inet_aton(m.DEST)+struct.pack(">H", target))
        version,result,_,kind=m.recv_exact(sock,4)
        assert version==5 and result==0
        size=m.recv_exact(sock,1)[0] if kind==3 else {1:4,4:16}[kind]
        m.recv_exact(sock,size+2)
        return sock
    except BaseException:
        sock.close();raise


def cgroup():
    root=Path("/sys/fs/cgroup")
    stat=dict(x.split() for x in (root/"cpu.stat").read_text().splitlines())
    return time.monotonic(),int(stat["usage_usec"])/1e6,int((root/"memory.current").read_text())/1048576


def phase(label,wss,port,target,root,mimics):
    wss_workers,mimic_workers,segments=64,32,40
    total=wss_workers+mimic_workers
    CALLS.write_text("")
    TIMES.write_text("")
    with panel(root) as (proc,base,cookie):
        assert not CALLS.read_text(), "panel queried Fail2Ban before an explicit request"
        if label=="warm-panel":
            status_request(base,cookie)
            assert CALLS.read_text().splitlines()==["-i status"]
            # Pre-warm outside the measured interval, then check zero extra reads.
            CALLS.write_text("")
            TIMES.write_text("")
        groups={"python_harness_and_echo":[os.getpid()],"go_test_echo":[os.getppid()],
                "panel":[proc.pid],"wss":wss_pids(proc.pid),
                "camouflage":[p.pid for p in mimics],
                "fail2ban_daemon":[int(Path("/var/run/fail2ban/fail2ban.pid").read_text().strip())]}
        assert_cpu_isolation(groups)
        gate=threading.Barrier(total+1,timeout=30)
        def worker(kind,idx):
            conn=None
            latencies=[]
            try:
                conn=(socket.create_connection(wss,timeout=10) if kind=="wss" else socks_dial(port,target))
                gate.wait()
                for segment in range(segments):
                    start=time.monotonic()
                    payload=hashlib.sha256(f"{kind}:{idx}:{segment}".encode()).digest()*1024
                    conn.settimeout(8)
                    conn.sendall(payload)
                    assert m.recv_exact(conn,len(payload))==payload
                    elapsed=time.monotonic()-start
                    latencies.append((start,elapsed*1000))
                    time.sleep(max(0,.5-elapsed))
                return kind,latencies,None
            except Exception as error:
                gate.abort()
                return kind,latencies,repr(error)
            finally:
                if conn is not None: conn.close()
        with cf.ThreadPoolExecutor(max_workers=total) as executor:
            jobs=[executor.submit(worker,kind,i) for kind,n in [("wss",wss_workers),("camouflage",mimic_workers)] for i in range(n)]
            gate.wait()
            before=cgroup()
            start_process=process_metrics(groups)
            peak={k:v[1] for k,v in start_process.items()}
            memory=[before[2]]
            burst=None
            with cf.ThreadPoolExecutor(max_workers=1) as control:
                time.sleep(2)
                window_start=process_metrics(groups)
                tick=time.monotonic()
                if label!="idle": burst=control.submit(security_burst,base,cookie,label)
                window_end=None
                while not all(job.done() for job in jobs):
                    memory.append(cgroup()[2])
                    sample=process_metrics(groups)
                    for k,v in sample.items(): peak[k]=max(peak[k],v[1])
                    if window_end is None and time.monotonic()>=tick+3: window_end=sample
                    time.sleep(.2)
                duration=burst.result() if burst is not None else 0
            results=[job.result() for job in jobs]
            final_process=process_metrics(groups)
            after=cgroup()
        assert_cpu_isolation(groups)
        assert window_end is not None
        expected={"idle":[],"warm-panel":[],"cold-panel":["panel"],"cold-bot":["bot"],"cold-both":["panel","bot"]}[label]
        observed=CALLS.read_text().splitlines()
        assert observed==["-i status"]*len(expected),("unexpected real daemon calls",observed)
        timing=client_times()
        assert sorted(x["reader"] for x in timing)==sorted(expected), timing
        out={"phase":label,"actual_daemon_commands":len(observed),
             "control_duration_ms":round(duration,3),
             "cpu_pct_one_core":round(100*(after[1]-before[1])/(after[0]-before[0]),2),
             "peak_cgroup_mib":round(max(memory+[after[2]]),2),
             "processes":{k:{"cpu_ms":round(1000*(final_process[k][0]-v[0]),2),
                             "window_cpu_ms":round(1000*(window_end[k][0]-window_start[k][0]),2),
                             "peak_rss_mib":round(max(peak[k],final_process[k][1]),2)}
                          for k,v in start_process.items()},
             "client_process_times":timing}
        for kind,n in [("wss",wss_workers),("camouflage",mimic_workers)]:
            selected=[(v,e) for k,v,e in results if k==kind]
            samples=[v for samples,_ in selected for v in samples]
            values=[v for _,v in samples]
            # Sample segments started in the same fixed window in each phase.
            window=[v for stamp,v in samples if tick<=stamp<tick+3]
            errors=[e for _,e in selected if e]
            out[kind]={"segments":len(values),"expected":n*segments,"errors":len(errors),
                       "slow_over_1s":sum(v>1000 for v in values),"p95_ms":pct(values,.95),"p99_ms":pct(values,.99),
                       "window_segments":len(window),"window_p95_ms":pct(window,.95),"window_p99_ms":pct(window,.99)}
            if errors: print("SEGMENT_ERROR",kind,errors[:3],flush=True)
        print("SECURITY_DIAGNOSTIC",json.dumps(out),flush=True)
        for k in ("wss","camouflage"):
            assert out[k]["segments"]==out[k]["expected"] and not out[k]["errors"] and out[k]["window_segments"]>0, out
        return out


def main():
    host,port=sys.argv[1].rsplit(":",1)
    wss=(host,int(port))
    trial=int(os.environ["SOBER_SECURITY_TRIAL"])
    orders={1:("idle","cold-both","warm-panel","cold-panel","cold-bot","idle"),
            2:("warm-panel","cold-bot","cold-panel","idle","cold-both","idle"),
            3:("cold-both","cold-panel","idle","warm-panel","cold-bot","idle")}
    with tempfile.TemporaryDirectory(prefix="security-pressure-") as work, daemon(), m.EchoServer((m.DEST,0),m.Echo) as echo:
        threading.Thread(target=echo.serve_forever,daemon=True).start()
        def run(socks,target,processes):
            print("SECURITY_TRIAL",trial,flush=True)
            rows=[phase(label,wss,socks,target,Path(work),processes) for label in orders[trial]]
            # Diagnostic only: don't hide tail delay behind a permissive PASS.
            # Missing/corrupt segments and unexpected cache reads still fail.
            print("SECURITY_DIAGNOSTIC_COMPLETE",trial,len(rows),flush=True)
        m.run_pair("/lab/mimic-on-server-cpus","/lab/mimic-on-server-cpus",echo.server_address[1],run)
        echo.shutdown()


if __name__=="__main__":
    main()
