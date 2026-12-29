//go:build linux

package manage

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"sync"
	"testing"
	"time"
)

// Authenticated local TLS echo behind a separate forwarded port. The client
// trusts only the disposable fixture certificate, never skips verification.
func startMatchedTLSEcho(t *testing.T, cert, key string) (string, *tls.Config) {
	t.Helper()
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil { t.Fatal(err) }
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12,
	})
	if err != nil { t.Fatal(err) }
	t.Cleanup(func(){ l.Close() })
	go func(){
		for {
			c, err := l.Accept()
			if err != nil { return }
			go func(){ defer c.Close(); _ = c.SetDeadline(time.Now().Add(15*time.Second)); _,_ = io.Copy(c,c) }()
		}
	}()
	pem, err := os.ReadFile(cert)
	if err != nil { t.Fatal(err) }
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) { t.Fatal("invalid fixture certificate") }
	return l.Addr().String(), &tls.Config{RootCAs: roots, ServerName:"127.0.0.1", MinVersion:tls.VersionTLS12}
}

// Fresh app TLS handshake and payload timing; a successful existing stream
// does not prove a new connection will fit a short latency-probe deadline.
func matchedTLSBurst(t *testing.T, target, label string, cfg *tls.Config) {
	t.Helper()
	const workers = 64
	type sample struct { handshake, echo time.Duration; err error; established bool }
	results:=make(chan sample, workers)
	var ready sync.WaitGroup
	ready.Add(workers)
	gate:=make(chan struct{})
	for i:=0;i<workers;i++ {
		go func(i int){
			var s sample
			defer func(){ results<-s }()
			ready.Done(); <-gate
			start:=time.Now()
			ctx,cancel:=context.WithTimeout(context.Background(),8*time.Second)
			defer cancel()
			raw,err:=(&net.Dialer{}).DialContext(ctx,"tcp",target)
			if err!=nil { s.err=err;return }
			defer raw.Close()
			c:=tls.Client(raw,cfg)
			if err=c.HandshakeContext(ctx);err!=nil { s.err=err;return }
			s.established=true
			s.handshake=time.Since(start)
			payload:=[]byte(fmt.Sprintf("matched-tls-%d",i))
			_ = c.SetDeadline(time.Now().Add(8*time.Second))
			tick:=time.Now()
			if _,err=c.Write(payload);err!=nil { s.err=err;return }
			got:=make([]byte,len(payload))
			if _,err=io.ReadFull(c,got);err!=nil {s.err=err;return}
			if !bytes.Equal(got,payload){s.err=fmt.Errorf("TLS echo mismatch");return}
			s.echo=time.Since(tick)
		}(i)
	}
	ready.Wait();close(gate)
	var handshakes, echoes []time.Duration
	bad,slow:=0,0
	for i:=0;i<workers;i++ {
		s:=<-results
		if s.established { handshakes=append(handshakes,s.handshake);if s.handshake>3*time.Second{slow++} }
		if s.err!=nil { bad++; if bad<=5 {t.Logf("MATCHED_TLS_ERROR established=%t err=%v",s.established,s.err)} } else {echoes=append(echoes,s.echo)}
	}
	p95:=func(values []time.Duration)float64{
		if len(values)==0 {return -1}
		sort.Slice(values,func(i,j int)bool{return values[i]<values[j]})
		return float64(values[int(.95*float64(len(values)-1))].Microseconds())/1000
	}
	t.Logf("MATCHED_TLS label=%s workers=%d handshakes_ok=%d echo_ok=%d errors=%d handshakes_over_3s=%d handshake_p95_ms=%.2f echo_p95_ms=%.2f",
		label,workers,len(handshakes),len(echoes),bad,slow,p95(handshakes),p95(echoes))
	if bad!=0 {t.Errorf("%s matched application TLS errors: %d",label,bad)}
}
