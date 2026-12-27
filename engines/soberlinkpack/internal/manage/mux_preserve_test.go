package manage

import "testing"

func TestPresetEditKeepsPlainMuxWireVersion(t *testing.T) {
	for _, tr := range []string{"tcpmux", "wsmux", "wssmux"} {
		for _, have := range []int{0, 1, 2} {
			s := TunnelSpec{Role: "server", Transport: tr}
			ApplyPreset(&s, PresetBalance)
			s.MuxVersion = have
			want := have
			before := s.ConnectionPool
			changed, err := (TunnelEdit{Preset: PresetAggressive}).editTuning(&s, tuneOf(s))
			if err != nil || !changed || s.Preset != PresetAggressive || s.ConnectionPool == before || s.MuxVersion != want {
				t.Errorf("%s v%d: edit yielded v%d preset %q pool %d changed %v err %v; want v%d", tr, have, s.MuxVersion, s.Preset, s.ConnectionPool, changed, err, want)
			}
		}
	}
}

func TestSetupLinkKeepsPlainMuxWireVersion(t *testing.T) {
	for _, tr := range []string{"tcpmux", "wsmux", "wssmux"} {
		for _, have := range []int{0, 1, 2} {
			want := have
			link := ShareLink{Kind: "reverse", From: "iran", Tr: tr, Host: "192.0.2.1", Port: "8443", Tok: "0123456789abcdef0123456789abcdef", MuxVer: have}
			if s := reverseClientFromLink(link, link.Host); s.MuxVersion != want {
				t.Errorf("%s v%d link produced v%d, want %d", tr, have, s.MuxVersion, want)
			}
		}
	}
}
