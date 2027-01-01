//go:build linux

package manage

import (
 "context"
 "crypto/tls"
 "crypto/x509"
 "fmt"
 "io"
 "net"
 "os"
 "path/filepath"
 "sync/atomic"
 "testing"
 "time"

 "github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/tunnel/standby"
)

// Both modes complete a genuine TLS handshake. In the stalled mode the
// fixture consumes application bytes but sends no response. No engine,
// network settings or client credentials are changed during this test.
func startStandbyPayloadFixture(t *testing.T, cert, key string, stalled *atomic.Bool) (string, *tls.Config) {
 t.Helper()
 pair, err := tls.LoadX509KeyPair(cert, key)
 if err != nil { t.Fatal(err) }
 ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12})
 if err != nil { t.Fatal(err) }
 t.Cleanup(func(){ _ = ln.Close() })
 go func(){
  for {
   c, err := ln.Accept()
   if err != nil { return }
   go func(c net.Conn){
    defer c.Close()
    _ = c.SetDeadline(time.Now().Add(30*time.Second))
    buf := make([]byte, 32<<10)
    for {
     n, err := c.Read(buf)
     if n > 0 && !stalled.Load() {
      if m, werr := c.Write(buf[:n]); werr != nil || m != n { return }
     }
     if err != nil { return }
    }
   }(c)
  }
 }()
 pem, err := os.ReadFile(cert)
 if err != nil { t.Fatal(err) }
 roots := x509.NewCertPool()
 if !roots.AppendCertsFromPEM(pem) { t.Fatal("invalid fixture certificate") }
 return ln.Addr().String(), &tls.Config{RootCAs: roots, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}
}

func awaitStandbyPayloadReady(t *testing.T, l *wssStandbyLab, r standby.Route) {
 t.Helper()
 end := time.Now().Add(25*time.Second)
 for time.Now().Before(end) {
  ctx, cancel := context.WithTimeout(context.Background(), time.Second)
  h := l.probe(ctx,r)
  cancel()
  if h == standby.Healthy { return }
  time.Sleep(150*time.Millisecond)
 }
 t.Fatalf("route %d failed to become application-ready",r)
}

