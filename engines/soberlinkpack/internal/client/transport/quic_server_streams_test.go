package transport

import (
	"net"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/utils"
)

func TestQUICServerStreamProof(t *testing.T) {
	for _, tc := range []struct {
		name, proof string
		signal byte
		ok bool
	}{
		{"bound","expected-proof",utils.SG_TCP,true},
		{"wrong","other-proof",utils.SG_TCP,false},
		{"wrong-signal","expected-proof",utils.SG_Chan,false},
		{"empty","",utils.SG_TCP,false},
	} {
		t.Run(tc.name,func(t *testing.T){
			a,b:=net.Pipe()
			defer a.Close()
			defer b.Close()
			_ = b.SetWriteDeadline(time.Now().Add(time.Second))
			done:=make(chan struct{})
			go func(){
				defer close(done)
				if utils.SendBinaryTransportString(b,tc.proof,tc.signal)==nil && tc.ok {
					_ = utils.SendBinaryString(b,"127.0.0.1:443")
				}
			}()
			target,err:=readQUICServerTarget(a,"expected-proof")
			if (err==nil)!=tc.ok || (tc.ok && target!="127.0.0.1:443") {
				t.Fatalf("target %q, err %v",target,err)
			}
			<-done
		})
	}
}
