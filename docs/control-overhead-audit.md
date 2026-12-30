# Control overhead audit (experimental)

Scope: isolated re-test directly on v1.0.3 (60ead70), SoberLinkPack and Camouflage. Only the exact control-operation changes from d7d6912 are ported; no Direct-trial or other experimental runtime changes. No service is updated or started by this change.

## Observations

- SoberLinkPack's panel already prefers kernel RTT for inbound TCP peers
  and managed HTTPS helper sockets. Its active TCP/ICMP probe cache shares
  warm refreshes, but on a cold key simultaneous requests could all execute
  the same initial probe before publishing a cache entry. The hostname
  resolver had the same cold-cache race. Each duplicate could create an
  unnecessary TCP connection, ICMP operation or DNS lookup.
- Camouflage's panel quality snapshot reads pool and OS telemetry without
  extra probe traffic. The endpoint readiness check is necessary, and the
  ongoing monitor proves sustained readiness. The explicit/manual endpoint
  diagnostic already authenticates and performs a Yamux round trip before
  it performs a second Ping solely to read the RTT. Use the first successful
  round trip as that diagnostic's measured RTT instead.
- Keepalive, connection recovery, flow-control windows, retransmissions,
  admission checks, authenticated encryption and FEC are not changed. The
  first readiness check and its timeout/close-on-failure behavior remain
  mandatory; only the additional diagnostic round trip is removed. No
  packet-format, carrier behavior, session scheduling or configurations
  are changed by this patch.

## Verification

A deterministic concurrent-reader test requires 16 readers of one cold
cache entry to share exactly one underlying operation, including failure
results, and one quality-history sample. The existing warm-cache test
continues to require immediate stale reads and one background renewal.
The explicit Camouflage probe integration test counts the successful
Yamux response bytes and requires only one ping response; the existing
wrong-token/blackhole readiness tests remain. Targeted Go race tests
repeat the checks five times before the full existing integration suite.

These are operation-count and behavior measurements. They are **not a
measured percentage reduction of total server bandwidth**, and they do
not establish improved streaming throughput. Avoid changing timers or
security for an unmeasured resource benefit. Compare actual outer-interface
bytes versus application payload in a matched isolated lab, including
idle, active, interrupted and recovered sessions, before claiming a
general transfer-overhead improvement.