// This deliberately uses the *same* forwarded TLS application endpoint for
// health and workload, not a separate healthy probe port.
func TestWSSStandbyPayloadHealth(t *testing.T) {
 if os.Getenv("SOBER_WSS_STANDBY_LAB") != "isolated" { t.Skip("disposable netns only") }
 ifaces, err := net.Interfaces()
 if err != nil || len(ifaces)!=1 || ifaces[0].Name!="lo" { t.Fatal("requires loopback-only netns") }
 bin := os.Getenv("BACKPACK_CURRENT_BINARY")
 preset := os.Getenv("SOBER_STANDBY_PRESET")
 if bin=="" || (preset!=PresetBalance && preset!=PresetTurbo) { t.Fatal("invalid lab configuration") }
 cert,key := testCertPair(t)
 l := &wssStandbyLab{}
 var stalled [3]atomic.Bool
 used:=map[int]bool{}
 port:=func() int {
  for {
   p:=freeTestPort(t)
   if !used[p] { used[p]=true; return p }
  }
 }
 for _,r:=range []standby.Route{standby.Primary,standby.Backup} {
  backend, clientTLS := startStandbyPayloadFixture(t,cert,key,&stalled[r])
  l.tlsConfig = clientTLS
  outer, entry := port(),port()
  dir:=t.TempDir()
  s:=TunnelSpec{Role:"server",Transport:"wss",Name:fmt.Sprintf("payload-lab-%d",r),
   BindAddr:fmt.Sprintf("127.0.0.1:%d",outer),Token:randomToken(64),
   Ports:[]string{fmt.Sprintf("%d=%s",entry,backend)},TLSCert:cert,TLSKey:key}
  ApplyPreset(&s,preset)
  s.SkipOptz=true
  link,err:=DecodeShareLink(pendingReverseLink(s,"127.0.0.1",linkExtras{}))
  if err!=nil { t.Fatal(err) }
  peer,err:=kharejFromLink(link,LinkApplyOptions{Name:fmt.Sprintf("payload-peer-%d",r)})
  if err!=nil { t.Fatal(err) }
  peer.SkipOptz=true
  sf,cf:=filepath.Join(dir,"server.toml"),filepath.Join(dir,"client.toml")
  writeTestFile(t,sf,s.Render())
  writeTestFile(t,cf,peer.Render())
  startTestEngine(t,bin,sf,filepath.Join(dir,"server.log"))
  time.Sleep(300*time.Millisecond)
  startTestEngine(t,bin,cf,filepath.Join(dir,"client.log"))
  l.target[r]=fmt.Sprintf("127.0.0.1:%d",entry)
  l.health[r]=l.target[r]
  awaitStandbyPayloadReady(t,l,r)
 }
 cfg:=standby.Config{FailoverDelay:2*time.Second,FailbackDelay:4*time.Second,MaxSampleGap:3*time.Second,DrainTimeout:5*time.Second,StartTimeout:5*time.Second}
 ctx,cancel:=context.WithTimeout(context.Background(),cfg.StartTimeout)
 l.owner,err=standby.NewTCPServiceOwner(ctx,"127.0.0.1:0",l.target[standby.Primary],l.target[standby.Backup],512,2*time.Second,l.probe)
 cancel()
 if err!=nil { t.Fatal(err) }
 t.Cleanup(func(){
  ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second)
  defer cancel()
  if err:=l.owner.Close(ctx);err!=nil {t.Error(err)}
 })
 ctx,cancel=context.WithTimeout(context.Background(),cfg.StartTimeout)
 err=l.owner.Start(ctx,standby.Primary)
 cancel()
 if err!=nil {t.Fatal(err)}
 controller,err:=standby.New(cfg,standby.Primary,l.owner)
 if err!=nil {t.Fatal(err)}
 entry:=l.owner.Addr()
 dialTLS:=func(addr string)(net.Conn,error){
  ctx,cancel:=context.WithTimeout(context.Background(),8*time.Second)
  defer cancel()
  raw,err:=(&net.Dialer{}).DialContext(ctx,"tcp",addr)
  if err!=nil{return nil,err}
  c:=tls.Client(raw,l.tlsConfig)
  if err:=c.HandshakeContext(ctx);err!=nil{_ = raw.Close();return nil,err}
  return c,nil
 }
 load:=func(label string) {
  standbyLoadWithDial(t,label,128,func()(net.Conn,error){return dialTLS(entry)})
 }
 load("payload-primary-before")
 if l.owner.Snapshot().Accepted[standby.Backup]!=0 {t.Fatal("backup received application admissions before failure")}
 for cycle:=0;cycle<2;cycle++ {
  stalled[standby.Primary].Store(true)
  // Prove that a TCP/TLS-only check would incorrectly declare health.
  c,err:=dialTLS(l.target[standby.Primary])
  if err!=nil {t.Fatalf("expected working TLS handshake: %v",err)}
  _ = c.SetDeadline(time.Now().Add(900*time.Millisecond))
  if _,err=c.Write([]byte("payload-must-not-return"));err!=nil {c.Close();t.Fatal(err)}
  var got [1]byte
  _,err=c.Read(got[:])
  c.Close()
  ne,ok:=err.(net.Error)
  if !ok || !ne.Timeout() {t.Fatalf("expected payload timeout after successful TLS: %v",err)}
  t.Logf("STANDBY_PAYLOAD_STALL cycle=%d tcp_tls_ok=true payload_timeout=true",cycle)
  delay:=cfg.FailoverDelay
  if cycle==0 {
   // Both application endpoints fail: no route is promoted even after
   // the primary failure timer has elapsed.
   stalled[standby.Backup].Store(true)
   began:=time.Now()
   for time.Since(began)<cfg.FailoverDelay+time.Second {
    o:=l.observe()
    if o.Primary!=standby.Unhealthy || o.Backup!=standby.Unhealthy {t.Fatalf("unexpected health: %+v",o)}
    st,err:=controller.Step(context.Background(),o)
    if err!=nil || st.Active!=standby.Primary {t.Fatalf("unhealthy alternate promoted: %+v %v",st,err)}
   }
   stalled[standby.Backup].Store(false)
   // The primary has already failed continuously for the full delay.
   // A fresh successful backup probe may now activate immediately.
   delay=0
  }
  awaitLabRoute(t,controller,l,standby.Backup,delay)
  primaryCount:=l.owner.Snapshot().Accepted[standby.Primary]
  load(fmt.Sprintf("payload-backup-%d",cycle))
  if l.owner.Snapshot().Accepted[standby.Primary]!=primaryCount {t.Fatal("inactive primary received application admissions")}
  stalled[standby.Primary].Store(false)
  awaitLabRoute(t,controller,l,standby.Primary,cfg.FailbackDelay)
  backupCount:=l.owner.Snapshot().Accepted[standby.Backup]
  load(fmt.Sprintf("payload-primary-after-%d",cycle))
  if l.owner.Snapshot().Accepted[standby.Backup]!=backupCount || l.owner.Addr()!=entry {t.Fatal("unexpected admission or service port change")}
 }
 ctx,cancel=context.WithTimeout(context.Background(),cfg.DrainTimeout)
 err=l.owner.Stop(ctx,standby.Primary)
 cancel()
 if err!=nil {t.Fatal(err)}
 ctx,cancel=context.WithTimeout(context.Background(),cfg.DrainTimeout)
 err=l.owner.Close(ctx)
 cancel()
 if err!=nil {t.Fatal(err)}
 ln,err:=net.Listen("tcp",entry)
 if err!=nil {t.Fatalf("service socket leaked: %v",err)}
 _=ln.Close()
 t.Logf("STANDBY_PAYLOAD_LIFECYCLE_OK cycles=2 primary_accepts=%d backup_accepts=%d",l.owner.Snapshot().Accepted[standby.Primary],l.owner.Snapshot().Accepted[standby.Backup])
}
