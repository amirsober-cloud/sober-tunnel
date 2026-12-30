# Fail2Ban cold-read diagnostic (isolated CI only)

Two initial matched pressure runs delivered 30,720/30,720 application
segments, but cold-burst tail latency increased on both engines. This
diagnostic separates the cost of the same authenticated HTTP traffic from
the real daemon reads, without changing production code or security limits.

Each fresh, loopback-only container has the same 2-CPU and 2-GiB limit, real
Fail2Ban daemon with no-op synthetic jails, and 64 WSS plus 32 Camouflage
long-lived streams. Six 20-second phases vary order across three independent
containers: idle twice, warm panel (65 HTTP requests, zero measured daemon
reads), cold panel (65 requests, one batch), cold bot-like process (one batch,
no HTTP), and cold panel + bot (two batches). The pre-warm occurs outside
measurement. The same 40 x 32 KiB verified segments per stream are offered
each time, no retries. Measure both full-phase and fixed three-second control
window p95/p99, lost and late (>1 s) segments. Review each repetition, not
just workflow success.

Measure persistent process CPU (whole phase and control window) and summed
sampled RSS for the two engines, actual panel, daemon and load/echo
harnesses separately using /proc. GNU time measures each short-lived
Fail2Ban client; it adds a small measurement process. RSS is not unique
memory, cgroup memory and CPU include the entire lab, and client CPU can
overlap its parent's accounting. The cold-bot variant exercises the
jail-only function without Telegram API calls; it is not the whole bot.

No production server, firewall rule, external traffic, user data or
credentials are used. A clean run proves the measurements completed,
not that the tail-latency issue is resolved. No release or runtime changes
are part of this experiment.

## Separated CPU follow-up

Use four allowed logical CPUs: two reserved by process affinity for real
engines, panel, bot-like snapshot process, Fail2Ban daemon and its clients;
the other two for the Python load generator and both echo fixtures. The Go
test harness starts with the load mask, and explicit test-only launchers
assign the server mask before engine startup. Check every persistent
process and its live threads before and after each phase. No shared CPU quota
is set; a 2-CPU shared quota would reintroduce contention across masks.
Memory is still measured as a shared 2-GiB lab cgroup and per-process RSS.
Distinct logical CPUs are not a guarantee of isolated physical cores or
host scheduling. Compare the same 18 phases to the earlier shared-CPU run.
Production code, monitor TTL, read timeout and security are unchanged.

## Separate HTTP driver follow-up

CPU affinity alone did not remove the initial test-tail spike. The daemon
and actual client used little CPU, while the Python load and echo interpreter
consumed around two seconds of CPU during the first simultaneous read.
Keep the same CPU masks and the exact phase/load data, but start a separate
HTTP/bot driver process before timing each phase. A private stdin pipe sends
the ephemeral local cookie and triggers the read; the process remains alive
until measurement finishes, allowing separate process CPU and RSS samples.
The data generator and echo no longer share their Python interpreter/GIL
with the control requests. Assert all 36 masks and all 18 control handshakes.
