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

## v1.0.3: real WSS service-port ownership laboratory

This branch imports only the isolated policy from phase 1 onto exact v1.0.3.
It does not include Direct trial or QUIC experimental changes. The WSS runtime,
Camouflage runtime, production configuration/installer and deployed services
are untouched. The test binary starts two separate reverse WSS pairs with
different private local forwarding ports. Both pairs target the same echo and
TLS service. A test-only arbiter is the sole owner of the exposed loopback
service port and selects only one route for application traffic. The inactive
pair is warm for health checks; this deliberately does not validate a cold
standby or quantify background control traffic.

The lab stops/restarts a real WSS peer, uses a verified fixture certificate
and unpredictable byte echo for each route's health, and measures continuous
failure/recovery windows at real monotonic timestamps. The lab uses accelerated
2/4-second windows (not production defaults). It checks 128 concurrent
application requests before and after each transition, an in-flight backup
stream finishing during failback, unchanged exposed port, no application
admissions on the inactive path and final port release. Tests repeat both
Balance and Turbo. Phase 1 fault/ownership tests repeat under the race detector.

A complete peer loss can terminate established application sessions; the
test does not claim seamless migration. Future work: two-ended authenticated
cold-start/stop coordination, Direct role support, service configuration and
port ownership persistence, port-specific packet loss and sustained loads,
observability, panel/Telegram integration and rollback. No integration with
production tunnel lifecycle occurs in this phase.
