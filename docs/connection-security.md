# Connection security

The default tunnel policy monitors credential failures. It does not install
firewall rules. Existing sessions keep their own lifecycle. A normal service
restart during an upgrade can interrupt traffic. The prototype requires a
coordinated upgrade and a separate shared key as described in the README.

## What is limited

The prototype server and Camouflage egress each allow 256 pending handshakes
and 128 per exact IP. Starts refill at 512 per second overall and 128 per second
per IP with bursts of 512 and 256. Camouflage shares these budgets across its
mimic ports and allows 128 concurrent decoys. Under overload a new connection
can be refused even for a legitimate client behind a shared address.

BackPack listeners using the pre-auth gate retain their default 128 per host
and 1024 overall (IPv6 grouped by /64). New attempts refill at 512 per second
with a burst of 1024. Recently proven hosts share a separate reserve of 512
pending connections, 1024 starts per second and a burst of 2048. Every peer
must still authenticate. These limits apply at application admission and
cannot protect upstream bandwidth or transport work before accept.

Camouflage remembers the last 50,000 accepted nonces and salts per process
for up to 24 hours. Capacity replaces the oldest record. Restart clears the
history. Replays produce a separate event and never count as a bad password.

## Local security dashboard

In the web panel, open **Settings → Security → Security dashboard → View report**.
The terminal path is **Web Panel → Security Dashboard**. Only panel admins
can fetch the report. It reads the local server on demand and shares results
for 15 seconds. The dashboard does not change policy or firewall rules.

The report samples up to 1,000 recent tunnel and mimic journal entries from
the last 24 hours. It groups the latest 20 combinations of address, event,
protocol and port. Times are UTC. A block event records a past decision.
Only the separate Fail2Ban counts refer to currently banned addresses.
Unavailable counts mean a jail is missing or could not be queried.
Log sampling and rate limits can hide events, especially on busy servers.

## Choosing the policy

Set `SOBER_AUTH_MODE` in the relevant engine service environment before its
next restart. Unset or unknown values use monitoring. Keep monitoring on
shared carrier networks and behind proxies until the source addresses and
normal reconnect patterns are known.

| Mode | After 10 classified failures in a 60-second window |
| --- | --- |
| `monitor` | Report the threshold only |
| `throttle` | Allow one new attempt per second for 60 seconds |
| `block` | Refuse new attempts for 60 seconds |

State is local to the process and keyed by socket IP, local port and protocol.
The table holds 4096 keys. At capacity new sources stay subject to admission
limits but do not get a new failure counter until space becomes available.
Retries do not extend a block. The panel retains its own five-attempt,
ten-minute policy with separate browser and bearer counters.

The policy covers BackPack TCP, TCP mux, UDP's TCP control connection,
QUIC control announcements, plain WebSocket peer proofs and Camouflage
TLS proofs. A misconfigured token or certificate can cause a bad proof.
No forwarded HTTP headers are trusted. SSH decoy traffic, ordinary HTTP,
raw UDP, malformed handshakes, incomplete reads and disconnects cannot
reliably establish a wrong credential. KCP mismatches are diagnostic only.
The prototype uses mutual TLS and admission limits independently.

## Optional Fail2Ban integration

Events go to stderr with UTC timestamps. Only normalized addresses, numeric
ports, fixed event names and protocol identifiers enter the security log.
Output is rate limited and only the first ten failures per counter window
are reported. Event counts are therefore a lower bound during overload.

The [sample jail](../configs/fail2ban/jail.d/sober-tunnel.conf) is disabled.
It targets one TCP listener. Route only raw security lines from that trusted
service into a root-controlled log with rotation. The sample path is
`/var/log/sober-tunnel-security.log`. The application does not create that file.
Set the port in both the filter and the jail to the listener port. Copy them
to the corresponding Fail2Ban directories and test the actual log before
enabling. The sample filter ignores QUIC, diagnostic events and replay events.
Firewall bans may affect every user of the address including established
connections. Avoid combining a firewall ban with application enforcement.

From the repository root, the sample should yield two matches and three misses.

```sh
fail2ban-regex configs/fail2ban/samples.log configs/fail2ban/filter.d/sober-tunnel.conf
```
