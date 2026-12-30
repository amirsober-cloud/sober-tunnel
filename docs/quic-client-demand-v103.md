# QUIC client-only diagnostic on v1.0.3

Previous new-server extension introduced a clean-path throughput regression and mixed-version high-load errors. Isolate the client-side bounded pending-demand fix from d1e1ca3; the existing server pacing, single connection, stream cap, protocol and authentication remain byte-for-byte unchanged. No server-originated extension. No increased timeouts, keepalive, congestion control, or resource caps.

Compare exact v1.0.3 with candidate and both mixed pairs, 0/1/3/5% loss, 32/64/128 new flows, sustained 16/32/64 flows at 3%, concurrent TLS and native verified QUIC controls. Repeat clean load three times. Candidate and client-first failures are hard failures; unchanged legacy and native control results are preserved separately for diagnosis. Late segments and throughput must be reviewed independently of byte delivery. This is diagnostic only and must not be deployed without matched evidence.
