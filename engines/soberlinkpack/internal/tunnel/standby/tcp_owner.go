package standby

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"
)

// TCPServiceOwner exclusively owns one loopback service socket for the entire
// lifecycle. The two routes have different private loopback targets. An
// operator-supplied authenticated health probe is required before admission.
// No production tunnel creates an owner yet. This is a TCP-only prerequisite;
// it performs no control-plane, systemd, firewall or remote peer changes.
type TCPServiceOwner struct {
	mu sync.Mutex
	ln *net.TCPListener
	target [3]string
	probe func(context.Context, Route) Health
	dialTimeout time.Duration
	maxSessions int
	active Route
	closed, faulted, transitioning bool
	sessions map[*ownedTCP]struct{}
	drained chan struct{}
	acceptDone chan struct{}
	accepted [3]uint64
}

type OwnerSnapshot struct {
	Active Route
	Closed, Faulted bool
	Sessions int
	Accepted [3]uint64
}

type ownedTCP struct {
	mu sync.Mutex
	ctx context.Context
	cancel context.CancelFunc
	client *net.TCPConn
	peer *net.TCPConn
}

func loopbackAddr(addr string, allowZero bool) bool {
	ap, err := netip.ParseAddrPort(addr)
	return err == nil && ap.Addr().Zone() == "" && ap.Addr().Unmap().IsLoopback() && (allowZero || ap.Port() != 0)
}

// NewTCPServiceOwner binds exactly one socket. It starts with no admitted
// route, and rejects public binds, public/identical targets and a missing
// health probe. Explicit finite bounds are part of the call contract.
func NewTCPServiceOwner(ctx context.Context, bind, primary, backup string, maxSessions int, dialTimeout time.Duration, probe func(context.Context, Route) Health) (*TCPServiceOwner, error) {
	if !loopbackAddr(bind,true) || !loopbackAddr(primary,false) || !loopbackAddr(backup,false) ||
		primary == backup || maxSessions < 1 || maxSessions > 65536 || dialTimeout <= 0 ||
		dialTimeout > time.Minute || probe == nil {
		return nil, fmt.Errorf("invalid loopback standby owner configuration")
	}
	ln,err := (&net.ListenConfig{}).Listen(ctx,"tcp",bind)
	if err != nil { return nil,err }
	addr := ln.Addr().String()
	canonical := func(text string) netip.AddrPort {
		ap,_:=netip.ParseAddrPort(text)
		return netip.AddrPortFrom(ap.Addr().Unmap(),ap.Port())
	}
	a,p,b := canonical(addr),canonical(primary),canonical(backup)
	// Compare canonical address/port, including IPv4-mapped IPv6 aliases.
	if a == p || a == b || p == b {
		_ = ln.Close()
		return nil,fmt.Errorf("standby targets must be distinct from the owner")
	}
	o := &TCPServiceOwner{ln:ln.(*net.TCPListener),target:[3]string{"",primary,backup},probe:probe,
		dialTimeout:dialTimeout,maxSessions:maxSessions,sessions:make(map[*ownedTCP]struct{}),
		acceptDone:make(chan struct{}),drained:make(chan struct{})}
	close(o.drained)
	go o.accept()
	return o,nil
}

func (o *TCPServiceOwner) Addr() string { return o.ln.Addr().String() }

func (o *TCPServiceOwner) Snapshot() OwnerSnapshot {
	o.mu.Lock()
	defer o.mu.Unlock()
	return OwnerSnapshot{Active:o.active, Closed:o.closed, Faulted:o.faulted,Sessions:len(o.sessions),Accepted:o.accepted}
}

func (o *TCPServiceOwner) accept() {
	defer close(o.acceptDone)
	for {
		c,err := o.ln.AcceptTCP()
		if err != nil {
			o.mu.Lock()
			closed:=o.closed
			o.mu.Unlock()
			if !closed { _=o.ln.Close(); o.abort() }
			return
		}
		o.mu.Lock()
		r := o.active
		if o.closed || o.faulted || r == None || len(o.sessions) >= o.maxSessions {
			o.mu.Unlock()
			_ = c.Close()
			continue
		}
		ctx,cancel := context.WithCancel(context.Background())
		s := &ownedTCP{client:c,ctx:ctx,cancel:cancel}
		if len(o.sessions)==0 { o.drained=make(chan struct{}) }
		o.sessions[s]=struct{}{}
		o.accepted[r]++
		target := o.target[r]
		o.mu.Unlock()
		go o.serve(s,target)
	}
}

