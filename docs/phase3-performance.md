# Phase 3 buffer measurements

Windows amd64, i7-1355U, Go 1.26.11. Local in-memory tests compare v0.5.2 with this branch. No VPS, real network, CPU utilization or process RSS measurements.

## Memory

SecureConn construction before handshake dropped from 37,384 to 480 allocated bytes. The handshake uses a 2 KiB buffer in one direction. Each direction grows independently and retains its peak capacity. Reading a 1400-byte frame in two parts (64 and 1336 bytes) dropped from 1412 B/op and two allocations to zero after warmup.

The isolated BackPack receive scratch benchmark models first use of 32 slots. With 1400-byte datagrams the previous eager allocation used 303,104 bytes. The new implementation used 2048 bytes for one active slot and 65,536 bytes for all 32. Jumbo packets can still grow all slots. Carrier input and TUN buffers are separate and unchanged.

## Camouflage echo

Medians of five alternating runs per build. One execution slot, 500 ms per size. The observed timings do not establish a speedup.

| Bytes | Old ns/op | New ns/op | Old allocs/op | New allocs/op |
|---|---:|---:|---:|---:|
| 64 | 6610 | 6627 | 2 | 0 |
| 1400 | 8492 | 9023 | 2 | 0 |
| 32768 | 76701 | 77788 | 6 | 0 |

Four execution slots, three seconds per condition. One 64-byte echo with 1 ms sleeps, other streams continuously echo 32 KiB. Bulk counts both directions. Each pair shows old / new medians.

| Streams | p50 µs | p95 µs | p99 µs | Bulk MB/s |
|---|---:|---:|---:|---:|
| 1 | 31.7 / 29.8 | 119.5 / 113 | 212.7 / 208.9 | n/a |
| 4 | 11.6 / 11.4 | 29.9 / 27.4 | 78.2 / 76.8 | 1479.54 / 1551.18 |
| 16 | 12.5 / 13.1 | 19 / 19.4 | 62 / 47.3 | 1692.88 / 1628.10 |

Recheck 1400-byte echo and 16-stream throughput on Linux before rollout. Scheduling and CPU frequency affect these short runs.

## Reproduction

Run from the workspace root. The load test uses Windows performance counters. Run the full L3 package on Linux. For baseline comparisons use the same test harness with v0.5.2 production files and omit TestBufferGrowth, which checks the new buffer layout.

    go test -run '^$' -bench BenchmarkLocalStream -benchtime 500ms -benchmem -count 5 -cpu 1 ./engines/camouflage/internal/securestream
    go test -run '^$' -bench 'Benchmark(IdleBuffers|PartialReads)' -benchmem -count 5 -cpu 1 ./engines/camouflage/internal/securestream
    go test -tags loadbench -v -run '^TestLocalLoad$' -count 5 -cpu 4 ./engines/camouflage/internal/securestream
    go test -run TestBatchScratch -bench BenchmarkReceiveScratch -benchmem -cpu 1 ./engines/backpack/internal/tunnel/l3