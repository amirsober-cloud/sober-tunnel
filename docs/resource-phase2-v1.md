# Resource phase 2: measure before tuning

Baseline `4d84ed50bbae765b4f0297dfdcd802adb78e9c4f` (v1.0.0), phase 1
`afbe4a73f165c67000a4ee7a4870c8746af8d51b`. Linux amd64, Go 1.26.12,
GOMAXPROCS=2, GOMEMLIMIT=64MiB per process (soft Go runtime target, **not**
a 1 GiB VPS or an OS memory cap). No server, sysctl, TCP buffer, protocol,
security or configuration changes. Network conditions were local loopback;
real WAN, kernel socket memory attribution and cgroup pressure remain untested.

## Matched phase 1 measurements

The Camouflage fixture runs real UDP sockets and the production association
relay with framed in-memory echo. Process RSS/CPU/heap include the test fixture.
Eight measured seconds after two seconds warm-up per level. Every packet was
checked byte-for-byte. No failures or corruption over 85,111 measured exchanges.

| UDP associations | Allocated MiB v1.0.0 / phase 1 | Median RSS MiB v1.0.0 / phase 1 |
|---:|---:|---:|
| 0 | 0.05 / 0.05 | 9.68 / 9.89 |
| 1 | 2.20 / 1.16 | 12.01 / 11.32 |
| 8 | 16.58 / 8.65 | 15.84 / 14.93 |
| 16 | 33.24 / 17.34 | 17.40 / 17.06 |
| 32 | 65.97 / 33.55 | 21.94 / 21.64 |

At 32 associations, 23,828 / 23,555 exact replies; CPU 9.64 / 9.93% of one
core, p95 0.364 / 0.348 ms, p99 1.011 / 0.988 ms, GC cycles 15 / 9.
This confirms reduced allocation churn, not a substantial reduction in host RAM.

SoberLinkPack: actual TCP binary pair with a local 64 KiB echo fixture, fixed
10 offered connections/second per worker, 12 seconds per level including 3
seconds warm-up; 10,254 measured exact replies, zero errors. CGO-disabled
build used only supported TCP, not raw carriers. Aggregate pair RSS in MiB:

| Workers | Median RSS v1.0.0 / phase 1 | Echo Mbps v1.0.0 / phase 1 |
|---:|---:|---:|
| 0 | 41.30 / 41.21 | 0 / 0 |
| 1 | 42.66 / 42.26 | 10.49 / 10.49 |
| 8 | 49.46 / 48.95 | 83.89 / 83.89 |
| 16 | 50.09 / 49.93 | 167.77 / 167.77 |
| 32 | 55.70 / 54.74 | 334.85 / 335.54 |

At 32 workers CPU 38.10 / 38.18%, p95 5.98 / 7.79 ms, p99 15.92 / 26.02 ms.
Short sequential tests cannot establish causality, but the trace guard's
32 B/op saving is not worth retaining an unproven change in the hot path.
Restore `plain/core/relay.go` byte-for-byte to v1.0.0; retain its benchmark.
The earlier rejected buffer pool stays rejected. No new first-engine runtime
change remains compared with v1.0.0.

## Small additional UDP candidate

The allocation profile identified `UDPConn.ReadFromUDP` as a frequent source
of allocations. Use the standard library value-address API and store a copy
of the first valid source address and port exactly once. Sender ownership,
malformed packets, jumbo handling, queue/backpressure, packet bytes, security
and public configuration remain unchanged. A new regression test verifies a
malformed first packet does not claim the association. Existing sender isolation,
large/small reply and half-close tests passed five race-detector repetitions.

Four same-condition microbenchmarks per build, interleaved phase1/candidate /
candidate/phase1, produced 1472 B/op and 6 allocations/op versus 1420 B/op and
4 allocations/op (about 3.5% fewer bytes and 33% fewer allocations than phase 1).
Timing ranged 16.2–19.4 versus 16.7–22.5 microseconds; no throughput claim.
Two 32-association fresh-process samples per build in reversed order:

| 32 associations | Phase 1 | Phase 2 candidate |
|---|---:|---:|
| Exact replies | 23,786 / 23,564 | 23,443 / 23,836 |
| Allocated MiB | 33.90 / 33.60 | 32.22 / 32.80 |
| Median RSS MiB | 19.90 / 19.93 | 20.38 / 19.91 |
| CPU (% one core) | 10.52 / 15.51 | 12.54 / 14.18 |
| p95 ms | 0.384 / 0.807 | 0.503 / 0.705 |
| p99 ms | 0.871 / 3.413 | 1.553 / 2.260 |

94,629 exact measured replies, zero errors, no consistent system-wide gain or
latency regression in these short samples. Keep only as a candidate for the
full integration and longer pressure/quality tests; do not infer a production
speed improvement. Compared to v1.0.0's measured UDP echo 2880 B/op and 7
allocations/op, the combined candidate is about 51% fewer allocation bytes
and 43% fewer allocation events, not half the total server RAM.

## Reproduction and release gate

The opt-in Linux fixture uses an entirely local UDP socket and net.Pipe; the
address in packet headers is documentation-only and never contacted. Run the
same test file on the chosen baseline and candidate, sequentially and in
reverse order, with no concurrent build. It records measurements rather than
using noisy timing/RSS as CI pass/fail assertions.

```sh
GOMAXPROCS=2 GOMEMLIMIT=64MiB PHASE2_SECONDS=8 \
  go test -count=1 -v -timeout=2m ./engines/camouflage/internal/ingress \
  -run '^TestPhase2UDPResource$'
go test -run '^$' -bench '^BenchmarkUDPAssociationEcho$' -benchmem -count=5 -cpu=2 \
  ./engines/camouflage/internal/ingress
```

Before deploying a release, use the existing Linux AMD64/ARM64 validation with
rollback and security tests, then compare on dedicated matched 1–2 GiB test
hosts or isolated runner cgroups. Sample total RSS/PSS, kernel socket memory,
CPU, throughput, loss, p95/p99 and reconnects at idle/1/8/16/32 flows with RTT
50/150/300 ms and loss 0/1/5%. Do not constrain live host TCP buffers or change
network or encryption parameters without clear evidence of benefit and no
quality regression. This phase does not demonstrate WAN or production gains.
