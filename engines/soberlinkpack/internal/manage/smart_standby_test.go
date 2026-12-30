package manage

import (
	"encoding/json"
	"strings"
	"testing"
)

func smartStandbyFixture() (SmartStandbyRequest, TunnelSpec) {
	req := SmartStandbyRequest{Name:"primary",Direction:"reverse",BackupTransport:"wss",BackupPort:9443,FailoverSeconds:10,FailbackSeconds:60,DrainSeconds:20}
	spec := TunnelSpec{Name:"primary",Role:"server",Transport:"wss",BindAddr:"[::1]:8443",Ports:[]string{"443=127.0.0.1:2096","8000-8010","127.0.0.1:9000=localhost:90"},Token:"never-return-token",TLSCert:"never-return-cert-path",TLSKey:"never-return-key-path"}
	return req,spec
}

func TestSmartStandbyPreviewPreservesServiceMappingsAndSecurity(t *testing.T) {
	req,s := smartStandbyFixture()
	p,err := buildSmartStandbyPlan(req,s)
	if err != nil { t.Fatal(err) }
	if p.ActivationReady || p.State != "preview_only" || p.BackupBind != "[::1]:9443" ||
		p.PrimaryBind != s.BindAddr || p.Direction != "reverse" || p.BackupTransport != "wss" ||
		strings.Join(p.ServicePorts,",") != strings.Join(s.Ports,",") ||
		p.FailoverSeconds != 10 || p.FailbackSeconds != 60 || p.DrainSeconds != 20 {
		t.Fatalf("incorrect preview: %+v",p)
	}
	p.ServicePorts[0]="changed"
	if s.Ports[0]!="443=127.0.0.1:2096" { t.Fatal("plan aliases original config") }
	out,err:=json.Marshal(p)
	if err!=nil { t.Fatal(err) }
	if strings.Contains(string(out),"never-return") { t.Fatal("preview exposed credentials or key paths") }
}

func TestSmartStandbyRejectsUnqualifiedOrConflictingChoices(t *testing.T) {
	cases:=map[string]func(*SmartStandbyRequest,*TunnelSpec){
		"direct":func(r *SmartStandbyRequest,s *TunnelSpec){r.Direction="direct"},
		"not-server":func(r *SmartStandbyRequest,s *TunnelSpec){s.Role="client"},
		"wrong-name":func(r *SmartStandbyRequest,s *TunnelSpec){r.Name="other"},
		"wrong-primary":func(r *SmartStandbyRequest,s *TunnelSpec){s.Transport="tcp"},
		"wrong-backup":func(r *SmartStandbyRequest,s *TunnelSpec){r.BackupTransport="quic"},
		"udp":func(r *SmartStandbyRequest,s *TunnelSpec){s.AcceptUDP=true},
		"proxy-header":func(r *SmartStandbyRequest,s *TunnelSpec){s.ProxyProtocol=true},
		"simple-auth":func(r *SmartStandbyRequest,s *TunnelSpec){s.SimpleAuth=true},
		"load-balance":func(r *SmartStandbyRequest,s *TunnelSpec){s.LoadBalance=true},
		"existing-chain":func(r *SmartStandbyRequest,s *TunnelSpec){s.FallbackTransports=[]string{"wssmux"}},
		"existing-address-fallback":func(r *SmartStandbyRequest,s *TunnelSpec){s.FallbackAddrs=[]string{"localhost:9443"}},
		"token":func(r *SmartStandbyRequest,s *TunnelSpec){s.Token=""},
		"tls-key":func(r *SmartStandbyRequest,s *TunnelSpec){s.TLSKey=""},
		"zero-delay":func(r *SmartStandbyRequest,s *TunnelSpec){r.FailoverSeconds=0},
		"shorter-failback":func(r *SmartStandbyRequest,s *TunnelSpec){r.FailbackSeconds=5},
		"huge-delay":func(r *SmartStandbyRequest,s *TunnelSpec){r.FailoverSeconds=601},
		"zero-drain":func(r *SmartStandbyRequest,s *TunnelSpec){r.DrainSeconds=0},
		"same-control-port":func(r *SmartStandbyRequest,s *TunnelSpec){r.BackupPort=8443},
		"forwarded-port":func(r *SmartStandbyRequest,s *TunnelSpec){r.BackupPort=443},
		"forwarded-range":func(r *SmartStandbyRequest,s *TunnelSpec){r.BackupPort=8005},
		"address-specific-port":func(r *SmartStandbyRequest,s *TunnelSpec){r.BackupPort=9000},
		"monitor-port":func(r *SmartStandbyRequest,s *TunnelSpec){s.WebPort=r.BackupPort},
		"port-out-of-range":func(r *SmartStandbyRequest,s *TunnelSpec){r.BackupPort=65536},
		"no-service":func(r *SmartStandbyRequest,s *TunnelSpec){s.Ports=nil},
		"invalid-service":func(r *SmartStandbyRequest,s *TunnelSpec){s.Ports=[]string{"bad"}},
	}
	for name,mutate:=range cases {
		t.Run(name,func(t *testing.T){
			req,s:=smartStandbyFixture()
			mutate(&req,&s)
			if p,err:=buildSmartStandbyPlan(req,s);err==nil || p.ActivationReady || p.State!="" {
				t.Fatalf("unsafe preview: %+v, %v",p,err)
			}
		})
	}
}
