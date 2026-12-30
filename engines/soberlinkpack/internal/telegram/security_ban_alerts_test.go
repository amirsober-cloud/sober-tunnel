package telegram

import(
	"strings"
	"testing"
	"time"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/securityview"
)
func TestSecurityBanWatchCadenceResetAndCooldown(t *testing.T){
	var w securityBanWatch
	now:=time.Unix(10000,0)
	count,calls:=100,0
	available:=true
	read:=func()securityview.JailSnapshot{
		calls++
		n:=count
		return securityview.JailSnapshot{Available:available,Jails:[]securityview.Jail{{Name:"sshd",State:"available",TotalBanned:&n,Addresses:[]string{"192.0.2.1"}}}}
	}
	if len(w.sample(now,read,"en"))!=0{t.Fatal("old bans announced")}
	count=120
	for i:=1;i<300;i++{if len(w.sample(now.Add(time.Duration(i)*time.Second),read,"en"))!=0{t.Fatal("polled too soon")}}
	if calls!=1{t.Fatal("unexpected extra commands",calls)}
	a:=w.sample(now.Add(5*time.Minute),read,"en")
	if len(a)!=1||!strings.Contains(a[0],"20")||strings.Contains(a[0],"192.0.2.1"){t.Fatal("wrong aggregate",a)}
	count=140
	if len(w.sample(now.Add(10*time.Minute),read,"en"))!=0{t.Fatal("cooldown ignored")}
	count=1
	if len(w.sample(now.Add(15*time.Minute),read,"en"))!=0{t.Fatal("counter reset announced")}
	available=false
	if len(w.sample(now.Add(20*time.Minute),read,"en"))!=0{t.Fatal("unknown state announced")}
	available=true;count=1000
	if len(w.sample(now.Add(25*time.Minute),read,"en"))!=0{t.Fatal("unavailable gap turned into new bans")}
	count=1010
	if len(w.sample(now.Add(35*time.Minute),read,"fa"))!=1{t.Fatal("next real increase missing")}
	if DefaultAlerts().SecurityBans{t.Fatal("new periodic monitoring must be opt-in")}
}
