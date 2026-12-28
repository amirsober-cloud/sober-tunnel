#!/usr/bin/env python3
"""Synthetic segmented media over both actual engines, in an isolated Linux netns."""
import sys, argparse, concurrent.futures, json, os, pathlib, random, socket, socketserver, statistics, struct, subprocess, tempfile, threading, time
CAM_DEST_PORT=80
TOKEN='quality-local-test-only-0123456789'
BLOCK=random.Random(20261228).randbytes(65536)
class Server(socketserver.ThreadingTCPServer):
    daemon_threads=True; allow_reuse_address=True; request_queue_size=256

def exact(c,n,verify=False,deadline=None):
    out=bytearray() if not verify else None
    offset=0
    while n:
        if deadline is not None:
            remaining=deadline-time.monotonic()
            if remaining<=0:raise TimeoutError('segment wall-clock deadline')
            c.settimeout(min(8,remaining))
        b=c.recv(min(n,65536))
        if not b: raise OSError('EOF')
        if verify:
            idx=offset%len(BLOCK)
            expected=(BLOCK[idx:]+BLOCK[:idx])[:len(b)] if idx+len(b)>len(BLOCK) else BLOCK[idx:idx+len(b)]
            if b!=expected: raise ValueError('data mismatch')
            offset+=len(b)
        else: out.extend(b)
        n-=len(b)
    return bytes(out) if out is not None else None

class Origin(socketserver.BaseRequestHandler):
    def handle(self):
        try:
            while True:
                n,delay=struct.unpack('>II',exact(self.request,8))
                if not 0<n<=3_000_000 or delay>1000:raise ValueError("invalid fixture request")
                time.sleep(delay/1000)
                while n:
                    q=min(n,len(BLOCK));self.request.sendall(BLOCK[:q]);n-=q
        except OSError: pass

def freeport():
    with socket.socket() as s:s.bind(('127.0.0.1',0));return s.getsockname()[1]

def sockconnect(port,cam=False,deadline=None):
    timeout=6 if deadline is None else min(6,deadline-time.monotonic())
    if timeout<=0:raise TimeoutError('segment wall-clock deadline')
    c=socket.create_connection(('127.0.0.1',port),timeout=timeout);c.settimeout(8)
    try:
        if cam:
            c.sendall(b'\x05\x01\x00')
            if exact(c,2,deadline=deadline)!=b'\x05\x00':raise OSError('SOCKS negotiation failed')
            c.sendall(b'\x05\x01\x00\x01'+socket.inet_aton('198.51.100.10')+struct.pack('>H',CAM_DEST_PORT))
            v,st,_,at=exact(c,4,deadline=deadline)
            if v!=5 or st:raise OSError(f'SOCKS failure {st}')
            exact(c,exact(c,1,deadline=deadline)[0] if at==3 else {1:4,4:16}[at],deadline=deadline);exact(c,2,deadline=deadline)
        return c
    except BaseException:
        c.close();raise

class KernelLink:
    # Only called after verify_namespace. Filters apply to the outer tunnel port,
    # never the local origin or player. Both directions share the netem queue.
    def __init__(self, port, protocol=6):
        self.lock=threading.Lock();self.timer=None;self.prof=None;self.fault=None;self.blackout_started=False
        self.tc('qdisc','replace','dev','lo','root','handle','1:','prio','bands','3','priomap',*(['0']*16))
        self.tc('qdisc','replace','dev','lo','parent','1:3','handle','30:','netem','limit','4096')
        for field in ('sport','dport'):
            self.tc('filter','add','dev','lo','protocol','ip','parent','1:','prio','1','u32','match','ip','protocol',str(protocol),'0xff','match','ip',field,str(port),'0xffff','flowid','1:3')
    def tc(self,*args):subprocess.run(['tc',*args],check=True,stdout=subprocess.DEVNULL)
    def apply(self,blackout=False):
        p=self.prof;delay=str(p['rtt']/2)+'ms';jitter=str(p['jitter']/2)+'ms';loss='100%' if blackout else str(p['loss'])+'%'
        delay_args=['delay',delay]
        if p['jitter']:delay_args += [jitter,'distribution','normal']
        self.tc('qdisc','change','dev','lo','parent','1:3','handle','30:','netem','limit','4096',*delay_args,'loss',loss,'rate',str(p['mbps'])+'mbit')
    def stats(self):
        return json.loads(subprocess.check_output(['tc','-s','-j','qdisc','show','dev','lo']))
    def configure(self,p):
        self.finish()
        with self.lock:self.prof=p;self.fault=None;self.blackout_started=False;self.apply()
    def disconnect(self):
        with self.lock:
            try:self.apply(True);self.blackout_started=True
            except Exception as e:self.fault=e;return
            self.timer=threading.Timer(3 if self.prof['name']=='pause' else 5,self.restore);self.timer.daemon=True;self.timer.start()
    def restore(self):
        with self.lock:
            try:self.apply()
            except Exception as e:self.fault=e
    def finish(self):
        with self.lock:
            if self.timer:self.timer.cancel();self.timer=None
            if self.prof:self.apply()
            if self.fault:raise RuntimeError("netem timer failed") from self.fault
    def close(self):
        self.finish();self.tc('qdisc','del','dev','lo','root')

