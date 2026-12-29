# Final matched validation (test only)

Run #101: candidate QUIC 5376/5376; mixed peers 4608/4608 at up to 64 workers; seven visible WSS cells 4704/4704. QUIC high loss still showed long completion time and late segments even in the native control.

Repeat 0/1/3/5% loss in both presets with 128-worker mixed peers and sustained mixed flows at 3%. Clean trials run three fresh namespaces, alternating baseline/candidate order. Repeat the previously unseen WSS Balance 3% cell. Exact v1.0.2 baseline; engine and production configuration unchanged.

Raw failures remain visible. Review repeated clean throughput and latency independently of successful bytes; incomplete evidence or repeatable candidate regression blocks release. This is a local isolated test, not proof of WAN playback quality.
