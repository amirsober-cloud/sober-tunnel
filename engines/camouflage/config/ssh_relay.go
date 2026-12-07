package config

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"strings"
)

// SSHRelay routes a hub node's TCP endpoints through an OpenSSH server.
// The private key stays on the hub; only its absolute path is saved.
type SSHRelay struct {
	Address      string `json:"address"`
	User         string `json:"user"`
	HostKey      string `json:"host_key"`
	IdentityFile string `json:"identity_file"`
}

func (r SSHRelay) Validate() error {
	host, port, err := net.SplitHostPort(r.Address)
	value, portErr := strconv.Atoi(port)
	if err != nil || host == "" || portErr != nil || value < 1 || value > 65535 {
		return fmt.Errorf("address must be host:port")
	}
	if r.User == "" || strings.ContainsAny(r.User, " \t\r\n\x00") {
		return fmt.Errorf("SSH user is required")
	}
	encoded, ok := strings.CutPrefix(r.HostKey, "SHA256:")
	digest, err := base64.RawStdEncoding.DecodeString(encoded)
	if !ok || err != nil || len(digest) != sha256.Size {
		return fmt.Errorf("host key must be an OpenSSH SHA256 fingerprint")
	}
	if !filepath.IsAbs(r.IdentityFile) {
		return fmt.Errorf("identity file must be an absolute path on the hub")
	}
	return nil
}
