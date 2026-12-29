# QUIC stream admission and quality lab

#99 showed 57 candidate and 59 stable QUIC Balance application resets at
3% configured packet loss, all matched by server-side 3-second pairing
timeouts. WSS candidate passed 5376/5376 fresh connections; its stable
control had 827 failures. QUIC Turbo completed transfers but all 1920
sustained segments missed the one-second application deadline.

QUIC previously requested the next stream only when the pairing loop
reached the next TCP socket. Request once at admission instead, as WSS
already does, and retain bounded demand when the existing stream cap
is full. Preserve the same three-second server deadline, client cap,
TLS authentication, congestion controller, physical connection count,
and configuration. Existing peers still understand the same signals.

This targets admission timeouts, not physical path capacity. Do not
increase the data rate by bypassing congestion control. Compare a
certificate-verified native single QUIC connection with both actual
engine builds, with the same kernel impairment, profile and transfer
sizes. Measure sustained 16/32/64 flows and verified application TLS
during ongoing load, as well as after load. The 64-flow test requests
about 33.6 Mbit/s of bidirectional payload at a one-second cadence.
If the native control also misses deadlines, report the capacity limit,
not a fictitious implementation regression. Never interpret tests with
only byte delivery as proof of latency quality. Do not ship until
candidate resets, regressions, recovery, security and migration are
reviewed.

Mixed v1.0.2/candidate server-client combinations are tested under 3% loss
with 32 and 64 concurrent connections, because a staged update must not
regress the old client.
