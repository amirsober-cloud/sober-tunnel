package manage

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/app"
)

// A draft link is incompatible with ordinary live-tunnel setup links on
// purpose. Neither saving nor importing one starts a process, renders a
// tunnel TOML, binds a port or changes either primary.
const smartDraftPrefix = "sober-standby://draft/v1/"
const smartDraftTTL = 15 * time.Minute
const smartDraftMax = 32 << 10

type smartDraftEnvelope struct {
	Version     int              `json:"version"`
	PairID      string           `json:"pairId"`
	Plan        SmartStandbyPlan `json:"plan"`
	BackupToken string           `json:"backupToken"`
	ExpiresUnix int64            `json:"expiresUnix"`
}

type smartStoredDraft struct {
	Envelope      smartDraftEnvelope `json:"envelope"`
	LocalName     string             `json:"localName"`
	LocalRole     string             `json:"localRole"`
	PrimaryDigest string             `json:"primaryDigest"`
	BackupTarget  string             `json:"backupTarget"`
}

// Only the encrypted, short-lived link may leave the server on explicit
// export. No primary token, backup token, config digest, cert or key path.
type SmartStandbyDraftView struct {
	PairID          string           `json:"pairId"`
	LocalName       string           `json:"localName"`
	LocalRole       string           `json:"localRole"`
	Plan            SmartStandbyPlan `json:"plan"`
	BackupTarget    string           `json:"backupTarget"`
	State           string           `json:"state"`
	ActivationReady bool             `json:"activationReady"`
	SetupLink       string           `json:"setupLink,omitempty"`
	ExpiresUnix     int64            `json:"expiresUnix,omitempty"`
}

type SmartStandbyImportRequest struct {
	Name string `json:"name"`
	Link string `json:"link"`
}

func smartDraftDir() string { return filepath.Join(app.ConfigDir, "smart-standby-drafts") }

func SmartStandbySaveDraft(req SmartStandbyRequest) (SmartStandbyDraftView, error) {
	s, plan, err := loadSmartStandbyServer(req)
	if err != nil { return SmartStandbyDraftView{}, err }
	return saveSmartDraft(smartDraftDir(),s,plan,time.Now())
}

func SmartStandbyImportDraft(req SmartStandbyImportRequest) (SmartStandbyDraftView, error) {
	t,ok := Find(req.Name)
	if !ok || IsDirectKind(t) || IsNativeKind(t) {
		return SmartStandbyDraftView{},fmt.Errorf("choose a saved Reverse WSS client")
	}
	s,err:=LoadSpec(req.Name)
	if err!=nil || s.Name!=req.Name {
		return SmartStandbyDraftView{},fmt.Errorf("cannot read the saved primary client")
	}
	return importSmartDraft(smartDraftDir(),s,req.Link,time.Now())
}

func randomSmartBytes(n int) ([]byte,error) {
	b:=make([]byte,n)
	_,err:=rand.Read(b)
	return b,err
}

func smartDraftCipher(token string,salt []byte) (cipher.AEAD,error) {
	// The existing paired primary's secret authenticates and protects the
	// handoff. Short tokens are not accepted; operators must use unique,
	// high-entropy primary tokens. Backup credentials are independent.
	if len(token)<32 { return nil,fmt.Errorf("a strong existing primary token (at least 32 characters) is required") }
	key,err:=hkdf.Key(sha256.New,[]byte(token),salt,"sober-tunnel smart standby draft v1",32)
	if err!=nil { return nil,err }
	block,err:=aes.NewCipher(key)
	if err!=nil { return nil,err }
	return cipher.NewGCM(block)
}

func sealSmartDraft(env smartDraftEnvelope, token string, now time.Time) (string,error) {
	env.ExpiresUnix=now.Add(smartDraftTTL).Unix()
	payload,err:=json.Marshal(env)
	if err!=nil || len(payload)>smartDraftMax {
		return "",fmt.Errorf("draft payload is too large or invalid")
	}
	salt,err:=randomSmartBytes(32)
	if err!=nil{return "",err}
	aead,err:=smartDraftCipher(token,salt)
	if err!=nil{return "",err}
	nonce,err:=randomSmartBytes(aead.NonceSize())
	if err!=nil{return "",err}
	wire:=append(salt,nonce...)
	wire=aead.Seal(wire,nonce,payload,[]byte(smartDraftPrefix))
	return smartDraftPrefix+base64.RawURLEncoding.EncodeToString(wire),nil
}

