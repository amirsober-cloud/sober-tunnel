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

## Phase 2 — paired inactive drafts
The second step chooses Reverse server or Reverse client. The server previews
again and explicitly saves an inactive draft in a separate private
`smart-standby-drafts/` directory, with a unique random pair ID and independent
random backup credential. Files are private (0600), published atomically without
overwriting another draft, and the saved primary remains untouched. Re-exporting
an identical unchanged draft refreshes its encrypted Setup Link without changing
the pair or credential. Changes to the primary or plan require reconciliation.
The short-lived link is encrypted/authenticated with AES-GCM and HKDF using the
existing paired primary secret, a fresh random salt and nonce. Use a unique
high-entropy primary token and transfer the link only to its intended peer
administrator. Minimum token length is 32 characters. The link expires in
15 minutes; clocks must be reasonably synchronized. The ordinary tunnel setup
link handler cannot apply the distinct draft format. The client chooses its
existing Reverse WSS primary, validates the link, port, role, and service plan;
the backup target derives from this client's existing remote host, not any
arbitrary new host. Import is idempotent and creates a private inactive record.
Neither operation writes a tunnel TOML, binds a port, starts a process, exposes
a credential in JSON or signals any remote service. This does not yet prove
live two-ended coordination, cold standby, failover timing, rollback or UDP and
Direct support. Activation remains unavailable.
