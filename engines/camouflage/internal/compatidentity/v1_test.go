package compatidentity

import "testing"

func TestV1IdentitiesStayCompatible(t *testing.T) {
	if AEADInfo != "hedioum-aead-v1" ||
		DecoySeed != "hedioum-decoy\x00" ||
		PersonaSeed != "hedioum-persona\x00" ||
		FillerSeed != "hedioum-fill\x00" {
		t.Fatal("v1 identity changed; existing peers and profiles must remain compatible")
	}
}
