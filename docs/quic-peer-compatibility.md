# QUIC peer-compatible stream admission

Run #100: candidate WSS 5376/5376 fresh connections; baseline 778 failures.
QUIC Balance with 3% loss: candidate 384/384 at 128 concurrent; baseline
259/384. At 5% the candidate still reset 22 connections. New server with
old client at 3%: 58 failures in 288 attempts. New client with old server
had none. The 3-second server pairing deadline accounted for these resets.

Restore legacy demand timing for older clients. A token-bound client
advertises its ability to accept server-originated bidirectional streams
once after authenticating the server. Older servers already ignore unknown
client control signals; older clients receive no new control signals.
The server checks capability under the seated-peer lock and never transfers
it to a replacement. Use a ready authenticated pool stream if available;
otherwise open a bidirectional stream on the same connection. It presents
the server TLS-bound proof before the destination is read or dialed.
No extra UDP sockets, physical QUIC connections, changed congestion
control, relaxed authentication, increased pool limit or longer local
pairing deadline. Incomplete announcements are bounded separately.

This is a candidate, not a result. Test all original matrix cells,
both mixed-peer orders under 0/1/3/5% loss (32/64 concurrent), proof
rejection, capability reset, and Race.
The native QUIC control also missed all 1920 one-second segments under
64 flows at 3% packet loss; the new admission path cannot guarantee
higher WAN throughput or playback quality. Do not publish from byte
delivery alone.
