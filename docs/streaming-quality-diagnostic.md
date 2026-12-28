# Streaming quality diagnosis after CI #80

Run #80 (`52244888804`, `e52cce6997adbd45135d953c379aed4ddf355314`) executed
real kernel netem with a 1 GiB cgroup. At the initial review TCP, TCPMux and
Camouflage jobs had finished and KCP/QUIC were still running. Findings below
are the actual recorded outcomes, not modeled or extrapolated WAN measurements.

| Carrier and scenario | v1.0.0 | Resource candidate |
|---|---:|---:|
| TCP healthy (50ms, 0% configured loss), stall summed across players | 3.341 s | 2.676 s |
| TCPMux healthy, stall summed across players | 13.632 s | 13.378 s |
| TCPMux healthy, delivered Mbps | 5.87 | 6.05 |
| Camouflage moderate (150ms, 1% configured loss), delivered Mbps | 9.74 | 1.80 |
| Camouflage moderate, stall summed across players | 88.200 s | 440.961 s |
| Camouflage severe (300ms, 5% configured loss), exact media segments | 8/16 | 0/16 |

TCP and TCPMux delivered every segment but failed the healthy playback gate;
Camouflage failed the complete media delivery gate. All three had no recorded
OOM kills and completed 192/192 segments at the 32-stream + 640 MiB reserve
level. These failures are a release blocker pending explanation. No assertion
is removed or changed to make the tests green.

## Confounding factors to separate

* Repository comparison against v1.0.0 shows **no first-engine production
  source changes**. Only Camouflage UDP relay/reply-framing production code
  differs. TCP streaming does not directly execute those UDP paths. This is
  evidence against simply attributing all observed differences to the new
  allocation work, not proof that there is no indirect regression.
* TCPMux's original bare TOML uses the existing 64 KiB default stream window.
  At 100 ms RTT that window bounds one stream to roughly 5.2 Mbps. The UI's
  existing Turbo preset uses mux v2 and a 2 MiB stream window. Test both
  **without changing any default or user's current server configuration**.
* #80 used one long-lived engine pair across profiles and installed the first
  impairment after the readiness exchange; reordering, queue history, pool
  state and congestion-window differences can confound comparisons. The
  nominal loss is configured, not a measurement of total qdisc drops. The
  original receive timeout also applied per socket read, not the whole segment.
* An actual direct-origin control under identical netem is needed to establish
  whether the lab can supply the offered bitrate. A 20 Mbps fixed bitrate on
  a 1 Mbps path must stall; this does not by itself identify a code defect.

## Diagnostic mode

Run the existing manual validation on branch `experiment/streaming-diagnostic`.
This selects the diagnostic mode for the five existing streaming-quality jobs.
The original mode remains available unchanged on the resource branch. In the
new mode:

- Start a **fresh pair for each case**; configure netem before handshake.
- Use a clean control, stable 50 ms no-jitter control, and the original healthy,
  moderate and severe workloads. Measure direct TCP origin under each profile
  with the same fixture and qdisc; direct TCP is not a QUIC per-protocol control.
- Interleave baseline/candidate/candidate/baseline for healthy/moderate/severe;
  control for order and quantify stochastic variation. Record actual netem
  packet/drop/backlog counters before and after each measurement. Linux random
  loss still varies across runs; do not describe the repeats as exact traces.
- The bounded 20-second budget applies to each whole segment in diagnostic
  mode; a partial trickle cannot prolong a segment indefinitely. Record all
  incomplete delivery and fail the job. Healthy/control stalls or retries,
  corruption, incomplete segments, setup failures and OOM still fail.
- Remove the experimental 64 MiB Go soft memory target **only in diagnostic
  mode**, for both builds; keep the 1 GiB cgroup. This focuses on quality
  without imposing an artificial runtime memory constraint. The original
  memory-pressure and outage results are retained in #80; diagnostic mode
  targets the failure conditions, not a replacement for the full matrix.
- For TCPMux run the extra existing-Turbo-mux-field fixture on stable 50 ms
  and moderate, in both orders, with the same bounds. This is not a complete
  Turbo preset comparison: only its mux fields and nodelay are applied.

No engine source, wire protocol, security or production config is changed.
The additional mode is verified locally for fixture bytes, wall-clock timeout,
ABBA order and YAML/shell syntax. Actual kernel experiment still requires
GitHub-hosted disposable runners. Keep v1.0.0 installed until the comparison
is understood and the stability gate is met; do not infer real Instagram or
YouTube behavior from this virtual test.
