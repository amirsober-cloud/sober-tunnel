package tunnelspec

import "testing"

// Native tunnel edits are rendered as AWG or kernel tables, with no
// [server], [client] or [l3] section. The early shape validator must accept
// those real engine selectors; detailed validation remains with the engine.
func TestValidateConfigBodyRecognizesNativeTunnelKinds(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"awg", "[awg]\ninterface = \"awg-test\"\nlisten_port = 51820\naddress = \"10.9.0.1/30\"\n", true},
		{"kernel", "[kernel]\nmethod = \"ipip\"\nrole = \"iran\"\nlocal_addr = \"192.0.2.1\"\nremote_addr = \"192.0.2.2\"\nlocal_ip = \"10.9.0.1/30\"\npeer_ip = \"10.9.0.2\"\n", true},
		{"reverse", "[server]\nbind_addr = \"127.0.0.1:8000\"\n", true},
		{"empty", "", false},
		{"malformed", "[kernel\n", false},
		{"blank native", "[awg]\n[ kernel ]\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateConfigBody([]byte(tc.body))
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, got %v", tc.valid, err)
			}
		})
	}
}