def verify_namespace():
    if os.geteuid()!=0:raise SystemExit('requires disposable root network namespace')
    links=json.loads(subprocess.check_output(['ip','-j','link','show']))
    if [x['ifname'] for x in links]!=['lo']:raise SystemExit('refusing non-isolated network namespace')
    if subprocess.check_output(['ip','route','show','default']).strip():raise SystemExit('refusing default route')
    addrs=json.loads(subprocess.check_output(['ip','-j','address','show','dev','lo']))
    if '198.51.100.10' not in [a.get('local') for l in addrs for a in l.get('addr_info',[])]:raise SystemExit('missing documentation-only fixture address')

def sample(ps):
    rss=cpu=0
    for p in ps:
        if p.poll() is not None:raise RuntimeError('engine exited')
        stat=pathlib.Path(f'/proc/{p.pid}/stat').read_text().rsplit(')',1)[1].split(); cpu+=(int(stat[11])+int(stat[12]))/os.sysconf('SC_CLK_TCK')
        for l in pathlib.Path(f'/proc/{p.pid}/status').read_text().splitlines():
            if l.startswith('VmRSS:'):rss+=int(l.split()[1])/1024
    return rss,cpu

def worker(port,cam,mbit,segments,hard_deadline=False):
    c=None;lat=[];stalls=[];buffer=0;start=time.monotonic();last=start;started=False;startup=None;retries=0;errors=[];received=0
    try:
        for i in range(segments):
            size=int(mbit*1e6/8)
            # Keep at most ~4 seconds ahead, then download another segment.
            if started and buffer>4:time.sleep(buffer-4)
            t0=time.monotonic();ok=False
            for attempt in range(40):
                if time.monotonic()-t0>20:break
                try:
                    if c is None:c=sockconnect(port,cam,t0+20 if hard_deadline else None)
                    if hard_deadline:
                        remaining=t0+20-time.monotonic()
                        if remaining<=0:raise TimeoutError('segment wall-clock deadline')
                        c.settimeout(min(8,remaining))
                    c.sendall(struct.pack('>II',size,0));exact(c,size,True,t0+20 if hard_deadline else None);ok=True;break
                except (OSError,AssertionError) as e:
                    retries+=1;errors.append(str(e)[:120])
                    if c:c.close();c=None
                    time.sleep(.5)
            if not ok:break
            now=time.monotonic();lat.append((now-t0)*1000);received+=size
            if started:
                elapsed=now-last
                if elapsed>buffer:stalls.append(elapsed-buffer)
                buffer=max(0,buffer-elapsed)+1
            else:
                buffer+=1
                if buffer>=3:started=True;startup=now-start
            last=now
    finally:
        if c:c.close()
    return {'mbit':mbit,'segments':len(lat),'lat':lat,'startup_s':startup,'stalls':stalls,'retries':retries,'errors':errors,'received':received}

