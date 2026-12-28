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
