# Integrated engines

Both source trees are included so a checkout contains the complete product.
Both modules use this distribution's repository namespace. Original authors,
source snapshots, and license information are recorded in the [project NOTICE](../NOTICE).

| Engine | Role | License |
|---|---|---|
| SoberLinkPack | Main transport engine and management panel | AGPL-3.0 + NOTICE |
| Camouflage | Independent transport engine | GPL-3.0 |

Local changes expose Camouflage as a public Go engine package and compile it into
the main sober-tunnel binary. SoberLinkPack provides the existing transport engines
and management panel; a new admin-only Camouflage section manages Camouflage
instances. There is one binary and one panel, with one process per instance.
Wire protocols remain separate and unchanged; this is a shared control plane,
not an invented claim of interoperability between their mux protocols.

The integration adds isolated config/certificate paths, configuration checks,
service management, a configuration editor, own product identity and build
scripts. Upstream installers and release workflows are reference material;
use the scripts at the repository root to build/install this distribution.
Do not run upstream install.sh to install the combined product.

The product's GitHub release target is amirsober-cloud/sober-tunnel. Online
updates require its own signing key stamped at build time. Upstream release
keys and binaries must never overwrite the combined product.

Selected upstream v2.2.0 fixes (source listed in the project NOTICE) are backported into the plain
transport engine: bounded UDP flow queues and lifecycle, mux slot recovery,
non-blocking pool shrink, and validation of empty WebSocket control messages.
The full upstream release is not imported; existing wire and config defaults
remain unchanged. Upstream license and attribution continue to apply.

A second set of fixes from the same upstream v2.2.0 release bounds KCP output
pacing after abnormally long RTT measurements, confirms a newly negotiated
L3 session even when traffic is idle, and accepts both boundary ports in
explicit Plain mappings. The Plain WSMux/WSSMux data dialer also reuses
Sober's existing HTTP upgrade boundary reader, preserving coalesced mux
bytes without relying on Gorilla's private internals. Wire defaults,
Camouflage, and the original upstream licenses remain unchanged.

A third set of fixes from the same pinned upstream v2.2.0 source
preserves directional EOF through TCP relays, smux and WebSocket relays
(including connection limits), keeps existing mux version settings when
editing presets or applying legacy setup links, and corrects repeated panel
event listeners and false healthy-DNS diagnostics. Mixed-version tests cover
the combined distribution's supported transports; the supported carrier and
encryption matrix and the distribution's preset tuning are unchanged.
Connection-state changes also wake the existing metrics collector, rather
than leaving its on-disk snapshot stale for a full interval. The locally
implemented native traffic accounting is retained.

The Camouflage integration additionally pins each localhost SOCKS UDP
association to its first valid sender, drops overlarge SOCKS UDP replies
without closing that association, and refuses unadvertised authentication
methods. Ordinary TCP relays now propagate the existing Yamux FIN in both
directions without discarding a response or changing the wire protocol.
