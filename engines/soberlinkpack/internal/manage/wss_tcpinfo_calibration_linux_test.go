//go:build linux

package manage

import (
    "net"
    "os"
    "os/exec"
    "regexp"
    "strconv"
    "strings"
    "testing"
    "time"

    "golang.org/x/sys/unix"
)

func labHandshakeTCPInfo(conn *net.TCPConn) (*unix.TCPInfo,error) {
    raw,err := conn.SyscallConn()
    if err != nil {return nil,err}
    var info *unix.TCPInfo
    var getErr error
    if err=raw.Control(func(fd uintptr){info,getErr=unix.GetsockoptTCPInfo(int(fd),unix.IPPROTO_TCP,unix.TCP_INFO)});err!=nil{return nil,err}
    return info,getErr
}

// This tests the observable counter on the runner kernel, rather than
// assuming how Linux accounts for initial SYN/SYN-ACK retransmissions.
// Each case has a new listener in a root-owned, loopback-only namespace;
// the rule applies to one local test port and is removed immediately.
func TestWSSHandshakeCounterCalibration(t *testing.T) {
    if os.Getenv("SOBER_MATCHED_LOAD") != "isolated" {t.Skip("disposable netns only")}
    ifaces,err:=net.Interfaces()
    if err!=nil || len(ifaces)!=1 || ifaces[0].Name!="lo" {t.Fatal("requires loopback-only netns")}
    for _,mode:=range []string{"clean","first-syn-loss","first-synack-loss"} {
        t.Run(mode,func(t *testing.T){
            ln,err:=net.ListenTCP("tcp4",&net.TCPAddr{IP:net.IPv4(127,0,0,1)})
            if err!=nil {t.Fatal(err)}
            defer ln.Close()
            port:=strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
            tag:="sober-lab-"+mode
            var rule []string
            if mode != "clean" {
                rule=[]string{"-o","lo","-p","tcp"}
                if mode=="first-syn-loss" {
                    rule=append(rule,"--dport",port,"--tcp-flags","SYN,ACK","SYN")
                } else {
                    rule=append(rule,"--sport",port,"--tcp-flags","SYN,ACK","SYN,ACK")
                }
                rule=append(rule,"-m","limit","--limit","1/day","--limit-burst","1","-m","comment","--comment",tag,"-j","DROP")
                args:=append([]string{"-A","OUTPUT"},rule...)
                if out,e:=exec.Command("iptables",args...).CombinedOutput();e!=nil{t.Fatalf("install lab rule: %v %s",e,out)}
                defer func(){
                    args:=append([]string{"-D","OUTPUT"},rule...)
                    if out,e:=exec.Command("iptables",args...).CombinedOutput();e!=nil{t.Errorf("remove lab rule: %v %s",e,out)}
                }()
            }
            began:=time.Now()
            raw,err:=net.DialTimeout("tcp4",ln.Addr().String(),5*time.Second)
            elapsed:=time.Since(began)
            if err!=nil {t.Fatal(err)}
            defer raw.Close()
            ci,err:=labHandshakeTCPInfo(raw.(*net.TCPConn))
            if err!=nil {t.Fatal(err)}
            _=ln.SetDeadline(time.Now().Add(5*time.Second))
            srv,err:=ln.AcceptTCP()
            if err!=nil {t.Fatal(err)}
            defer srv.Close()
            si,err:=labHandshakeTCPInfo(srv)
            if err!=nil {t.Fatal(err)}
            dropped:=0
            if mode!="clean" {
                out,e:=exec.Command("iptables-save","-c","-t","filter").CombinedOutput()
                if e!=nil {t.Fatalf("counter read: %v %s",e,out)}
                for _,line:=range strings.Split(string(out),"\n"){
                    if !strings.Contains(line,tag){continue}
                    m:=regexp.MustCompile(`^\[([0-9]+):[0-9]+\]`).FindStringSubmatch(line)
                    if len(m)==2 {dropped,_=strconv.Atoi(m[1])}
                }
            }
            t.Logf("HANDSHAKE_CALIBRATION mode=%s elapsed_ms=%.3f dropped=%d client_retrans=%d server_retrans=%d client_rto_us=%d server_rto_us=%d",mode,float64(elapsed)/float64(time.Millisecond),dropped,ci.Total_retrans,si.Total_retrans,ci.Rto,si.Rto)
            if mode=="clean" {
                if ci.Total_retrans!=0 || si.Total_retrans!=0 {t.Fatal("unexpected clean-path retransmission")}
            } else {
                if dropped!=1 || elapsed<800*time.Millisecond {t.Fatal("one initial packet drop was not demonstrated")}
                if mode=="first-syn-loss" && ci.Total_retrans==0 {t.Fatal("client counter did not observe SYN retransmission")}
                // SYN-ACK retry accounting differs by kernel. Record it
                // without claiming a positive client count is mandatory.
                if mode=="first-synack-loss" && ci.Total_retrans+si.Total_retrans==0 {
                    t.Log("HANDSHAKE_CALIBRATION_LIMITATION SYN-ACK loss recovered but neither exported socket counter reported it")
                }
            }
        })
    }
}

