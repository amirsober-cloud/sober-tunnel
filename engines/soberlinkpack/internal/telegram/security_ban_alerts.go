package telegram

import(
	"fmt"
	"time"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/securityview"
)

const securityBanCheckEvery=5*time.Minute
const securityBanCooldown=30*time.Minute
const securityBanThreshold=10

// Optional, count-only notifications. No new processes when the setting is
// off; when enabled, reuse the jail reader cache within the monitor process and don't read journal logs.
// A service restart, unavailable sample or downward counter reset seeds a new
// baseline: old bans aren't described as new attacks.
type securityBanWatch struct{
	nextCheck time.Time
	lastSent time.Time
	last map[string]int
}
func (w *securityBanWatch) sample(now time.Time,read func()securityview.JailSnapshot,lang string)[]string{
	if now.Before(w.nextCheck){return nil}
	w.nextCheck=now.Add(securityBanCheckEvery)
	s:=read()
	if !s.Available{
		w.last=nil
		return nil
	}
	next:=map[string]int{}
	var delta int64
	for _,j:=range s.Jails{
		if j.State!="available"||j.TotalBanned==nil{continue}
		n:=*j.TotalBanned
		next[j.Name]=n
		if old,ok:=w.last[j.Name];ok&&n>=old{delta+=int64(n-old)}
	}
	w.last=next
	if delta<securityBanThreshold||(!w.lastSent.IsZero()&&now.Sub(w.lastSent)<securityBanCooldown){return nil}
	w.lastSent=now
	return []string{fmt.Sprintf(tr(lang,"🛡 Fail2Ban: observed %d additional bans across monitored jails since the previous sample. See Security Monitor for details."),delta)}
}