def run_case(port,cam,prof,ps,proxy,diagnostic=False,preconfigured=False):
    if not preconfigured:proxy.configure(prof)
    qstart=proxy.stats() if diagnostic else None
    t0=time.monotonic();samples=[sample(ps)];cg_samples=[cgroup_sample()]
    rates=prof['rates'];segments=prof['segments'];kill=None
    if prof.get('disconnect') or prof.get('pause'):
        kill=threading.Timer(4,proxy.disconnect);kill.daemon=True;kill.start()
    try:
        with concurrent.futures.ThreadPoolExecutor(max_workers=len(rates)) as ex:
            jobs=[ex.submit(worker,port,cam,rate,segments,diagnostic) for rate in rates]
            while not all(x.done() for x in jobs):time.sleep(.5);samples.append(sample(ps));cg_samples.append(cgroup_sample())
            rows=[x.result() for x in jobs]
    finally:
        if kill:kill.cancel()
        qend=proxy.stats() if diagnostic else None
        proxy.finish()
    if (prof.get('pause') or prof.get('disconnect')) and not proxy.blackout_started:raise RuntimeError('blackout was not applied')
    elapsed=time.monotonic()-t0;lat=sorted(x for row in rows for x in row['lat']);st=[x for row in rows for x in row['stalls']];rss=[x[0] for x in samples];starts=[row['startup_s'] for row in rows if row['startup_s'] is not None]
    return {'profile':prof['name'],'netem_before':qstart,'netem_after':qend,'rtt_configured_ms':prof['rtt'],'jitter_configured_ms':prof['jitter'],'netem_loss_pct':prof['loss'],'streams':len(rates),'segments_expected':segments*len(rates),'segments_ok':sum(r['segments'] for r in rows),'retry_events':sum(r['retries'] for r in rows),'stall_events':len(st),'stall_s':round(sum(st),3),'max_stall_s':round(max(st,default=0),3),'players_started':len(starts),'startup_max_s':round(max(starts),3) if starts else None,'max_segment_ms':round(max(lat),2) if lat else None,'p95_segment_ms':round(lat[int(.95*(len(lat)-1))],2) if lat else None,'p99_segment_ms':round(lat[int(.99*(len(lat)-1))],2) if lat else None,'download_mbps':round(sum(r['received'] for r in rows)*8/1e6/elapsed,2),'rss_median_mib':round(statistics.median(rss),2),'rss_peak_mib':round(max(rss),2),'cgroup_current_peak_mib':round(max(int(x['memory.current']) for x in cg_samples)/1048576,2),'cgroup_socket_peak_mib':round(max((int(x['socket_memory'].split()[1]) for x in cg_samples if x['socket_memory'].startswith('sock ')),default=0)/1048576,3),'cpu_pct_one_core':round(100*(samples[-1][1]-samples[0][1])/elapsed,2),'per_stream':[{k:v for k,v in r.items() if k!='lat'} for r in rows]}

PROFILES=[{'name':'healthy','rtt':50,'jitter':3,'loss':0,'mbps':100,'rates':[5,20],'segments':8},{'name':'moderate','rtt':150,'jitter':20,'loss':1,'mbps':100,'rates':[5,20,5,20],'segments':8},{'name':'severe','rtt':300,'jitter':40,'loss':5,'mbps':100,'rates':[5,20],'segments':8},{'name':'pause','rtt':150,'jitter':15,'loss':1,'mbps':100,'rates':[5,20,5,20],'segments':10,'pause':True},{'name':'outage5s','rtt':100,'jitter':10,'loss':0,'mbps':100,'rates':[5,20],'segments':10,'disconnect':True},{'name':'concurrency','rtt':50,'jitter':5,'loss':0,'mbps':100,'rates':[2]*32,'segments':6,'memory_reserve_mib':640}]

