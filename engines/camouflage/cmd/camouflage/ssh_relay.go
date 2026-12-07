package main

import "github.com/amirsober-cloud/sober-tunnel/engines/camouflage/config"

func sshRelayConfig(address, user, hostKey, identity string) (*config.SSHRelay, error) {
	if address == "" {
		return nil, nil
	}
	relay := &config.SSHRelay{Address: address, User: user, HostKey: hostKey, IdentityFile: identity}
	return relay, relay.Validate()
}
