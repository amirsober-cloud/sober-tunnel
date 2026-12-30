package manage

import(
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/securityview"
)

func TestSecurityMonitorSharesConcurrentReads(t *testing.T){
	var journals,jails atomic.Int32
	reader:=newSecuritySnapshotReader(func()securityview.Report{
		journals.Add(1);time.Sleep(10*time.Millisecond)
		return securityview.Report{Checked:"fixture",JournalOK:true,Recent:[]securityview.Row{{IP:"192.0.2.34"}}}
	},func()securityview.JailSnapshot{
		jails.Add(1);time.Sleep(10*time.Millisecond)
		return securityview.JailSnapshot{Available:true,Jails:[]securityview.Jail{{Name:"sshd",Addresses:[]string{"192.0.2.34"}}}}
	})
	// Optional notification path does not run journalctl.
	if !reader.jailSnapshot().Available||journals.Load()!=0||jails.Load()!=1{t.Fatal("jail-only path read journal")}
	reader.jails.Forget()
	var wg sync.WaitGroup
	for i:=0;i<64;i++{
		wg.Add(1)
		go func(i int){
			defer wg.Done()
			if i%2==0{_ = reader.jailSnapshot();return}
			r:=reader.report()
			masked:=r.Masked()
			if !r.Fail2BanOK||r.Recent[0].IP!="192.0.2.34"||masked.Recent[0].IP!="192.0.2.0/24"{t.Error("wrong snapshot")}
		}(i)
	}
	wg.Wait()
	if journals.Load()!=1||jails.Load()!=2{t.Fatalf("64 concurrent requests launched journal=%d jail=%d (including one initial jail-only read)",journals.Load(),jails.Load())}
	_ = reader.report()
	if journals.Load()!=1||jails.Load()!=2{t.Fatal("warm reads launched commands")}
}
