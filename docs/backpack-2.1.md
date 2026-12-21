# BackPack v2.1.0 comparison

[Release](https://github.com/AminMGMT/BackPack/releases/tag/v2.1.0) · [File inventory](backpack-2.1-comparison.csv)

The inventory compares the v1.9.0 tag, the Sober engine at 03f8112 before these edits, and the supplied BackPack-main.zip (commit 9bb4a4af1ebe7ff862df57c4c42f5415d432ae79). Git compared content and modes with text line endings normalized. The boolean columns record file presence. A rename appears as a removal and an addition.

|Comparison|Files|Meaning|
|---|---:|---|
|same|843|Sober and the ZIP match, including shared deletions|
|local-only change|154|Only Sober differs from the base|
|upstream-only change|401|Only the ZIP differs from the base|
|both changed|74|Git combined differing edits without a textual conflict|
|conflict|109|The trial three-way merge required resolution|

The integrated panel now shares overlapping tunnel-list work and supports adding ports, changing the Iran address and adding backup addresses on reverse tunnels. Those actions use the existing edit API. No configuration migration runs.

## Separate Linux build

Run `bash scripts/build-backpack.sh /path/to/BackPack-main.zip` from the repository root with Go 1.26.12, unzip and the Linux libpcap build prerequisites. The script checks the archive digest. Without an argument it fetches the pinned Git commit. It compiles the original application outside go.work and checks its version before writing `build/backpack`. It does not install or start services.

The upstream executable has its own panel, /etc/backpack configuration, updater and service names. Avoid port collisions. Sober Tunnel keeps its existing signed updates, authentication, Camouflage integration and /etc/sober-tunnel configuration. The separate build does not expose upstream features inside Sober.

## Integrated panel

- Analysis measures the route to a selected endpoint and offers a copyable report. Masking is on by default.
- In Tunnels, choose Setup link to apply a trusted peer configuration. The same action is available on the first Add tunnel screen. A setup link may contain credentials and private keys. Treat it as a secret.
- Reverse offers ICMP (xDiRvs) and Experimental (Sudoku, Ledger, Tide and Chameleon). Use matching builds on both servers.
- Direct offers AmneziaWG and five kernel methods (fou-gre, gue-ipip, ipip, sit and xgre). These need Linux network administration privileges. AmneziaWG needs TUN. Kernel methods require kernel support and do not encrypt payloads.
- Appearance adds Violet, Ocean, Rose, Amber, Mint and Indigo for light and dark modes.
- AmneziaWG supplies its device counters. Kernel tunnels sample their own Linux interface. The collector retains its existing persisted totals. Device retries use a fresh baseline to avoid counting the same sample twice.

Manage includes Diagnosis history and masked reports. Assistant provides read-only MCP tools via sober-tunnel --mcp. Connection tests support history, transport selection and Gaming Mode (300 echoes at 100 ms intervals). Edit review remains outside this integration.
