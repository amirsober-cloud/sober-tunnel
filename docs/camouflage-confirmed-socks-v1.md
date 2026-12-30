# Experimental destination confirmation for SOCKS TCP

The existing SOCKS TCP CONNECT reply confirms allocation of a logical tunnel
stream, not completion of the egress TCP dial. That can mislead a client when
the destination refuses the connection or is blocked by existing target policy.

This isolated experiment adds a distinct confirmed TCP stream type. The
ingress asks for a destination result, and sends SOCKS success only after the
authenticated egress has successfully completed its existing vetted dial.
A failure, malformed status, missing status, or timeout becomes a SOCKS general
failure. No retry of a confirmed request as a legacy request is allowed.
The confirmation byte precedes any destination payload, including server-first
protocols; all temporary deadlines are cleared before relaying payload.
The egress's target restrictions and authentication remain unchanged.

## Compatibility and opt-in

Existing configurations and old/new mixed versions continue to use the legacy
stream format. This prototype is **off by default**. The isolated lab enables
the experimental hub-only node field `confirm_tcp_connect` after both endpoints
have the candidate implementation. With it enabled, each authenticated TCP
physical session must positively confirm capability before being admitted.
A missing or ambiguous response (including an older egress) never silently
downgrades to the legacy format. No UDP changes, periodic capability polling,
or extra physical connections are introduced. Resume mode is intentionally not
supported by this experiment; the combination is rejected. No existing config,
panel, release, or running server is migrated. Do not enable this experimental
setting in production or carry it into a downgrade until separately reviewed.

## Quality gate

True destination confirmation adds initial handshake latency (potentially about
one tunnel round trip plus destination connection time), not a per-payload
delay. Comparing a confirmed reply to the old local-only reply is not an
equivalent measurement of target readiness: measure end-to-end echo latency
and sustained transfer separately. The isolated lab measures baseline,
candidate with the option off/on, and both mixed directions, at 0/1/3/5% loss
with 32/64/128 fresh connections and 32 sustained streams. Network impairment
applies only to the isolated inter-engine port. It validates real destination
refusal, unchanged private-address blocking, byte-exact relay, and strict
rejection of a legacy peer. No WAN service, external endpoint or production
traffic is probed. Review all metrics and compatibility before deciding whether
to enable the feature; successful CI is not a guarantee of production quality.
