# High-load network impairment lab

Experimental validation only; no production runtime or config changes.

On disposable GitHub-hosted Linux runners, create a fresh network namespace
containing only loopback. Use kernel `tc netem` for actual packet drops and
20 ms delay with 5 ms variation. This affects the **whole synthetic loopback
path**, including entry and backend sockets; percentages are configured qdisc
loss, not end-to-end application loss or a precise WAN RTT. Verify actual kernel
drop counters at each nonzero loss setting; remove qdisc after each setting.

## Test matrix

- SoberLinkPack existing paired QUIC/WSS reverse standby fixture: clean and
  1%, 3%, 5% packet loss, with 64 and 128 simultaneous application connections,
  3 bursts of distinct 64 KiB echoed payloads at each load level. Assert that
  partial loss does not trigger an unintended standby while primary continues
  serving, then independently block the primary UDP path completely, verify
  the same forwarded port recovers on WSS and repeat all load profiles.
- Camouflage real packaged ingress and egress using the same SOCKS/echo
  fixture, same clean + impairment matrix and a final 64-connection recovery
  burst after removing impairment.
- At 3% loss, each route and Camouflage also hold 64 simultaneous streams
  for 30 paced 32 KiB segments; record missed one-second segment deadlines
  and failed streams separately. No reconnect hides an interruption.
- Every application attempt has a deadline and byte-exact verification;
  report failed connections as well as successful p50/p95/p99 latency and
  aggregate bidirectional payload throughput. Camouflage reports RSS and
  file descriptors before/after each burst (not peak/steady-state usage).
  No retry hides an error. Real kernel drops must be positive for lossy profiles.

This is a characterization/gate for real existing engines, **not an
end-to-end test of the new Smart Fallback controller yet**. It does not measure
real YouTube playback or internet conditions. A failed high-loss run is evidence
to investigate, not grounds to lower throughput/security settings or loosen
existing tests. Compare with the pinned stable build in a matched environment
before making performance changes. Production rollout remains gated on a real
two-ended authenticated standby implementation, port/socket/session cleanup,
sustained load, failback and configuration migration.