// Start only opens admissions after a successful authenticated application
// probe. The previous owner must have no sessions. Concurrent starts cannot
// both publish ownership. An uncertain cleanup/accept failure is terminal.
func (o *TCPServiceOwner) Start(ctx context.Context, r Route) error {
	if r != Primary && r != Backup { return fmt.Errorf("invalid standby route") }
	o.mu.Lock()
	if o.closed || o.faulted || o.transitioning || o.active!=None || len(o.sessions)!=0 {
		o.mu.Unlock()
		return fmt.Errorf("standby owner not ready")
	}
	o.transitioning=true
	o.mu.Unlock()
	defer o.endTransition()
	if err:=ctx.Err(); err!=nil { return err }
	if o.probe(ctx,r)!=Healthy { return fmt.Errorf("replacement has no authenticated application readiness") }
	o.mu.Lock()
	defer o.mu.Unlock()
	if err:=ctx.Err(); err!=nil { return err }
	if o.closed || o.faulted || o.active!=None || len(o.sessions)!=0 { return fmt.Errorf("standby owner changed") }
	o.active=r
	return nil
}

// Stop stops admission atomically, then lets admitted sessions finish.
// If the deadline expires we abort the old sessions and fault the owner;
// the controller must never switch until an operator reconciles cleanup.
func (o *TCPServiceOwner) Stop(ctx context.Context, r Route) error {
	o.mu.Lock()
	if o.closed || o.faulted || o.transitioning || r==None || o.active!=r {
		o.mu.Unlock()
		return fmt.Errorf("unexpected standby service owner")
	}
	o.active=None
	o.transitioning=true
	done:=o.drained
	o.mu.Unlock()
	defer o.endTransition()
	select {
	case <-done:
		if err:=ctx.Err();err!=nil { o.abort(); return err }
		return nil
	case <-ctx.Done():
		o.abort()
		return ctx.Err()
	}
}

func (o *TCPServiceOwner) endTransition() {
	o.mu.Lock()
	o.transitioning=false
	o.mu.Unlock()
}

func (o *TCPServiceOwner) abort() {
	o.mu.Lock()
	o.faulted=true
	o.active=None
	for s := range o.sessions { s.close() }
	o.mu.Unlock()
}

// Close refuses new work, releases the owned listener, cancels and closes
// every session, then waits for both accept and session goroutines. The caller
// receives an error rather than a false confirmation if cleanup times out.
func (o *TCPServiceOwner) Close(ctx context.Context) error {
	o.mu.Lock()
	o.closed=true
	o.active=None
	_ = o.ln.Close()
	for s:=range o.sessions { s.close() }
	done:=o.drained
	o.mu.Unlock()
	for _,ch:=range []chan struct{}{o.acceptDone,done} {
		select { case <-ch: case <-ctx.Done(): return ctx.Err() }
	}
	return nil
}

func (s *ownedTCP) close() {
	s.cancel()
	_ = s.client.Close()
	s.mu.Lock()
	if s.peer!=nil { _=s.peer.Close() }
	s.mu.Unlock()
}

func (o *TCPServiceOwner) serve(s *ownedTCP,target string) {
	defer func(){
		s.close()
		o.mu.Lock()
		delete(o.sessions,s)
		if len(o.sessions)==0 { close(o.drained) }
		o.mu.Unlock()
	}()
	ctx,cancel:=context.WithTimeout(s.ctx,o.dialTimeout)
	raw,err:=(&net.Dialer{}).DialContext(ctx,"tcp",target)
	cancel()
	if err!=nil { return }
	up:=raw.(*net.TCPConn)
	s.mu.Lock()
	if s.ctx.Err()!=nil {
		s.mu.Unlock()
		_ = up.Close()
		return
	}
	s.peer=up
	s.mu.Unlock()
	done:=make(chan struct{})
	copyHalf:=func(dst,src *net.TCPConn) {
		if _,err:=io.Copy(dst,src); err!=nil { s.close(); return }
		// Preserve TCP half-close: request EOF must not discard a delayed
		// response on the opposite direction.
		if err:=dst.CloseWrite(); err!=nil { s.close() }
	}
	go func(){defer close(done);copyHalf(up,s.client)}()
	copyHalf(s.client,up)
	<-done
}
