# Compatible, seat-scoped QUIC pairing overlap (experiment)

#109 improved ordinary presets from 423 to 36 failed flows but the new
server with an old client could regress: pool=1 had seven failures even
on the clean path. Do not ship unconditional server worker expansion.

This candidate restores the normal four-or-fewer generation workers. A
new client with a configured pool of at least four, after checking the
existing TLS-bound server proof, sends one explicit capability byte on
the authenticated control stream. A bound new server can add at most
four seat-scoped workers, once per control claim. An old client, a client
with pool<4, or an unbound claimant cannot activate the lane. An old
server ignores an unknown authenticated client signal in its existing
control loop. The server sends no new signal in return. No new
authentication fallback, stream reservation limits, deadlines, user
slots, packet controls, or changes to WSS/Camouflage.

Extra requests use a separate seat-local bounded queue, not the next
peer's queue. Seat replacement cancels and joins the extra workers before
the new peer can publish streams; unpaired sockets return their admission
slots. Existing relays retain their previous lifetime. Tests exercise
actual capable→old→capable reseating with an unchanged forwarded port,
worker count and cleanup, constrained pool, and both rolling-upgrade
directions, against pinned v1.0.3.

Mixed old-client losses at 3–5% are inherited unless proven otherwise:
an old client cannot retain requests it was written to discard. Do not
pretend this change repairs an old binary. It removes the additional
scheduler regression, if matched data establishes that. Do not ship
while real high-load/streaming or compatibility tests show a repeatable
regression. This is experimental and not a release or deployment.
