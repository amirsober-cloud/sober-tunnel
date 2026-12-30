# QUIC pairing timing diagnostic — experimental, never publish this branch

#107 compared identical v1.0.3 settings: 131 baseline failures / 8064 attempts,
52 candidate failures / 8064; mixed new client 36 / 8064. All failures on
Balance at 128 concurrent flows under 3–5% outer packet loss. Native QUIC
also delivered almost all 64-flow streaming segments late at 3%, so delivery
alone is not a quality gate.

This diagnostic forks #107 and does not change the pairing algorithm, timeout,
stream/connection ceilings, TLS, transport protocol, congestion control or
production settings. It uses only an isolated loopback network namespace.
The local logs are enabled only by SOBER_QUIC_PAIR_DIAG=isolated. No
credential, address, traffic content or user data is collected by these
measurements. Do not merge this instrumentation into a release.

- Server: queue residence, ready stream count at dequeue, wait until first
  stream, address announcement time, attempts, total age. Distinguish an
  expired local queue entry, absence of an available stream before deadline,
  and a stream/announcement path that fails to pair after at least one attempt.
- Client: demand age from receipt to launch/expiry, reservation attempts,
  OpenStreamSync duration and announcement write duration. A successful
  announcement write measures local completion, not arrival at the server.
- Aggregate count, p50, p95 and max per burst/sustained phase; logs can lag
  a phase boundary, so use totals as well as stage-local counts. Empty ready
  is a channel length snapshot, not an exact reservation count.
- Compare 32/64/128 new flows, 16/32/64 sustained at 3%, TLS inside load,
  native QUIC and direct TCP controls. Repeat Balance 3% and 5%.
- Main, WSS, Camouflage and the successful overhead candidate are untouched.
  No release or rollout based on this experiment. Distinguish waiting for
  streams from native transport throughput; repeat matched tests without
  instrumentation before approving a real fix.
