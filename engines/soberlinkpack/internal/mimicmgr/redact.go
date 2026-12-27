package mimicmgr

import (
	"encoding/json"
	"net/url"
	"strings"
)

// RedactConfig is for display only; the original configuration is saved intact.
func RedactConfig(data []byte) []byte {
	var value any
	if json.Unmarshal(data, &value) != nil {
		return []byte("[invalid configuration]")
	}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				if sensitive(k) || credentialURL(child) {
					x[k] = "[hidden]"
				} else {
					walk(child)
				}
			}
		case []any:
			for i, child := range x {
				if credentialURL(child) {
					x[i] = "[hidden]"
				} else {
					walk(child)
				}
			}
		}
	}
	if credentialURL(value) {
		value = "[hidden]"
	} else {
		walk(value)
	}
	out, _ := json.MarshalIndent(value, "", "  ")
	return out
}

func sensitive(k string) bool {
	name := strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(k))
	for _, part := range []string{"token", "password", "secret", "privatekey", "apikey", "authorization", "cookie", "passphrase", "recoverycode", "totp", "psk", "passwd"} {
		if strings.Contains(name, part) {
			return true
		}
	}
	return false
}

func credentialURL(v any) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	if strings.Contains(s, "-----BEGIN ") && strings.Contains(s, "PRIVATE KEY-----") {
		return true
	}
	if !strings.Contains(s, "://") {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil {
		return true
	}
	for k := range u.Query() {
		if sensitive(k) {
			return true
		}
	}
	return false
}