def run(build,engine,profiles,binroot,diagnostic=False,mux_profile="default",repetition=0):
    global CAM_DEST_PORT
    cam=engine=='cam';base=binroot/build;env={**os.environ,'GOMAXPROCS':'2'}
    if diagnostic:env.pop('GOMEMLIMIT',None)
    else:env['GOMEMLIMIT']='64MiB'
    if diagnostic and len(profiles)!=1:raise ValueError('one fresh profile per diagnostic run')
    with tempfile.TemporaryDirectory() as work:
        d=pathlib.Path(work);ps=[];logs=[];link=None
        origin=Server(('198.51.100.10' if cam else '127.0.0.1',0),Origin)
        threading.Thread(target=origin.serve_forever,daemon=True).start();CAM_DEST_PORT=origin.server_address[1]
        protocol=17 if engine in ('quic','kcp') else 6
        if protocol==17:
            with socket.socket(socket.AF_INET,socket.SOCK_DGRAM) as udp:udp.bind(('127.0.0.1',0));tunnel=udp.getsockname()[1]
        else:tunnel=freeport()
        entry=freeport()
        while entry==tunnel:entry=freeport()
        def spawn(binary,args):
            f=open(d/f'p{len(ps)}.log','wb');logs.append(f);ps.append(subprocess.Popen([str(binary),*args],cwd=work,env=env,stdout=f,stderr=subprocess.STDOUT))
        try:
            if diagnostic:
                # Impair the path before any handshake; never reuse sessions
                # between profiles or introduce an abrupt RTT step after warmup.
                link=KernelLink(tunnel,protocol);link.configure(profiles[0])
            if cam:
                foreign=d/'foreign.json';hub=d/'hub.json'
                decoy=freeport()
                while decoy in (entry,tunnel):decoy=freeport()
                foreign.write_text(json.dumps({'role':'foreign','auth_token':TOKEN,'egress_ip_mode':'ipv4','mimics':[{'type':'tls','port':tunnel}],'decoy_port':decoy,'http_decoy_port':-1}))
                hub.write_text(json.dumps({'role':'iran','foreign_nodes':[{'alias':'test','auth_token':TOKEN,'local_socks_port':entry,'socks_bind':'127.0.0.1','min_connections':2,'max_connections':4,'bandwidth_limit_mbps':100,'bandwidth_jitter_mbps':0,'endpoints':[{'target':f'127.0.0.1:{tunnel}','mimic':'tls'}]}]}))
                spawn(base/'sober-tunnel-mimic',['--foreground','--config',str(foreign)]);spawn(base/'sober-tunnel-mimic',['--foreground','--config',str(hub)])
            else:
                srv=d/'server.toml';cli=d/'client.toml'
                srv.write_text(f'[server]\nbind_addr="127.0.0.1:{tunnel}"\ntransport="{engine}"\ntoken="{TOKEN}"\nports=["{entry}=127.0.0.1:{origin.server_address[1]}"]\nlog_level="error"\nskip_optz=true\n')
                cli.write_text(f'[client]\nremote_addr="127.0.0.1:{tunnel}"\ntransport="{engine}"\ntoken="{TOKEN}"\nlog_level="error"\nskip_optz=true\n')
                if mux_profile=='turbo-mux':
                    # Existing wizard Turbo mux fields only, identical at both
                    # ends. This is a separate fixture, never a default change.
                    extra='mux_session=8\nmux_version=2\nmux_framesize=32768\nmux_recievebuffer=16777216\nmux_streambuffer=2097152\nnodelay=true\n'
                    for f in (srv,cli):
                        with f.open('a') as stream:stream.write(extra)
                spawn(base/'sober-tunnel',['-c',str(srv)]);time.sleep(.5);spawn(base/'sober-tunnel',['-c',str(cli)])
            # Readiness transfer: before impairment in original mode, after impairment in diagnostic mode.
            deadline=time.monotonic()+30
            while True:
                try:
                    with sockconnect(entry,cam) as c:c.sendall(struct.pack('>II',1024,0));exact(c,1024,True)
                    break
                except (OSError,AssertionError):
                    if time.monotonic()>deadline:raise
                    time.sleep(.3)
            if link is None:link=KernelLink(tunnel,protocol)
            rows=[]
            for prof in profiles:
                reserve=None
                try:
                    if prof.get('memory_reserve_mib'):
                        reserve=subprocess.Popen([sys.executable,'-c','import sys,time; a=bytearray(int(sys.argv[1])*1048576); a[::4096]=bytes([1])*(len(a)//4096); print("READY",flush=True); time.sleep(300)',str(prof['memory_reserve_mib'])],stdout=subprocess.PIPE,text=True)
                        if reserve.stdout.readline().strip()!='READY':raise RuntimeError('memory pressure fixture failed')
                    row=run_case(entry,cam,prof,ps,link,diagnostic,diagnostic)
                    if reserve and reserve.poll() is not None:raise RuntimeError('memory pressure fixture exited')
                finally:
                    if reserve:reserve.terminate();reserve.wait(timeout=5)
                row['memory_reserve_mib']=prof.get('memory_reserve_mib',0);row.update({'engine':engine,'build':build,'diagnostic':diagnostic,'mux_profile':mux_profile,'repetition':repetition,'scope':'real binary pair, outer '+('UDP' if protocol==17 else 'TCP')+' netem'});print(json.dumps(row),flush=True);rows.append(row);time.sleep(.5)
            return rows
        except Exception:
            for p in d.glob('*.log'):print(p.name,p.read_text(errors='replace')[-2000:],flush=True)
            raise
        finally:
            try:
                if link:link.close()
            finally:
                for child in ps:child.terminate()
                for p in ps:
                    try:p.wait(timeout=5)
                    except subprocess.TimeoutExpired:p.kill();p.wait()
                for f in logs:f.close()
                origin.shutdown();origin.server_close()

