package manage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func draftFixture(t *testing.T)(TunnelSpec,TunnelSpec,SmartStandbyPlan){
	t.Helper()
	req,server:=smartStandbyFixture()
	server.Token=strings.Repeat("x",64) // synthetic fixture only
	p,err:=buildSmartStandbyPlan(req,server)
	if err!=nil{t.Fatal(err)}
	client:=TunnelSpec{Name:"peer",Role:"client",Transport:"wss",RemoteAddr:"127.0.0.1:8443",Token:server.Token}
	return server,client,p
}

func TestSmartStandbyDraftPairRoundTrip(t *testing.T) {
	server,client,plan:=draftFixture(t)
	dir:=filepath.Join(t.TempDir(),"drafts")
	now:=time.Unix(1800000000,0)
	serverBefore,clientBefore:=server.Render(),client.Render()
	a,err:=saveSmartDraft(dir,server,plan,now)
	if err!=nil{t.Fatal(err)}
	if a.ActivationReady || a.State!="draft_only" || a.SetupLink=="" || !strings.HasPrefix(a.SetupLink,smartDraftPrefix) {
		t.Fatalf("unsafe server view: %+v",a)
	}
	if _,err:=DecodeShareLink(a.SetupLink);err==nil{t.Fatal("ordinary live setup parser accepted an inactive draft")}
	b,err:=importSmartDraft(dir,client,a.SetupLink,now)
	if err!=nil{t.Fatal(err)}
	if b.ActivationReady || b.State!="draft_only" || b.SetupLink!="" || b.PairID!=a.PairID || b.BackupTarget!="127.0.0.1:9443" {
		t.Fatalf("unsafe client view: %+v",b)
	}
	d1,err:=readSmartStoredDraft(smartDraftFile(dir,server.Name,"server"))
	if err!=nil{t.Fatal(err)}
	d2,err:=readSmartStoredDraft(smartDraftFile(dir,client.Name,"client"))
	if err!=nil{t.Fatal(err)}
	if d1.Envelope.BackupToken==server.Token || d1.Envelope.BackupToken!=d2.Envelope.BackupToken {t.Fatal("backup credential not independent and paired")}
	for _,v:=range []SmartStandbyDraftView{a,b}{
		raw,err:=json.Marshal(v)
		if err!=nil{t.Fatal(err)}
		if strings.Contains(string(raw),server.Token)||strings.Contains(string(raw),d1.Envelope.BackupToken)||strings.Contains(string(raw),d1.PrimaryDigest){t.Fatal("draft response leaked private material")}
	}
	files,err:=os.ReadDir(dir)
	if err!=nil||len(files)!=2{t.Fatalf("expected exactly two draft files: %v %v",files,err)}
	for _,f:=range files{
		info,err:=f.Info()
		if err!=nil||!strings.HasSuffix(f.Name(),".json")||info.Mode().Perm()!=0600{t.Fatal("insecure draft file")}
	}
	if server.Render()!=serverBefore||client.Render()!=clientBefore{t.Fatal("primary mutated")}
	fresh,err:=saveSmartDraft(dir,server,plan,now.Add(time.Minute))
	if err!=nil||fresh.PairID!=a.PairID||fresh.SetupLink==a.SetupLink{t.Fatal("re-export did not preserve pair or refresh ciphertext")}
	if again,err:=importSmartDraft(dir,client,fresh.SetupLink,now.Add(time.Minute));err!=nil||again.PairID!=a.PairID{t.Fatal("idempotent import failed",err)}
}

func TestSmartStandbyDraftRejectsWrongPeerTamperingAndExpiry(t *testing.T) {
	s,c,p:=draftFixture(t)
	dir:=filepath.Join(t.TempDir(),"drafts")
	now:=time.Unix(1800000000,0)
	a,err:=saveSmartDraft(dir,s,p,now)
	if err!=nil{t.Fatal(err)}
	for _,tc:=range []struct{name,link string;client TunnelSpec;at time.Time}{
		{"wrong-token",a.SetupLink,func()TunnelSpec{x:=c;x.Token=strings.Repeat("y",64);return x}(),now},
		{"short-token",a.SetupLink,func()TunnelSpec{x:=c;x.Token="short";return x}(),now},
		{"wrong-port",a.SetupLink,func()TunnelSpec{x:=c;x.RemoteAddr="127.0.0.1:8444";return x}(),now},
		{"wrong-role",a.SetupLink,func()TunnelSpec{x:=c;x.Role="server";return x}(),now},
		{"expired",a.SetupLink,c,now.Add(16*time.Minute)},
		{"tampered",a.SetupLink[:len(smartDraftPrefix)+20]+"!"+a.SetupLink[len(smartDraftPrefix)+21:],c,now},
		{"ordinary-link","backpack://t.example",c,now},
	}{
		t.Run(tc.name,func(t *testing.T){
			if v,err:=importSmartDraft(dir,tc.client,tc.link,tc.at);err==nil||v.ActivationReady||v.PairID!=""{t.Fatal("invalid import accepted")}
		})
	}
	files,err:=os.ReadDir(dir)
	if err!=nil||len(files)!=1{t.Fatal("invalid imports wrote a draft")}
	p.FailbackSeconds++
	if _,err:=saveSmartDraft(dir,s,p,now);err==nil{t.Fatal("different plan overwrote existing draft")}
}

func TestSmartStandbyDraftPrivateStorageAndConcurrentImport(t *testing.T){
	s,c,p:=draftFixture(t)
	base:=t.TempDir()
	now:=time.Unix(1800000000,0)
	shared:=filepath.Join(base,"shared")
	if err:=os.Mkdir(shared,0755);err!=nil{t.Fatal(err)}
	if _,err:=saveSmartDraft(shared,s,p,now);err==nil{t.Fatal("shared directory accepted")}
	symlink:=filepath.Join(base,"symlink")
	if err:=os.Symlink(shared,symlink);err!=nil{t.Fatal(err)}
	if _,err:=saveSmartDraft(symlink,s,p,now);err==nil{t.Fatal("symlink directory accepted")}
	dir:=filepath.Join(base,"private")
	a,err:=saveSmartDraft(dir,s,p,now)
	if err!=nil{t.Fatal(err)}
	var wg sync.WaitGroup
	for i:=0;i<16;i++{
		wg.Add(1)
		go func(){
			defer wg.Done()
			v,err:=importSmartDraft(dir,c,a.SetupLink,now)
			if err!=nil||v.PairID!=a.PairID{t.Errorf("concurrent import: %v",err)}
		}()
	}
	wg.Wait()
	entries,err:=os.ReadDir(dir)
	if err!=nil||len(entries)!=2{t.Fatal("duplicate drafts or temp-file leak")}
}
