# Engine lifecycle audit: bounded initial setup

Based on the exact v1.0.4 tag. Narrowly scoped Camouflage fixes, with no wire format,
authentication, pairing limit, keepalive, transport configuration or established
payload relay timeout change.

* Camouflage egress bounds the stream-type and initial TCP target or speedtest
  metadata read to one 15-second deadline. UDP clears that deadline after its
  type byte; TCP/speedtest clear it after their initial metadata. Resumable
  streams retain the registry's existing bounded handshake and clear it before
  attachment. Incomplete metadata ends the affected logical stream; an
  established relay does not inherit the header deadline.

The audit also found false SOCKS success before the destination is dialed;
that optional behavior remains separate. The ingress accept loop is corrected below.

Regression tests include partial stream metadata, TCP deadline
clearing, and a UDP association delivering correctly after its initial deadline.
Compare both engines against pinned v1.0.4 in isolated CI with packet loss,
bidirectional mixed versions and sustained TCP transfers.

## Local SOCKS listener failure lifecycle

The ingress listener previously retried every Accept error immediately, unlike
the egress listener. A permanently closed listener could spin indefinitely;
repeated descriptor-exhaustion errors could also consume a CPU core.

The local ingress loop now stops on net.ErrClosed (including wrapped errors)
and retries other failures with the existing egress schedule: 5 ms, doubling
to at most 1 second. A successful Accept resets the delay immediately. Normal
connections are dispatched exactly as before. No connection protocol, binding,
authentication, pool limits, or established-stream lifetime is changed.

Regression tests inject descriptor-exhaustion errors without exhausting real
file descriptors, assert the retry cap and reset, dispatch 128 healthy accepts
without a wait, and close a real loopback listener after a successful Accept.
The integrated candidate also retains on-demand security reports and wallet
removal; confirmed SOCKS destination acknowledgement remains a separate
experiment and is not included in this candidate.

## WSS idle deadline deferred

The ordinary HTTP idle-timeout experiment is excluded from this candidate.
The entire SoberLinkPack server transport directory is restored to the exact
v1.0.4 source; the idle-specific test is excluded too. The earlier observation
of idle HTTP sockets is not considered resolved by this candidate. Matched
random and fixed-ordinal loss experiments showed inconsistent latency tails;
validation is required against v1.0.4 before any release. The v1.0.5 release
candidate retains this exclusion; creating a validation branch does not
publish or activate a release.

## Final diagnostic evidence (2026-12-31)

The test-only workflow run 53019144840 compared independently validated fixes
against v1.0.4, and compared the same baseline against itself. The ten paired
trials completed all 230,400 WSS transfer segments and all 5,120 TLS checks.
One direct TCP control timed out (115,177 of 115,200 control segments).
The 7,680 correlated first exchanges had 224 delays over one second; 204 of
those had positive pre-TLS kernel TCP retransmission counters. All 204 had
TCP establishment stages of at least one second. The 3,840 clean-path first
exchanges had no initial retransmission. All ten controlled single-packet
SYN and SYN-ACK drop calibrations detected retransmissions. These results
support initial network retransmission as the predominant cause of the
observed connection-start delay, not proof that all delays or stalls are
network-induced. They do not prove absence of all engine bugs. WSS idle
handling remains deferred; no diagnostic instrumentation is included in
release binaries. Final uninstrumented release-candidate validation remains
required before publication.
