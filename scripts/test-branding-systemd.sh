#!/usr/bin/env bash
# Run only on a fresh disposable GitHub-hosted Linux runner. Never on a VPS.
set -euo pipefail
[[ $# == 6 && "$6" == --disposable-runner && "$EUID" == 0 && "$(cat /proc/1/comm)" == systemd ]]
testbin="$(realpath "$1")"
oldmain="$(realpath "$2")"
oldhelper="$(realpath "$3")"
newmain="$(realpath "$4")"
newhelper="$(realpath "$5")"
cfg=/etc/sober-tunnel
main=/usr/local/bin/sober-tunnel
helper=/usr/local/bin/sober-tunnel-mimic
units=(sober-tunnel-brandactive.service sober-tunnel-brandoff.service sober-mimic-brandactive.service sober-mimic-brandoff.service sober-tunnel-monitor.service)
for path in "$main" "$helper" "$cfg" /opt/sober-tunnel /run/sober-branding-ci /etc/systemd/system/sober-{tunnel,mimic}*.service; do
  if [[ -e "$path" || -L "$path" ]]; then echo "Refusing non-clean runner: $path" >&2; exit 1; fi
done
mkdir -m 0700 /run/sober-branding-ci
mkdir -p "$cfg/mimic"
chmod 0700 "$cfg" "$cfg/mimic"
trap 'systemctl stop "${units[@]}" || true' EXIT
install -m755 "$oldmain" "$main"
install -m755 "$oldhelper" "$helper"
umask 077
for name in brandactive brandoff; do
  if [[ "$name" == brandactive ]]; then mainport=31001; nativeport=31002; forwardport=31005; else mainport=31003; nativeport=31004; forwardport=31007; fi
  cat > "$cfg/$name.toml" <<TOML
[server]
bind_addr = "127.0.0.1:$mainport"
transport = "tcp"
ports = ["$forwardport=127.0.0.1:31006"]
token = "branding-ci-only-test-token"
skip_optz = true
log_level = "error"
TOML
  printf '{"role":"foreign","auth_token":"branding-ci-only-test-token","egress_ip_mode":"ipv4","mimics":[{"type":"tls","port":%s}],"http_decoy_port":-1,"decoy_port":31999}\n' "$nativeport" > "$cfg/mimic/$name.json"
done
printf '{"https":false}\n' > "$cfg/webui.json"
printf 'fixture certificate\n' > "$cfg/test-owned.crt"
printf 'fixture key\n' > "$cfg/test-owned.key"
cd /run/sober-branding-ci
mkdir -p candidate
install -m755 "$newmain" candidate/sober-tunnel
install -m755 "$newhelper" candidate/sober-tunnel-mimic
tar -czf candidate.tar.gz -C candidate sober-tunnel sober-tunnel-mimic
sha256sum candidate.tar.gz > SHA256SUMS
SOBER_BRANDING_SYSTEMD=github-hosted-disposable SOBER_BRANDING_ARCHIVE="$PWD/candidate.tar.gz" SOBER_BRANDING_SUMS="$PWD/SHA256SUMS" \
SOBER_BRANDING_OLD_MAIN="$oldmain" SOBER_BRANDING_CURRENT_MAIN="$newmain" SOBER_BRANDING_CURRENT_HELPER="$newhelper" \
  "$testbin" -test.v -test.timeout=4m -test.run '^TestBrandingSystemdUpgrade$'
