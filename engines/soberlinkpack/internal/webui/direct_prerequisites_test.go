package webui

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPanelDirectTrialRejectsUnconfirmedCreate(t *testing.T) {
	s := &server{}
	w := httptest.NewRecorder()
	// No capability or address proof can substitute for authorization.
	s.handleDirectCreate(w, httptest.NewRequest("POST", "/api/direct/create", strings.NewReader(
		`{"carrier":"spoof","side":"iran","name":"unconfirmed-trial","peerAddr":"198.51.100.20","spoof":{"srcIPs":"192.0.2.10"}}`)))
	if w.Code != 400 {
		t.Fatalf("unconfirmed trial returned status %d, want 400", w.Code)
	}
}

func TestDirectOptionsReportsLocalPrerequisitesAndAssignedSourceTrial(t *testing.T) {
	s := &server{}
	w := httptest.NewRecorder()
	s.handleDirectOptions(w, httptest.NewRequest("GET", "/api/direct/options", nil))
	if w.Code != 200 {
		t.Fatalf("status = %d", w.Code)
	}
	var reply struct {
		Carriers            []map[string]string `json:"carriers"`
		DirectPrerequisites map[string]string   `json:"directPrerequisites"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	if len(reply.Carriers) == 0 {
		t.Fatal("carrier options missing")
	}
	found := false
	for _, c := range reply.Carriers {
		if c["value"] == "spoof" {
			found = true
		}
		if c["value"] == "sni" {
			t.Fatal("SNI is not a panel setup option")
		}
	}
	if !found {
		t.Fatal("assigned-source trial missing")
	}
	for _, key := range []string{"os", "netAdmin", "netRaw", "tun"} {
		if reply.DirectPrerequisites[key] == "" {
			t.Errorf("missing prerequisite %s", key)
		}
	}
}
