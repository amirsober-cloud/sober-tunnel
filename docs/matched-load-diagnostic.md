# Matched load diagnostic after run #97

The failed stress run applied loss to every loopback flow, including application
entry, backend and an extra relay; it did not compare the installed stable
version. WSS also failed at 128 simultaneous connections on a clean path.
No production transport, resource or security settings are changed here.

Separate disposable Linux jobs compare the exact v1.0.2 commit
8a12088a9ccddbfb9cd586dc26d59ecc4418b885 with this candidate, using packaged
binaries built on identical runner types. Each job tests clean, 1%, 3% or 5%
loss independently for QUIC, WSS or Camouflage; the build order is reversed
for odd loss levels. Each build starts a fresh authenticated pair using the
same preset (Balance) or the existing Camouflage test config. Impairment is
applied after clean readiness only to IPv4 packets whose source or destination
port is the outer transport port, with positive classified packet counts and
drop evidence. No intermediary relay; application and backend remain clean.
Direct TCP echo control receives the same loss on its own listening port.
This is not a WAN or real streaming measurement.

Each case uses 32/64/128 simultaneous connections, three distinct 64 KiB
bursts, and 64 persistent streams at 3% loss (except direct Camouflage control).
Track byte-exact results, errors, latency percentiles, throughput and slow
segments. Errors remain failures even for baseline; no retry or result
suppression. Baseline/candidate errors alone are not evidence of regression
unless the comparison supports that conclusion. No release from a red run.
The separate paired QUIC/WSS recovery and lifecycle tests remain unchanged;
this diagnostic is deliberately single-transport to avoid confounding
failover with transport load. Repeat suspicious cases before fixing runtime.
