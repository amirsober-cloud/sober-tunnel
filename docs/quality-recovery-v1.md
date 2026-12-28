# Connection quality phase: recovery and truthful SOCKS admission

Baseline is the production v1.0.0 commit
`4d84ed50bbae765b4f0297dfdcd802adb78e9c4f`. No resource-phase allocation changes
are carried into this branch. Keep quality and existing security behavior ahead
of resource savings. This phase targets a reproduced local admission failure;
it is not proposed as a fix for physical path capacity or all ongoing-flow loss.

## Camouflage: temporary empty pool

The old ordinary TCP SOCKS path returned success before obtaining a Yamux
stream. A request arriving while the pool was refilling could receive a
successful local handshake and then immediately EOF/reset. The UDP ASSOCIATE
path also reported success and advertised a socket before obtaining a stream.

New behavior:
- Ordinary TCP only: if there is **no live active pipe**, wait for existing
  pool admission notification for at most four seconds, at most 128 waiters
  per pool. If a live pipe exists the old fast path and three-open-attempt
  bound remain. A just-closed pipe is not considered live. Stop releases
  waiters. No additional dials, probes, periodic packets, altered gate pacing,
  increased connection caps, or recovery state on the wire are introduced.
- SOCKS CONNECT reports local success only after obtaining an actual stream;
  absence of a stream returns a standard SOCKS failure. This does not claim
  that a remote target dial has been confirmed; that protocol is unchanged.
- UDP ASSOCIATE remains fail-fast and advertises the local socket only after
  obtaining the UDP stream and successfully writing its existing stream header.
  UDP sender pinning, queues, buffers and datagram encoding are unchanged.
- Resume-capability and UDP admission do not use the new TCP wait; current
  data streams continue with the existing relay and half-close behavior.

The three new negative controls reproduced false success / premature return on
v1.0.0, then passed on the candidate. A controlled close of the last active
Yamux pipe demonstrated successful new TCP admission via the existing
watchdog after about 2.01 seconds, repeated three times; it did not require
new dialing cadence. Tests also cover the 128-waiter cap, short timeout,
shutdown cancellation, initial UDP datagram echo and TCP half-close.

## SoberLinkPack: small mux-window advisory only

Real kernel #81 demonstrated the existing 64 KiB window's limitation. At
stable 50 ms, the original fixture delivered approximately 6.2 Mbps with 5
stall events; the existing Turbo mux fields delivered 39.9 Mbps and zero
stall events across four runs. At 150 ms/1% loss, the Turbo fixture also
completed all segments without stalls in all four runs. The small receive
window gives about 5.24 Mbps per stream at 100 ms RTT before overhead.

Add a local warning for a configured small window on transports that can use
mux v2 (auto or v2 TCPMux; explicit v2 WSMux/WSSMux). No warnings for non-mux
carriers, v1 or the already larger Balance/Turbo windows. **Defaults and
existing configurations are untouched.** The warning describes a possible
flow-control limit, not a speed guarantee. Review matching peer settings
before changing production configuration; avoid broad sysctl or buffer
changes just to improve artificial benchmarks.

## Release gate

Wire framing, authentication, encryption, session lifetime/personality,
packet patterns, dial gate, timeout and persistent configuration identifiers
are not changed by this patch. Neither TCP_INFO quality heuristics nor
UDP allocation changes were imported from the resource experiments. Do not
infer immunity from DPI detection or blocking; actual network conditions vary.

Local baseline regression and candidate tests use in-memory Yamux pipes and
real local SOCKS UDP relay sockets, not real WAN. Targeted Race Detector tests
and the relevant full Camouflage packages were run. Standard Linux AMD64/ARM64
integration and security validation remain necessary before any release.
Run the existing CI including extended migration and security checks on the
new quality branch, and compare actual brief reconnect/stream delivery under
controlled interruption. Real Instagram/YouTube streaming on a test pair
remains a separate final confirmation. Do not treat 4K under a path whose
measured capacity is below the offered bitrate as a code-only failure.