func openSmartDraft(link,token string,now time.Time) (smartDraftEnvelope,error) {
	var env smartDraftEnvelope
	if !strings.HasPrefix(link,smartDraftPrefix) || len(link)>smartDraftMax*2 {
		return env,fmt.Errorf("invalid Smart Fallback draft link")
	}
	wire,err:=base64.RawURLEncoding.Strict().DecodeString(strings.TrimPrefix(link,smartDraftPrefix))
	if err!=nil || len(wire)<32+12+16 {
		return env,fmt.Errorf("invalid Smart Fallback draft link")
	}
	aead,err:=smartDraftCipher(token,wire[:32])
	if err!=nil { return env,err }
	n:=aead.NonceSize()
	if len(wire)<32+n+aead.Overhead() {return env,fmt.Errorf("invalid Smart Fallback draft link")}
	payload,err:=aead.Open(nil,wire[32:32+n],wire[32+n:],[]byte(smartDraftPrefix))
	if err!=nil || len(payload)>smartDraftMax || json.Unmarshal(payload,&env)!=nil {
		return smartDraftEnvelope{},fmt.Errorf("draft link is not authenticated by this primary client")
	}
	id,idErr:=hex.DecodeString(env.PairID)
	secret,secretErr:=base64.RawURLEncoding.Strict().DecodeString(env.BackupToken)
	if env.Version!=1 || idErr!=nil || len(id)!=16 || secretErr!=nil || len(secret)!=32 ||
		env.ExpiresUnix<=now.Unix() || env.ExpiresUnix>now.Add(smartDraftTTL+2*time.Minute).Unix() {
		return smartDraftEnvelope{},fmt.Errorf("draft link is expired or invalid; export a fresh link on the server")
	}
	return env,nil
}

func smartPrimaryDigest(s TunnelSpec) string {
	sum:=sha256.Sum256([]byte(s.Render()))
	return hex.EncodeToString(sum[:])
}

func smartDraftFile(dir,name,role string) string {
	sum:=sha256.Sum256([]byte(role+"\x00"+name))
	return filepath.Join(dir,hex.EncodeToString(sum[:])+".json")
}

func checkSmartDraftDir(dir string) error {
	if err:=os.MkdirAll(dir,0700);err!=nil {return err}
	info,err:=os.Lstat(dir)
	if err!=nil{return err}
	// Reject symlink destinations and shared directories before secrets
	// reach the filesystem. The parent is the existing private config root.
	if !info.IsDir() || info.Mode()&os.ModeSymlink!=0 || info.Mode().Perm()&0077!=0 {
		return fmt.Errorf("Smart Fallback draft directory is not private")
	}
	return nil
}

func readSmartStoredDraft(path string) (smartStoredDraft,error) {
	var d smartStoredDraft
	info,err:=os.Lstat(path)
	if err!=nil{return d,err}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077!=0 || info.Size()>smartDraftMax {
		return d,fmt.Errorf("existing Smart Fallback draft is not a private regular file")
	}
	f,err:=os.Open(path)
	if err!=nil{return d,err}
	defer f.Close()
	raw,err:=io.ReadAll(io.LimitReader(f,smartDraftMax+1))
	if err!=nil || len(raw)>smartDraftMax || json.Unmarshal(raw,&d)!=nil {
		return smartStoredDraft{},fmt.Errorf("invalid saved Smart Fallback draft")
	}
	return d,nil
}

func smartDraftMatches(a,b smartStoredDraft) bool {
	// Link expiry deliberately does not determine the identity of a draft.
	a.Envelope.ExpiresUnix=0
	b.Envelope.ExpiresUnix=0
	return reflect.DeepEqual(a,b)
}

func writeSmartStoredDraft(dir string,d smartStoredDraft) error {
	if err:=checkSmartDraftDir(dir);err!=nil{return err}
	raw,err:=json.Marshal(d)
	if err!=nil || len(raw)>smartDraftMax {return fmt.Errorf("invalid or oversized Smart Fallback draft")}
	path:=smartDraftFile(dir,d.LocalName,d.LocalRole)
	// Publish only an entire, private file; no overwriting an existing
	// draft. A concurrent creator must reconcile rather than change token.
	f,err:=os.CreateTemp(dir,".draft-*")
	if err!=nil{return err}
	tmp:=f.Name()
	defer os.Remove(tmp)
	if err=f.Chmod(0600);err==nil {
		_,err=f.Write(raw)
	}
	if err==nil{err=f.Sync()}
	closeErr:=f.Close()
	if err!=nil{return err}
	if closeErr!=nil{return closeErr}
	if err=os.Link(tmp,path);err!=nil {
		if errors.Is(err,os.ErrExist) {
			old,readErr:=readSmartStoredDraft(path)
			if readErr==nil && smartDraftMatches(old,d) {return nil}
			return fmt.Errorf("a different draft exists; it was not overwritten")
		}
		return err
	}
	fd,err:=os.Open(dir)
	if err!=nil{return err}
	defer fd.Close()
	return fd.Sync()
}

func smartDraftView(d smartStoredDraft) SmartStandbyDraftView {
	return SmartStandbyDraftView{PairID:d.Envelope.PairID,LocalName:d.LocalName,LocalRole:d.LocalRole,
		Plan:d.Envelope.Plan,BackupTarget:d.BackupTarget,State:"draft_only",ActivationReady:false}
}

