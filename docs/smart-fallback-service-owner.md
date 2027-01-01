# Smart Fallback phase 3: stable TCP service owner (experimental)

Based on v1.0.5. This branch is a deliberately isolated lifecycle prerequisite,
not an activated Smart Fallback feature. Existing configured tunnels, engine
transport paths, wire formats, credentials, update/install paths and deployed
services are unchanged. The earlier paired draft wizard is not rebased here.

The previously validated controller chooses a route only after a continuous
failure or recovery window. The new TCP service owner is the only service
listener, restricted to loopback in this phase. It admits a single route,
whose private upstream endpoint is validated and whose authenticated service
probe must succeed immediately before admission. It never gives ownership to
the alternate route while old sessions are present. It keeps the service
socket bound through a transition rather than repeatedly closing and opening
the listening port. During a drain gap new connections are explicitly closed,
not silently routed to either path. Existing sessions can complete; TCP
half-close is preserved. Session and dial bounds are explicit. A deadline or
uncertain cleanup aborts remaining local sessions and faults the owner, rather
than automatically starting a second route. Explicit close cancels and joins
all admitted sessions, stops accept, and releases the service port.

The controller depends on authenticated observations collected at the stated
cadence. Neither a TCP open nor a configured route proves application health.
The isolated WSS test performs a certificate-verified application echo with
unpredictable payload through each real pair; it stops and restarts the
primary peer, verifies the failure/recovery windows, checks 128 concurrent
exchanges per burst, and verifies that the inactive route receives no
application admissions. A held connection can finish during failback. The
owner contract has separate race, half-close, timed cleanup and exclusive
binding tests.

Still required before any operational release: two-ended authenticated
activation and generation/reconciliation, cold standby coordination without
running an idle backup continuously, real public service mappings including
multiple ports, UDP and Direct separately qualified, draft integration, panel
and Telegram visibility, migration/rollback, measured sustained high-load
and isolated simulated packet-loss tests. A full peer outage may terminate
existing sessions. No seamless migration or production availability claim.
