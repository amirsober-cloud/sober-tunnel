#!/usr/bin/env bash
# Manual test on a disposable GitHub-hosted Linux runner only.
set -euo pipefail
test "${RUNNER_ENVIRONMENT:-}" = github-hosted
test -n "${RUNNER_TEMP:-}"
baseline=4d84ed50bbae765b4f0297dfdcd802adb78e9c4f
# The workflow fetches history during checkout with credentials removed afterward.
git worktree add --detach "$RUNNER_TEMP/quality-baseline" "$baseline"
git -C "$RUNNER_TEMP/quality-baseline" rev-parse HEAD | grep -Fx "$baseline"
(
  cd "$RUNNER_TEMP/quality-baseline"
  CGO_ENABLED=0 GOAMD64=v1 go build -buildvcs=false -o "$RUNNER_TEMP/quality-old" ./engines/camouflage/cmd/camouflage
)
chmod +x build/sober-tunnel-mimic
# Keep all synthetic traffic inside a network namespace with only loopback.
sudo unshare --net -- bash -ec '
  ip link set lo up
  ip address add 198.51.100.10/32 dev lo
  python3 -u "$1" "$2" "$3" --isolated-netns --verify-telemetry
' bash "$PWD/scripts/check-quality-recovery.py" "$RUNNER_TEMP/quality-old" "$PWD/build/sober-tunnel-mimic"
