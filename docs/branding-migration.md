# SoberLinkPack and Camouflage: compatibility-first branding migration

This phase changes source layout and product presentation, not the transport
protocol, deployment layout, or persistent configuration format. The release
baseline is commit `10684a5b7e0804ff156c97cfa152935f8b854b94` (v0.5.8).
Do not publish from this experiment until manual validation passes.

## Names

- SoberLinkPack source: `engines/soberlinkpack`. The module is
  `github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack`.
- Camouflage retains its product name, source location and module.
- The combined package still supplies `sober-tunnel` and
  `sober-tunnel-mimic` with the same commands and binary paths.
- Original license, notice, trademark and source attribution remain intact.
  Upstream source references, release history and comparison documents are
  not product names.

## Installed state (no destructive rename)

Installed paths already use the Sober namespace: `/etc/sober-tunnel`,
`/opt/sober-tunnel`, the two executable names, and per-instance
`sober-tunnel-*.service` or `sober-mimic-*.service` units. The update
therefore requires **no new file/data migration**: existing TOML, JSON, tokens,
TLS certificates and keys, traffic data, unit names and active/stopped
selections remain. The existing snapshot/update/rollback machinery is reused.
Previously implemented config migrations still apply only when applicable.

Historical compatibility identifiers are not product branding. Keep all v1
key derivation and authentication domains, release signature message format,
peer-auth and API headers, existing setup/diagnostic export formats, persisted
JSON keys, old backup archive names, helper paths, cron markers, systemd restart
timer names, firewall ownership tags, metrics names and lock paths stable.
This avoids creating duplicate rules or jobs, losing older backups, breaking
downgrade or splitting the two ends of a tunnel during a rolling update.
Camouflage's historical v1 domain separators are isolated in the explicitly
named compatibility package and covered by tests. A new
`soberlinkpack://` input alias has been accepted since v1.0.0. The next branding
maintenance phase exports normal Setup Links using that prefix. The version,
payload, CRC and all paired settings are unchanged. Existing `backpack://`
links (format 1 and 2) keep working on current versions. If an operator must
paste a newly generated Setup Link into v0.5.8 or older, replace only the leading
`soberlinkpack://` with `backpack://` (subject to that reader supporting the link
format and fields), or update the receiving server first. Do not modify the
rest of the link. Connection Test links keep their legacy export scheme and
remain separate from Setup Links. Never globally replace compatibility strings.

## Validation gates

Run the normal validation, then manually dispatch **Validate v2 integration**.
The branding-migration job builds the exact previous source and the actual
renamed binary pair, exercises bidirectional mixed-version SoberLinkPack
traffic, and exercises mixed Camouflage TLS/SOCKS traffic against an isolated
local echo endpoint. On a clean GitHub-hosted disposable systemd machine it
uses the previous updater, installs the candidate pair, verifies the content
and file permissions of existing configs and generated TLS key/cert, checks
both active and stopped services, then restores the previous binaries from
the snapshot and verifies everything again. A genuine old TCP peer stays up
through upgrade and rollback; fresh end-to-end echo probes report failures and
the longest interval between successful probes. This test is intentionally
manual and must never be run on an installed server.

These tests do not promise seamless continuation of existing TCP streams
during service restart. Before a production rollout, back up configurations,
capture the active and stopped units, test a single pair with real traffic
and measure interruption/recovery; update the remaining pairs sequentially
only when the first is healthy. Do not delete the previous snapshot or
release until the new version is proven.
