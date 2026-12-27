package config

import (
	"testing"
	"time"
)

func TestStandbyDwellRequiresAlternative(t *testing.T) {
	for _, tc := range []struct {
		name    string
		list    []TransportType
		seconds int
		want    time.Duration
	}{
		{"single", nil, 10, 0},
		{"duplicate primary", []TransportType{QUIC}, 10, 0},
		{"invalid", []TransportType{"unknown"}, 10, 0},
		{"explicit", []TransportType{WSS}, 10, 10 * time.Second},
		{"default", []TransportType{WSS}, 0, DefaultFallbackDwell},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := StandbyDwell(QUIC, tc.list, tc.seconds); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
