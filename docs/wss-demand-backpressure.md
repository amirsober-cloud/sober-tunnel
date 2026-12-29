# WSS/WS deferred pool demand

Run #98 reproduced connection resets on the released v1.0.2 and candidate.
At 128 connections with zero loss WSS succeeded on 221/384 baseline, 227/384
candidate. All direct TCP controls succeeded. QUIC at 3% loss delivered all
1920 sustained segments in both versions, but every segment missed a second.

The WS/WSS client had a concrete demand-loss mechanism: a control message
started a dial worker, but beginPoolDial discarded it if the idle+pending
reservation ceiling (64 with Balance) was reached. It did not remember the
request after a reservation became available. Under a burst the server still
had accepted sockets waiting, which may expire at the existing 3s pairing
deadline. The experimental fix retains bounded, expiring requests within one
authenticated generation. It preserves the socket/dial ceiling, pool shrink
policy, deadline, authentication, TLS and wire bytes; no extra network probes.
It does not retry failed TLS authentication or enlarge the idle pool. Unit
tests exercise capacity rejection, expiry and cancellation, and race repeats.

Matched CI repeats WSS at 0/1/3/5% loss with Balance and Turbo, and QUIC at 3%
with both presets (plus clean control). QUIC runtime is unchanged pending
evidence. Each matched pair also measures verified app TLS handshakes through
a separate forwarded TLS echo target: handshake success, time past 3 seconds,
and echo latency. This is a local TLS proxy test, not the user's exact VLESS
client or a real-world latency site. The service and server settings are not
changed; only experimental CI and code. Do not release until candidate results,
resource ceilings, and connection lifecycle are verified.