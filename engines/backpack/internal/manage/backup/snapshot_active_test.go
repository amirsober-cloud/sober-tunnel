package backup

import (
	"encoding/json"
	"testing"
)

func TestSnapshotActiveSetDistinguishesLegacyAndStopped(t *testing.T) {
	var legacy, empty SnapshotMeta
	if err := json.Unmarshal([]byte(`{"version":"old"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.ActiveBackpackServices != nil {
		t.Fatal("legacy snapshot must have unknown state")
	}
	b, err := json.Marshal(SnapshotMeta{ActiveBackpackServices: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &empty); err != nil {
		t.Fatal(err)
	}
	if empty.ActiveBackpackServices == nil || len(empty.ActiveBackpackServices) != 0 {
		t.Fatal("known empty set lost")
	}
}
