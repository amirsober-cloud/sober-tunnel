package standby

import (
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func ownerEcho(t *testing.T, tag byte, halfClose bool) string {
	t.Helper()
	ln,err:=net.Listen("tcp","127.0.0.1:0")
	if err!=nil { t.Fatal(err) }
	done:=make(chan struct{})
	go func(){
		defer close(done)
		var wg sync.WaitGroup
		defer wg.Wait()
		for {
			c,err:=ln.Accept()
			if err!=nil { return }
			wg.Add(1)
			go func(){
				defer wg.Done()
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(4*time.Second))
				_,_ = c.Write([]byte{tag})
				if !halfClose { _,_=io.Copy(c,c); return }
				data,err:=io.ReadAll(c)
				if err==nil { _,_=c.Write(append([]byte("reply:"),data...)) }
			}()
		}
	}()
	t.Cleanup(func(){_ = ln.Close(); <-done})
	return ln.Addr().String()
}

func ownerTestNew(t *testing.T, primary,backup string, health func(context.Context,Route)Health)*TCPServiceOwner{
	t.Helper()
	o,err:=NewTCPServiceOwner(context.Background(),"127.0.0.1:0",primary,backup,256,time.Second,health)
	if err!=nil { t.Fatal(err) }
	t.Cleanup(func(){ctx,cancel:=context.WithTimeout(context.Background(),2*time.Second);defer cancel();if err:=o.Close(ctx);err!=nil {t.Error(err)}})
	return o
}

func ownerConnect(addr string,tag byte)(*net.TCPConn,error) {
	raw,err:=net.DialTimeout("tcp",addr,time.Second)
	if err!=nil {return nil,err}
	c:=raw.(*net.TCPConn)
	_ = c.SetDeadline(time.Now().Add(2*time.Second))
	var b [1]byte
	if _,err:=io.ReadFull(c,b[:]);err!=nil||b[0]!=tag {c.Close();return nil,fmt.Errorf("unexpected tag: %q, %v",b,err)}
	return c,nil
}

func ownerExchange(c net.Conn,payload string) error {
	if _,err:=io.WriteString(c,payload);err!=nil{return err}
	buf:=make([]byte,len(payload))
	if _,err:=io.ReadFull(c,buf);err!=nil{return err}
	if string(buf)!=payload{return fmt.Errorf("incorrect payload")}
	return nil
}

func ownerWait(t *testing.T,o *TCPServiceOwner,predicate func(OwnerSnapshot)bool){
	t.Helper()
	deadline:=time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if predicate(o.Snapshot()){ return }
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("unexpected owner snapshot: %+v",o.Snapshot())
}

func TestTCPServiceOwnerExclusiveDrainAndRelease(t *testing.T){
	p,b:=ownerEcho(t,'P',false),ownerEcho(t,'B',false)
	o:=ownerTestNew(t,p,b,func(context.Context,Route)Health{return Healthy})
	ctx:=context.Background()
	if err:=o.Start(ctx,Primary);err!=nil{t.Fatal(err)}
	addr:=o.Addr()
	for cycle:=0;cycle<2;cycle++{
		for _,route:=range []Route{Primary,Backup}{
			old:=route
			next:=Backup
			tag:='P'
			if old==Backup{ next=Primary;tag='B' }
			var wg sync.WaitGroup
			for i:=0;i<32;i++ {
				wg.Add(1)
				go func(i int){
					defer wg.Done()
					c,err:=ownerConnect(addr,byte(tag))
					if err!=nil{t.Error(err);return}
					defer c.Close()
					if err:=ownerExchange(c,fmt.Sprintf("payload:%d",i));err!=nil {t.Error(err)}
				}(i)
			}
			wg.Wait()
			held,err:=ownerConnect(addr,byte(tag))
			if err!=nil{t.Fatal(err)}
			stop:=make(chan error,1)
			go func(){c,cancel:=context.WithTimeout(ctx,2*time.Second);defer cancel();stop<-o.Stop(c,old)}()
			ownerWait(t,o,func(s OwnerSnapshot)bool{return s.Active==None})
			before:=o.Snapshot().Accepted
			if err:=o.Start(ctx,next);err==nil{t.Fatal("replacement admitted while previous sessions draining")}
			// A second bind fails even while no route admits new traffic.
			if ln,err:=net.Listen("tcp",addr);err==nil{ln.Close();t.Fatal("owner released service socket prematurely")}
			if err:=ownerExchange(held,"complete-during-drain");err!=nil{held.Close();t.Fatal(err)}
			_ = held.Close()
			if err:=<-stop;err!=nil{t.Fatal(err)}
			// Connections during the gap must get no upstream application
			// admission. The stable listener rejects them instead of rebind.
			c,err:=net.DialTimeout("tcp",addr,time.Second)
			if err!=nil{t.Fatal(err)}
			_ = c.SetReadDeadline(time.Now().Add(time.Second))
			var one [1]byte
			if n,err:=c.Read(one[:]);n!=0||err==nil{c.Close();t.Fatal("inactive route accepted traffic")}
			_ = c.Close()
			if o.Snapshot().Accepted!=before{t.Fatal("an inactive route received an admission")}
			if err:=o.Start(ctx,next);err!=nil{t.Fatal(err)}
			if o.Addr()!=addr{t.Fatal("service port changed")}
		}
	}
	if err:=o.Stop(ctx,Primary);err!=nil{t.Fatal(err)}
	if err:=o.Close(ctx);err!=nil{t.Fatal(err)}
	ln,err:=net.Listen("tcp",addr)
	if err!=nil{t.Fatal("service port not released",err)}
	ln.Close()
	s:=o.Snapshot()
	if !s.Closed||s.Sessions!=0||s.Accepted[Primary]!=66||s.Accepted[Backup]!=66{t.Fatalf("incorrect final accounting: %+v",s)}
}

