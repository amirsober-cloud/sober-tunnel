# Streaming continuity lab (test only)

Compare v1.0.0 `4d84ed50bbae765b4f0297dfdcd802adb78e9c4f` with resource
candidate `b9880adb4233d48360a2311b48a49c2da8e26e06`. The traffic is synthetic
segmented media, not actual YouTube, Instagram or external internet traffic.
No production defaults, configuration or runtime code were changed.

## Local model results

Linux amd64, Go 1.26.12; SoberLinkPack actual TCP pair; Camouflage actual
SOCKS ingress with the existing TLS/multiplexer test content fixture (not the
full egress destination forwarding path). A loopback proxy modeled 50/150/300
ms RTT, jitter and retransmission delays for 0/1/5% packet loss, a 3-second
pause, forced close/reconnect and 32 streams. This was **not kernel packet
loss** or a real 1 GiB VPS. Go's 64 MiB soft runtime memory target was used.
The player requested one-second synthetic segments at 5 and 20 Mbps, with
three seconds of starting buffer and approximately four seconds ahead;
32-stream stress used 2 Mbps each. Segment data was checked byte-exactly.

| Engine | Scenario | v1.0.0 segments / expected | Candidate segments / expected | v1.0.0 / candidate playback stall time (summed across players) |
|---|---|---:|---:|---:|
| SoberLinkPack TCP | healthy 50 ms | 16/16 | 16/16 | 0 / 0 s |
| SoberLinkPack TCP | moderate 150 ms, 1% modeled loss | 32/32 | 32/32 | 0 / 0 s |
| SoberLinkPack TCP | severe 300 ms, 5% modeled loss | 16/16 | 16/16 | 0 / 0 s |
| SoberLinkPack TCP | 3 s pause | 40/40 | 40/40 | 0.90 / 0.83 s |
| SoberLinkPack TCP | forced close | 20/20 | 20/20 | 0 / 0 s |
| SoberLinkPack TCP | 32 concurrent | 192/192 | 192/192 | 0 / 0 s |
| Camouflage ingress | healthy 50 ms | 16/16 | 16/16 | 0 / 0 s |
| Camouflage ingress | moderate 150 ms, 1% modeled loss | 32/32 | 32/32 | 0 / 0 s |
| Camouflage ingress | severe 300 ms, 5% modeled loss | 16/16 | 16/16 | 0 / 0 s |
| Camouflage ingress | 3 s pause | 40/40 | 40/40 | 2.09 / 2.47 s |
| Camouflage ingress | forced close, strict 3 quick tries | 15/20 | 15/20 | incomplete, not a quality pass |
| Camouflage ingress | 32 concurrent | 192/192 | 192/192 | 0 / 0 s |

Initial forced-close test used just three attempts with 200 ms backoff; both
Camouflage versions ran out of attempts before the pool replenished. Retest
with up to 20 seconds of retry opportunity, 500 ms backoff, reversed build
order: **20/20 for both versions**, 9 retry events each, no modeled stalls,
affected segment completion about 2.20 seconds in both. That is not a claim
that all internet interruptions will recover in 2.20 seconds. 1,254/1,264
segments in the first matrix and 40/40 in the recovery retest; no corruption
observed. No new failure unique to candidate identified, but true TCP loss,
real mobile internet and sustained WAN performance remain unknown.

## Kernel test

`streaming-quality` in the manual Validate v2 integration workflow builds
both revisions with the same settings. Five independent disposable Linux
runner jobs cover SoberLinkPack TCP, TCPMux, QUIC, KCP and Camouflage with
actual engine pairs. The script refuses to run without a root network
namespace containing only loopback and no default route and a 1 GiB cgroup
v2 limit. It uses a local documentation-only origin IP for the Camouflage
fixture. No internet endpoint is contacted by the running tunnel workload.
Netem filters match only the outer tunnel port and IP protocol; a shared
100 Mbps queue applies the configured per-direction delay/jitter and loss,
plus 3/5-second total packet blackouts. The 32-stream scenario reserves 640
MiB in a bounded fixture process in the same 1 GiB cgroup to emulate other
services. It records exact segments, retry counts, startup, player stalls,
segment tail latency, effective download rate, pair RSS/CPU, cgroup current
memory peak and socket memory. OOM, corrupted or incomplete segments and
healthy-path retries/stalls fail the job; stalling under severe conditions
is recorded for review rather than automatically deemed a code regression.
Real kernel netem and cgroup execution require the hosted CI environment;
local checks validate syntax, the fixture content and the command sequence,
not the actual qdisc effects. These are short fixed-bitrate tests, not
adaptive real-client streaming certification or a guarantee of no lag.

Local harness smoke (no qdisc or cgroup enabled): the final deterministic
content fixture completed 16/16 segments each over actual TCP, TCPMux, QUIC
and KCP candidate binary pairs (64/64 total, zero retries and stalls). The
real Camouflage pair and all impairment profiles remain to be checked in CI.
