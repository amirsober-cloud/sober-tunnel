// Package compatidentity holds the exact historical v1 domain separators.
// Branding and package paths may change, but changing these strings would
// break a rolling upgrade or silently change an installed persona.
package compatidentity

const (
	AEADInfo    = "hedioum-aead-v1"
	DecoySeed   = "hedioum-decoy\x00"
	PersonaSeed = "hedioum-persona\x00"
	FillerSeed  = "hedioum-fill\x00"
)