func TestTCPServiceOwnerHalfClose(t *testing.T){
	p,b:=ownerEcho(t,'P',true),ownerEcho(t,'B',true)
	o:=ownerTestNew(t,p,b,func(context.Context,Route)Health{return Healthy})
	if err:=o.Start(context.Background(),Primary);err!=nil{t.Fatal(err)}
	c,err:=ownerConnect(o.Addr(),'P')
	if err!=nil{t.Fatal(err)}
	defer c.Close()
	payload:=strings.Repeat("x",32<<10)
	if _,err=io.WriteString(c,payload);err!=nil{t.Fatal(err)}
	if err=c.CloseWrite();err!=nil{t.Fatal(err)}
	got,err:=io.ReadAll(c)
	if err!=nil||string(got)!="reply:"+payload {t.Fatalf("half-close truncated response: %d bytes, %v",len(got),err)}
}

func TestTCPServiceOwnerTimeoutFaultsWithoutReplacement(t *testing.T){
	p,b:=ownerEcho(t,'P',false),ownerEcho(t,'B',false)
	o:=ownerTestNew(t,p,b,func(context.Context,Route)Health{return Healthy})
	if err:=o.Start(context.Background(),Primary);err!=nil{t.Fatal(err)}
	held,err:=ownerConnect(o.Addr(),'P')
	if err!=nil{t.Fatal(err)}
	defer held.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),50*time.Millisecond)
	defer cancel()
	if err:=o.Stop(ctx,Primary);err==nil{t.Fatal("stop incorrectly claimed drain")}
	if s:=o.Snapshot();!s.Faulted||s.Active!=None{t.Fatalf("unsafe state: %+v",s)}
	if err:=o.Start(context.Background(),Backup);err==nil{t.Fatal("started through uncertain cleanup")}
	ownerWait(t,o,func(s OwnerSnapshot)bool{return s.Sessions==0})
	addr:=o.Addr()
	if err:=o.Close(context.Background());err!=nil{t.Fatal(err)}
	ln,err:=net.Listen("tcp",addr)
	if err!=nil{t.Fatal("socket leaked",err)}
	ln.Close()
}

func TestTCPServiceOwnerProbeAndConcurrentStart(t *testing.T){
	p,b:=ownerEcho(t,'P',false),ownerEcho(t,'B',false)
	block,entered:=make(chan struct{}),make(chan struct{})
	o:=ownerTestNew(t,p,b,func(ctx context.Context,r Route)Health{
		if r==Backup{return Unhealthy}
		close(entered)
		select{case <-block:return Healthy;case <-ctx.Done():return Unknown}
	})
	if err:=o.Start(context.Background(),Backup);err==nil{t.Fatal("unhealthy path admitted")}
	ctx,cancel:=context.WithTimeout(context.Background(),2*time.Second)
	defer cancel()
	started:=make(chan error,1)
	go func(){started<-o.Start(ctx,Primary)}()
	<-entered
	if err:=o.Start(context.Background(),Backup);err==nil{t.Fatal("concurrent start admitted")}
	close(block)
	if err:=<-started;err!=nil{t.Fatal(err)}
	if o.Snapshot().Active!=Primary{t.Fatal("wrong owner")}
}

func TestTCPServiceOwnerRejectsUnqualifiedTargets(t *testing.T){
	for _,tc:=range []struct{bind,p,b string}{
		{"0.0.0.0:0","127.0.0.1:1234","127.0.0.1:1235"},
		{"127.0.0.1:0","192.0.2.1:1234","127.0.0.1:1235"},
		{"127.0.0.1:0","localhost:1234","127.0.0.1:1235"},
		{"127.0.0.1:0","127.0.0.1:1234","127.0.0.1:1234"},
		{"127.0.0.1:0","[::1]:1234","[0:0:0:0:0:0:0:1]:1234"},
		{"127.0.0.1:0","127.0.0.1:1234","[::ffff:127.0.0.1]:1234"},
	}{
		o,err:=NewTCPServiceOwner(context.Background(),tc.bind,tc.p,tc.b,16,time.Second,func(context.Context,Route)Health{return Healthy})
		if err==nil{o.Close(context.Background());t.Fatalf("unqualified owner: %+v",tc)}
	}
}
