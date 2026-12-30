# QUIC bounded pairing overlap experiment

This candidate deliberately forks #107 (client demand only), not the
instrumented diagnostic branch #108. #108 had 124 candidate failures in
four repeated Balance 128-flow burst cells; 80 expired in the local queue,
44 waited for a ready stream until the absolute deadline. There were no
failed destination announcements. QUIC's native capacity under sustained
loss remains a separate limitation.

Test a second bounded lane of QUIC pairing work, twice the ordinary
worker count (maximum eight, versus four). This overlaps I/O waits.
It does not raise MaxConnections, local channel size, client stream
reservation ceiling, pairingTimeout, network packet size, keepalive, or
change credentials, TLS, on-wire messages or congestion control. Other
transports keep the ordinary worker count. Each already-admitted flow
continues to request and pair via the same loop, with existing release
and cancellation behavior. No speculative stream requests on admission.

This is a candidate, not confirmation of a fix. Test real pinned v1.0.3
and both upgrade orders with the same load and packet loss. Include repeat
clean measurements and repeated Balance 3/5% loss, and deliberately test
the constrained pool=1 configuration to identify old-client incompatibility.
The mixed server direction is now a hard gate, not folded into the
known-failing baseline diagnostic. Assert actual pairing worker count
in the process log. Compare both delivery and latency, including native
QUIC, sustained segments and TLS under load. A regression in a constrained
pool is a blocker even if preset tests succeed; do not ship a new
protocol or weaken timeouts to hide it. All tests are disposable.
No production deployment or release from this branch.