def cgroup_sample():
    rel=next((l.split('::',1)[1] for l in pathlib.Path('/proc/self/cgroup').read_text().splitlines() if l.startswith('0::')),None)
    if rel is None:raise SystemExit('requires cgroup v2')
    p=pathlib.Path('/sys/fs/cgroup')/rel.lstrip('/')
    values={name:(p/name).read_text().strip() for name in ('memory.max','memory.current','memory.peak','memory.events')}
    values['socket_memory']=next((line for line in (p/'memory.stat').read_text().splitlines() if line.startswith('sock ')),'unavailable')
    return values

def direct_control(prof):
    # TCP origin only; a calibration, not a proof of datagram-carrier capacity.
    with Server(('127.0.0.1',0),Origin) as origin:
        threading.Thread(target=origin.serve_forever,daemon=True).start()
        port=origin.server_address[1];link=KernelLink(port,6)
        try:
            row=run_case(port,False,prof,[],link,diagnostic=True)
            row['build']='direct';row['scope']='direct TCP control, no tunnel';print(json.dumps(row),flush=True);return row
        finally:
            try:link.close()
            finally:origin.shutdown()


def run_diagnostics(engine,binroot):
    clean=dict(PROFILES[0],name='clean',rtt=0,jitter=0,loss=0)
    stable=dict(PROFILES[0],name='stable50',jitter=0,loss=0)
    # Original 50/150/300ms workloads and the clean/zero-jitter controls.
    # All original quality gates are kept; these are additional measurements.
    tests=[clean,stable,*PROFILES[:3]]
    all_rows=[]
    for prof in tests:
        all_rows.append(direct_control(prof))
        order=('base','new','new','base') if prof['name'] in ('healthy','moderate','severe') else ('base','new')
        for repetition,build in enumerate(order):
            try:all_rows+=run(build,engine,[prof],binroot,True,'default',repetition)
            except (OSError,RuntimeError,subprocess.CalledProcessError) as exc:
                print(json.dumps({'profile':prof['name'],'build':build,'engine':engine,'diagnostic':True,'repetition':repetition,'setup_failed':str(exc)}),flush=True)
                all_rows.append({'profile':prof['name'],'setup_failed':True})
        # Re-test the known 64 KiB vs the existing wider mux fixture, not a
        # proposed change to live servers. Original failure still visible.
        if engine=='tcpmux' and prof['name'] in ('stable50','moderate'):
            for repetition,build in enumerate(('base','new','new','base')):
                try:all_rows+=run(build,engine,[prof],binroot,True,'turbo-mux',repetition)
                except (OSError,RuntimeError,subprocess.CalledProcessError) as exc:
                    print(json.dumps({'profile':prof['name'],'build':build,'engine':engine,'mux_profile':'turbo-mux','setup_failed':str(exc)}),flush=True)
                    all_rows.append({'profile':prof['name'],'setup_failed':True})
    return all_rows

if __name__=='__main__':
    ap=argparse.ArgumentParser();ap.add_argument('binroot',type=pathlib.Path);ap.add_argument('--engine',choices=['tcp','tcpmux','quic','kcp','cam'],required=True);ap.add_argument('--isolated-netns',action='store_true',required=True);ap.add_argument('--cases',nargs='+',default=[p['name'] for p in PROFILES]);ap.add_argument('--diagnostic',action='store_true');a=ap.parse_args()
    verify_namespace();before=cgroup_sample();print('CGROUP_BEFORE',json.dumps(before),flush=True)
    if not before['memory.max'].isdigit() or int(before['memory.max'])>1073741824:raise SystemExit('requires 1 GiB cgroup memory limit')
    profiles=[p for p in PROFILES if p['name'] in a.cases];rows=[]
    if a.diagnostic:rows=run_diagnostics(a.engine,a.binroot.resolve())
    else:
        for build in ('base','new'):rows+=run(build,a.engine,profiles,a.binroot.resolve())
    after=cgroup_sample();print('CGROUP_AFTER',json.dumps(after),flush=True)
    events=lambda v:dict(line.split() for line in v['memory.events'].splitlines())
    if int(events(after).get('oom_kill','0'))>int(events(before).get('oom_kill','0')):raise SystemExit('cgroup OOM kill observed')
    # Severe-condition stalling is a measured outcome, not automatically a code failure.
    # A byte mismatch raises immediately. Never approve incomplete delivery silently.
    if any(r.get('setup_failed') or r['segments_ok']!=r['segments_expected'] for r in rows):raise SystemExit('incomplete media segments: inspect comparative results')
    if any(r['profile'] in ('healthy','clean','stable50') and (r['stall_events'] or r['retry_events']) for r in rows):raise SystemExit('healthy-path quality failure: inspect results')
