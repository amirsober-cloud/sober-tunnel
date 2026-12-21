package manage

import "testing"

func TestDirectUDPBudgetEditRoundTrip(t *testing.T) {
	spec, err := (NewDirectTunnel{Side: "iran", Carrier: "xdi", Name: "panel-iran", Token: "a-long-token", PeerAddr: "203.0.113.9", TunnelPort: "9000", Ports: "443,8080=80", AcceptUDP: true, Preset: PresetTurbo}).spec()
	if err != nil {
		t.Fatal(err)
	}
	total, ip := 100, 4
	body, err := editedDirectBody("panel-iran", spec.Render(), DirectEdit{MaxUDPFlows: &total, UDPFlowsPerIP: &ip})
	if err != nil {
		t.Fatal(err)
	}
	cfg := decode(t, body)
	if cfg.L3.MaxUDPFlows != 100 || cfg.L3.UDPFlowsPerIP != 4 {
		t.Fatal("UDP limits lost after edit")
	}
	zero := 0
	body, err = editedDirectBody("panel-iran", body, DirectEdit{MaxUDPFlows: &zero, UDPFlowsPerIP: &zero})
	if err != nil {
		t.Fatal(err)
	}
	cfg = decode(t, body)
	if cfg.L3.MaxUDPFlows != 0 || cfg.L3.UDPFlowsPerIP != 0 {
		t.Fatal("could not reset limits")
	}
}
