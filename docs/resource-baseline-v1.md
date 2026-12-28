# Resource baseline and first optimizations (v1.0.0)

Baseline: `4d84ed50bbae765b4f0297dfdcd802adb78e9c4f`, Linux amd64,
Go 1.26.12. Measurements use local isolated traffic, not production WAN or a
1–2 GiB VPS. Allocation bytes per operation are not resident RAM.

| Measurement | Baseline | Candidate |
|---|---:|---:|
| SOCKS UDP reply, 1350-byte payload | 1408 B/op, 1 alloc/op | 0 B/op, 0 alloc/op after warmup |
| UDP association echo, actual UDP socket and tunnel framing | ~2880 B/op, 7 alloc/op | ~1472 B/op, 6 alloc/op |
| Plain TCP short relay, 32 KiB copied and checked | 16416 B/op, 5 alloc/op | 16384 B/op, 1 alloc/op |

The UDP response scratch is per association/direction and only retained if its
capacity is at most 8 KiB; large replies still work but do not expand retained
reply scratch. Sender pinning, oversized IPv4 reply drop, queue depth, packet
framing and configuration are unchanged. The Plain TCP relay now avoids
constructing trace log arguments when trace is disabled; the 16 KiB read size,
traffic accounting, half-close, and trace output when enabled are unchanged.

## Rejected experiment

Pooling the Plain 16 KiB TCP relay buffers eliminated allocations in the
synthetic benchmark, but the real loopback binary comparison was worse in
resident memory and tail latency. At 32 workers with fixed offered load and
reversed order, two 18-second samples per build (both directions of traffic
counted) gave median RSS approximately 53.36 / 58.33 MiB for baseline/pooled
candidate. Median p95 latency was 5.07 / 13.28 ms. All measured exchanges were
byte-exact with no errors. This experiment was removed; no relay pool is added.
Short tests are noisy and do not demonstrate maximum throughput.

After removing the pool, a final 18-second, 32-worker comparison completed
4,320 / 4,318 byte-exact round trips with zero errors. Echo rate was 335.54 /
335.39 Mbps; CPU 36.21 / 36.90% of one core, RSS median 52.36 / 55.15 MiB,
p95 5.01 / 6.86 ms, p99 17.69 / 18.82 ms. The sample does not establish a
whole-process performance gain; the accepted change is limited to removing
unneeded disabled-log allocations.

## Reproduction

From the workspace root, compare identical harnesses on the baseline and
candidate in reverse order, with no concurrent compilation or benchmark. For
baseline `BenchmarkSocksReply`, call `BuildSocksUDPHeader` rather than the new
reusable helper. For UDP association and Plain TCP relay, use the same test
files on the unmodified baseline.

```sh
go test -run '^$' -bench '^BenchmarkSocksReply$' -benchmem -count=5 -cpu=1 ./engines/camouflage/internal/tunproto
go test -run '^$' -bench '^BenchmarkUDPAssociationEcho$' -benchmem -count=5 -cpu=2 ./engines/camouflage/internal/ingress
go test -run '^$' -bench '^BenchmarkPlainShortRelay$' -benchmem -count=5 -cpu=1 ./engines/soberlinkpack/internal/plain/core
go test -race ./engines/camouflage/internal/{ingress,egress,tunproto} ./engines/soberlinkpack/internal/plain/{core,client,server}
```

Before releasing, run the existing integration, security, sustained traffic,
and failure/recovery tests on Linux AMD64 and ARM64. Measure both engines on
matched actual 1–2 GiB hosts at idle and under 1/8/16/32 concurrent flows, with
throughput, RSS, CPU, kernel TCP memory, p95/p99, loss and reconnect counts.
No system-wide TCP/sysctl parameters or configuration defaults are changed.

See [phase 2 measurements](resource-phase2-v1.md) for the subsequent evaluation and conservative restoration of the original Plain relay.