func saveSmartDraft(dir string,s TunnelSpec,plan SmartStandbyPlan,now time.Time)(SmartStandbyDraftView,error){
	if len(s.Token)<32 {return SmartStandbyDraftView{},fmt.Errorf("a strong existing primary token (at least 32 characters) is required")}
	if err:=checkSmartDraftDir(dir);err!=nil{return SmartStandbyDraftView{},err}
	path:=smartDraftFile(dir,s.Name,"server")
	d,err:=readSmartStoredDraft(path)
	if err==nil {
		if d.LocalName!=s.Name || d.LocalRole!="server" || d.PrimaryDigest!=smartPrimaryDigest(s) ||
			!reflect.DeepEqual(d.Envelope.Plan,plan) {
			return SmartStandbyDraftView{},fmt.Errorf("a different draft exists or primary changed; no overwrite")
		}
	} else if errors.Is(err,os.ErrNotExist) {
		id,err:=randomSmartBytes(16)
		if err!=nil{return SmartStandbyDraftView{},err}
		secret,err:=randomSmartBytes(32)
		if err!=nil{return SmartStandbyDraftView{},err}
		d=smartStoredDraft{Envelope:smartDraftEnvelope{Version:1,PairID:hex.EncodeToString(id),Plan:plan,
			BackupToken:base64.RawURLEncoding.EncodeToString(secret)},LocalName:s.Name,LocalRole:"server",
			PrimaryDigest:smartPrimaryDigest(s),BackupTarget:plan.BackupBind}
		if err:=writeSmartStoredDraft(dir,d);err!=nil{return SmartStandbyDraftView{},err}
	} else {return SmartStandbyDraftView{},err}
	link,err:=sealSmartDraft(d.Envelope,s.Token,now)
	if err!=nil{return SmartStandbyDraftView{},err}
	view:=smartDraftView(d)
	view.SetupLink,view.ExpiresUnix=link,now.Add(smartDraftTTL).Unix()
	return view,nil
}

func importSmartDraft(dir string,s TunnelSpec,link string,now time.Time)(SmartStandbyDraftView,error){
	if s.Role!="client" || selectedTransport(s)!="wss" || s.SimpleAuth || s.Encryption.Encrypted() ||
		s.NaiveServer.Enabled() || s.NaiveClient.Enabled() || s.XrayServer.Enabled() || s.XrayClient.Enabled() ||
		s.Proxy!="" || s.EdgeIP!="" || s.LoadBalance || s.HealthFailover ||
		len(s.FallbackAddrs)!=0 || len(s.FallbackTransports)!=0 {
		return SmartStandbyDraftView{},fmt.Errorf("the chosen primary client is not qualified for this draft")
	}
	env,err:=openSmartDraft(link,s.Token,now)
	if err!=nil{return SmartStandbyDraftView{},err}
	p:=env.Plan
	host,port,err:=net.SplitHostPort(s.RemoteAddr)
	primaryHost,primaryPort,e1:=net.SplitHostPort(p.PrimaryBind)
	backupHost,backupPort,e2:=net.SplitHostPort(p.BackupBind)
	bp,e3:=strconv.Atoi(backupPort)
	if err!=nil || host=="" || e1!=nil || e2!=nil || e3!=nil || port!=primaryPort ||
		backupHost!=primaryHost || bp<1 || bp>65535 || port==backupPort || p.ActivationReady || p.State!="preview_only" {
		return SmartStandbyDraftView{},fmt.Errorf("draft does not match the saved primary client's control port")
	}
	// Revalidate the authenticated plan using the same server-side shape
	// checks. Credential placeholders here never become a live config.
	req:=SmartStandbyRequest{Name:p.PrimaryName,Direction:p.Direction,BackupTransport:p.BackupTransport,
		BackupPort:bp,FailoverSeconds:p.FailoverSeconds,FailbackSeconds:p.FailbackSeconds,DrainSeconds:p.DrainSeconds}
	shape:=TunnelSpec{Name:p.PrimaryName,Role:"server",Transport:p.PrimaryTransport,BindAddr:p.PrimaryBind,
		Ports:p.ServicePorts,Token:"validated-draft",TLSCert:"validated-draft",TLSKey:"validated-draft"}
	plan,err:=buildSmartStandbyPlan(req,shape)
	if err!=nil || !reflect.DeepEqual(plan,p) {return SmartStandbyDraftView{},fmt.Errorf("draft service or policy settings are not qualified")}
	// Never dial or accept an arbitrary host from the link; only the
	// operator's existing saved primary destination is used for preview.
	d:=smartStoredDraft{Envelope:env,LocalName:s.Name,LocalRole:"client",PrimaryDigest:smartPrimaryDigest(s),
		BackupTarget:net.JoinHostPort(host,backupPort)}
	d.Envelope.ExpiresUnix=0
	if err:=writeSmartStoredDraft(dir,d);err!=nil{return SmartStandbyDraftView{},err}
	return smartDraftView(d),nil
}
