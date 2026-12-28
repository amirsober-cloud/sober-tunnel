#!/usr/bin/env bash
# Existing Direct Spoof validation only. Never run on a production server.
# All addresses are confined to the disposable namespaces of l3live.sh.
set -euo pipefail

test "${RUNNER_ENVIRONMENT:-}" = github-hosted
test -n "${RUNNER_TEMP:-}"
test -x build/sober-tunnel
test -c /dev/net/tun
root=$(pwd -P)
fixture="$root/engines/soberlinkpack/internal/e2e/testdata/l3live.sh"

# Reuse the existing binary fixture; each case uses a fresh network and mount
# namespace. No default route or ordinary interface exists in the outer lab.
for scenario in restart delayed-loss; do
  work=$(mktemp -d "$RUNNER_TEMP/direct-spoof-XXXXXX")
  case "$scenario" in
    restart) restart=1; netem="" ;;
    delayed-loss) restart=""; netem="delay 20ms loss 1%" ;;
  esac
  timeout --signal=TERM --kill-after=10s 300s sudo unshare --mount --propagation private --net --fork --kill-child -- bash -ec '
    test -z "$(ip -4 route show default)"
    test -z "$(ip -6 route show default)"
    test "$(ip -o link show | wc -l)" -eq 1
    ip -o link show dev lo >/dev/null
    export BIN="$1" W="$2" RESTART="$3" NETEM="$4"
    exec bash "$5" spoof
  ' bash "$root/build/sober-tunnel" "$work" "$restart" "$netem" "$fixture" |
    tee "build/spoof-$scenario-live.log"
  grep -q '^RESULT OK' "build/spoof-$scenario-live.log"
done
