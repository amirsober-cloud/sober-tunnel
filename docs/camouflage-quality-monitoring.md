# Camouflage passive quality monitoring (experiment from v1.0.1)

This phase separates **local service availability**, **new-stream pool admission**
and **carrier observations**. It does not change config defaults, authentication,
wire framing, socket selection policy, dial pacing, packet padding, retry timing,
or existing stream behavior. No probes or test flows are added to the live
network. Current production v1.0.1 remains unchanged until separately validated
and released.

## What is published

The existing mode-0600 instance `.traffic.json` retains sent, received, daily
totals and the legacy hub nodes/offline fields. An additive `hub.quality` object
is sampled by the existing five-second hub health loop. Each configured exit
alias has separate TCP and UDP sub-pool counts: active, draining, configured
minimum, local stream admission successes/failures, observed post-warmup
zero-live-pipe episodes, completed recoveries and last observed refill duration.
Counters are per process; initial warm-up is not an interruption. This timing
starts at local observation of an empty active pool, not at a remote Internet
outage. It measures the availability of NEW streams, not uninterrupted playback.
A pipe draining existing streams does not count as capacity for new admissions.

The existing Linux TCP_INFO samples provide smoothed carrier RTT and variation,
and out/retransmitted segment deltas. Only recent samples with outbound progress
can provide RTT; retransmission ratios require at least 128 outgoing segments
and use the existing observation interval. Retransmissions may include repeated
retries and are **not a packet-loss percentage**. Neither RTT nor RTT variation
is guaranteed to equal client-to-destination Real Delay or application jitter.
Fresh weak pipes use the existing quality classification (no changed thresholds).
The dedicated UDP sub-pool reports availability and admission counters;
it does not report fabricated UDP loss/RTT measurements.

No IP addresses, destinations, payload, tokens, keys, user traffic contents,
or newly collected customer identifiers are in the quality snapshot. Alias is
an already configured label visible to the administrator. The file is local
and private; the panel and existing bot consume it using the existing manager.
No per-packet instrumentation, new poller, or extra TCP_INFO syscall is added.
A healthy service with surviving UDP but empty TCP is no longer presented as
fully healthy. Stale, unsupported or legacy observations are explicitly unknown.

## Panel and Telegram

- Camouflage instance: each node shows TCP/UDP availability and admission
  telemetry, passive TCP metrics when present and last local refill time.
- Overview: aggregates only fresh reporting hubs; service-running count remains
  separate from sub-pool health. A hub without fresh data is not assumed healthy.
- Telegram: instance status includes aggregate counts and passive metrics;
  existing 30-second episode debounce warns for unavailable TCP and/or UDP pools
  and independently for sustained weak TCP observations. Missing/idle samples
  do not prove recovery. Old-engine aggregate health remains readable; it
  cannot clear a previously confirmed individual-pool warning.
- Exits are not hubs; hub-only quality is not fabricated on an exit.

## Validation

Test split-pool availability, missing/stale/legacy JSON, passive sample
expiry and no additional reader calls, observed refill, counters, bot warning
debounce and clear-on-evidence, and real panel rendering; compare the exact
v1.0.0 known-bad binary with the candidate using the existing isolated manual
recovery test. Run the new `quality_recovery` option or existing
`branding_soak` on any experiment ref. The disposable test verifies real local
snapshot publication after the measured burst. Keep actual field playback
checks separate: fixed resolution, matched client/ISP, same route settings and
record new-stream errors, video stalls and reconnects.
