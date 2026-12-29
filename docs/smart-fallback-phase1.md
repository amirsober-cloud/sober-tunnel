# Smart Fallback: phase 1 (isolated controller)

**Experimental only.** The current direct/reverse tunnel code, port forwarding,
existing fallback chain, wire protocol, credentials and encryption are unchanged.
No existing service instantiates the new controller.

## Contract

- One confirmed data-plane owner at a time; stop and confirm all ports, sockets
  and sessions released before starting another route.
- Require fresh service health from both routes. A response by itself is not
  proof of peer authentication or end-to-end readiness.
- Separate manual failover and failback delays (initial lab targets 10 s and 60 s),
  a maximum observation gap, drain and startup deadlines. No changes to legacy timers.
- Unknown health or missing samples cannot accumulate a continuous outage or
  recovery. A short interruption does not start a backup. A healthy primary is
  preferred after the recovery delay; on sustained backup failure, return sooner
  only if primary health has also been sustained for the failure delay.
- If no replacement is confirmed healthy, leave the current owner alone.
- Failed or timed-out cleanup/start enters an explicit fault state. No second
  start, no guessing whether the previous route released its resources.
- Stop and Start must honor context and confirm actual resource ownership and
  authenticated service readiness. The controller cannot prove those properties
  for an arbitrary adapter. Real two-ended integration is a later release gate.

## Validation

Race detector repeated runs: brief flaps, prolonged failure, recovery, unknown
samples, timestamp gaps, conflicting lifecycle errors, concurrent decisions.
A loopback TCP fixture rebinds a single real port across eight failure/recovery
cycles and checks 32 concurrent exact echo connections before, between and
after each switch. Another test starts draining with 32 in-flight connections,
checks they finish before rebind, and a deadline test checks that unconfirmed
cleanup never starts a replacement. This verifies the fixture and ordering, not real engine
session migration or WAN playback. Test-only sockets bind localhost.

The next phase must validate both roles and matching service/security
configuration, independent authenticated control/readiness endpoints,
drain/abort and cleanup for the actual engines under load, two-ended coordination,
real-time loss/recovery, migration/backward compatibility, panel/bot observability,
and no changes to unconfigured tunnels. Existing sessions may reconnect; do
not claim seamless migration. No server update until these gates pass.
