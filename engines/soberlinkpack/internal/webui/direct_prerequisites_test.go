package webui

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestDirectOptionsReportsLocalPrerequisitesWithoutEnablingSpoof(t *testing.T) {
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
	for _, c := range reply.Carriers {
		if c["value"] == "spoof" || c["value"] == "sni" {
			t.Fatalf("preflight unexpectedly exposed unvalidated carrier %q", c["value"])
		}
	}
	for _, key := range []string{"os", "netAdmin", "netRaw", "tun"} {
		if reply.DirectPrerequisites[key] == "" {
			t.Errorf("missing prerequisite %s", key)
		}
	}
}
