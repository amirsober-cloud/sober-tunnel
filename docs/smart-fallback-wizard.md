# Smart Fallback — independent wizard, phase 1
Experimental branch from v1.0.4. The existing transport fallback chain is unchanged.
Add a tunnel → Smart Fallback (preview) is a new wizard: direction first, then
the saved primary Reverse WSS server, backup WSS control port, manually editable
failover/failback/drain times, and review of the identical service mappings.
Direct is shown but explicitly unavailable until separately qualified. No QUIC,
raw carriers, arbitrary source addresses, third-party TLS names or other
unqualified transports are offered here.

The authenticated preview endpoint reads the saved primary, refuses unsupported
role/transport/security/UDP/legacy-chain combinations, checks the backup port
against primary/control/service ranges and current local usage, and returns
only non-secret plan fields. No file write, service action or port reservation
occurs. It does not activate a backup, create a peer or modify the primary.
Readiness and port availability must be checked again when activation is built.
The initial WSS lab validated a warm backup and one exclusive service owner under
128 concurrent connections; it did not establish cold-start or Direct behavior.
Future phases: actual draft persistence and pairing for both ends, verified
lifecycle/ownership, cold standby, restoration and cleanup, load/packet-loss
tests, supported Direct architecture, API/panel/bot status and rollback.
