# Real Fail2Ban monitor pressure lab

This branch is test-only on the #116 monitor candidate. A GitHub-hosted Docker
container is disconnected from the network and runs both actual tunnel engines,
the candidate panel and a real Fail2Ban daemon. Three test jails contain only
reserved documentation addresses; a no-op action executes no firewall commands.
No production server, credentials, Telegram API, or third-party target is used.

Each of four matched phases (idle/burst/burst/idle) runs 64 long-lived WSS
streams and 32 Camouflage streams, with 40 byte-verified 32 KiB segments per
stream. During burst phases, 64 authenticated concurrent panel API requests and
one warm read exercise the real cache. A separate process invokes the actual
jail-only function used by the bot; the notification gate and cooldown are
covered by #116, not by a live Telegram send. The real daemon must see only
one batched client process for the panel and one for the separate process (four fixed status requests each) despite
the concurrent reads. No commands are expected in idle phases.

Capture each phase's application p95/p99, late (>1 s) segments, errors,
total cgroup CPU and peak memory. A repeated material latency increase or an
increase in late segments fails the test. Report raw values, not just green
status. The journal inside the container is not a production journal and the
loopback lab does not establish WAN, DPI, or production performance.
