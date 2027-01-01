# Direct Spoof validation gate (v1.0.2 baseline)

Direct Spoof is already a supported L3 carrier in the engine and is deliberately
CLI-only in the panel. The historical reverse implementation was removed because
its concurrent sessions could collapse to the same packet-connection address.
The old reverse transport must not be re-enabled by changing a menu or allowlist.

This first phase adds a validation-only manual CI job. It changes no engine settings,
wire format, firewall configuration on production machines, or panel features.
On a disposable GitHub-hosted Linux runner, the existing `l3live.sh spoof`
fixture runs twice; the outer namespace must have loopback only and no default
route. The fixture uses private/local lab addresses and RFC 5737 documentation
addresses, never public destinations. Each run must carry actual IP traffic
through a pair of TUN devices and deliver a 5 MiB payload byte-for-byte:

- Clean path followed by a killed/restarted listener: recovered traffic must
  deliver another 5 MiB byte-for-byte.
- A path with delay and loss: the payload must still arrive intact.

Each case uses a fresh network/mount namespace and a bounded timeout. GitHub
Actions retains the logs as dedicated Direct Spoof evidence. This baseline does not
establish field availability or immunity to network filtering, and does not
exercise every packet profile, sustained load, or UDP application flow.

## Host prerequisite report (no network traffic)

Run `python3 scripts/check-direct-host.py --json` on each authorized Linux host
in the execution context intended for the tunnel. Python 3 is only needed for
this standalone diagnostic, not the tunnel runtime. It reads effective
capabilities of its own process and checks the metadata and access permissions
of /dev/net/tun. It does not open a TUN device, create sockets, enumerate IPs,
change network settings, or send traffic. No secrets or addresses are printed.

- Exit 0: reported local prerequisites are present, **not** a working path.
- Exit 2: one or more local prerequisites are missing or inaccessible.
- Exit 3: unsupported platform or inconclusive local result.

The diagnostic never grants capabilities, changes provider policy, creates
interfaces or adjusts firewall rules. A successful result does not verify
actual TUN creation or a service sandbox; root in a different context is
not proof that the service has the same permissions. Provider authorization
and the actual end-to-end route are separate, unverified gates. Do not
assume a provider permits non-assigned addresses. Use only owned or explicitly
authorized source addresses and endpoints for any later paired test.

References: [Linux TUN/TAP documentation](https://docs.kernel.org/networking/tuntap.html)
and [Linux process capabilities](https://man7.org/linux/man-pages/man7/capabilities.7.html).

## Later gates (not enabled by this test-only change)

1. Complete test coverage: two-way payloads, UDP, MTU, key mismatch, repeated
   interruptions and recovery, existing routes and cleanup.
2. Expose a consistent Direct creation/edit flow only after the testing gates
   pass. Both peer settings, credentials and setup links must remain compatible;
   distinguish service-running from verified end-to-end availability. Do not
   silently relax host policy or use unauthorized third-party source addresses.
3. Consider standby within one compatible engine/role only after actual data
   path and rollback tests pass. The existing reverse-transport fallback must
   not accept L3-only carriers, downgrade security, or activate both paths at
   once. No production config migration is part of this phase.

## Panel prerequisite display

The Direct add wizard now shows a read-only IP Spoofing prerequisites card.
Its values come from the panel process's effective capability metadata and
TUN character-device metadata. It does not open the device, check service
sandbox permissions, send test traffic, or certify provider authorization.
Missing and unsupported readings remain unknown. The card does not modify
saved tunnels. The standalone preflight on both authorized hosts remains
required before production use.

## Experimental assigned-source trial in the panel

The add wizard has an explicit, non-default IP Spoofing (assigned source
trial) choice. It exercises the existing raw UDP carrier with one source
IPv4 already assigned to the local host, the actual IPv4 of the authorized
peer, and an operator authorization checkbox. The backend checks the local
prerequisite report and interface address membership before creating any
configuration. It rejects source pools, other profiles, header disguises,
and peer overrides. No new packet implementation or address scanning is
included. The far end is completed with its existing setup link and uses
its normal route-selected address. This is a carrier test with assigned
addresses, not evidence that a provider permits forged sources.
The existing production configuration, edit menu, CLI and reverse path
are unchanged. A running service is not proof of working two-way traffic.
The trial must be validated on a separate authorized pair before release.

The v1.0.5 trial is rebased independently from production, after branding.
The trial must use dedicated forwarding ports. It rejects an overlapping
existing Direct port instead of silently rewriting or restarting that tunnel.
Do not use the trial as a failover until actual two-way health has been checked.

For v1.0.6, the trial remains explicitly experimental and disabled unless
selected; the software release does not certify real-network availability.
The isolated authorized pair is validated in CI; verify an independent
operator-owned pair before any operational use. Smart Fallback activation,
SNI spoofing and new TCP profiles are not included.
