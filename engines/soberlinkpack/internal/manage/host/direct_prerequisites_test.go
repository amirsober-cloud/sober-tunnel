package host

import (
	"errors"
	"os"
	"testing"
)

func TestDirectPrerequisiteCapabilities(t *testing.T) {
	for _, tt := range []struct {
		status, admin, raw string
	}{
		{"CapEff:\t0000000000003000\n", "present", "present"},
		{"CapEff:\t0000000000001000\n", "present", "missing"},
		{"CapEff:\t0000000000000000\n", "missing", "missing"},
		{"CapEff:\tinvalid\n", "unknown", "unknown"},
		{"Name:\tpanel\n", "unknown", "unknown"},
	} {
		if a, r := capStatus(tt.status, 12), capStatus(tt.status, 13); a != tt.admin || r != tt.raw {
			t.Fatalf("capability result = %s/%s, want %s/%s", a, r, tt.admin, tt.raw)
		}
	}
}

func TestDirectPrerequisiteDeviceMetadata(t *testing.T) {
	for _, tt := range []struct {
		mode os.FileMode
		err  error
		want string
	}{
		{os.ModeDevice | os.ModeCharDevice, nil, "present"},
		{0, nil, "not_character_device"},
		{0, os.ErrNotExist, "missing"},
		{0, errors.New("unavailable"), "unknown"},
	} {
		if v := tunMetadata(tt.mode, tt.err); v != tt.want {
			t.Fatalf("device metadata = %s, want %s", v, tt.want)
		}
	}
}
