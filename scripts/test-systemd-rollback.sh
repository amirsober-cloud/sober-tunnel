#!/usr/bin/env bash
# Only for the disposable Ubuntu VM in manual-resilience.yml.
set -euo pipefail
[[ ${2:-} == --disposable-runner && $EUID == 0 && $(cat /proc/1/comm) == systemd ]]
main=/usr/local/bin/sober-tunnel
helper=/usr/local/bin/sober-tunnel-mimic
cfg=/etc/sober-tunnel
units=(sober-tunnel-cilive sober-tunnel-cioff sober-mimic-cilive sober-mimic-cioff sober-tunnel-monitor)
for path in "$main" "$helper" "$cfg" /opt/sober-tunnel /run/sober-ci /etc/systemd/system/sober-{tunnel,mimic}*.service; do
  if [[ -e "$path" || -L "$path" ]]; then
    echo "Expected a clean runner, found $path" >&2
    exit 1
  fi
done
mkdir -p "$cfg/mimic" /run/sober-ci/new
trap 'systemctl stop "${units[@]}" || true' EXIT
cd /run/sober-ci
for name in cilive cioff; do
  printf '[server]\nbind_addr = "127.0.0.1:31001"\ntransport = "tcp"\n' > "$cfg/$name.toml"
  cat > "$cfg/mimic/$name.json" <<'JSON'
{"role":"iran","foreign_nodes":[{"alias":"exit","auth_token":"0123456789abcdef0123456789abcdef","local_socks_port":31002,"socks_bind":"127.0.0.1","endpoints":[{"target":"203.0.113.1:8443","mimic":"tls"}],"min_connections":3,"max_connections":10,"bandwidth_limit_mbps":8,"bandwidth_jitter_mbps":2}]}
JSON
done

# Fixtures expose the updater's CLI contract and log every service start.
cat > fixture <<'PY'
#!/usr/bin/python3
import os, socket, sys, time
from pathlib import Path
new = False
args = sys.argv[1:]
helper = sys.argv[0].endswith("-mimic")
if args[0] in ("version", "-v"):
    print(("sober-tunnel-mimic " if helper else "") + ("v9.8.7" if new else "v9.8.6"))
elif args[0] == "--monitor":
    notify = socket.socket(socket.AF_UNIX, socket.SOCK_DGRAM)
    notify.sendto(b"READY=1", os.environ["NOTIFY_SOCKET"].replace("@", "\0", 1))
    time.sleep(600)
elif args[0] in ("--foreground", "-c"):
    name = Path(args[-1]).stem
    with open("/run/sober-ci/starts", "a") as log:
        print("new" if new else "old", "helper" if helper else "main", name, file=log)
    if new and helper:
        sys.exit(42)
    with socket.socket() as listener:
        listener.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        listener.bind(("127.0.0.1", 31002 if helper else 31001))
        listener.listen()
        while True:
            listener.accept()[0].close()
elif args[0] not in ("--check-config", "--instance-firewall=start", "--instance-firewall=stop"):
    sys.exit(2)
PY
for file in "$main" "$helper"; do
  echo "# $file" >> fixture
  install -m755 fixture "$file"
  sed 's/^new = False$/new = True/' fixture > "new/$(basename "$file")"
done
sha256sum "$main" "$helper" > original.sha256
tar -czf failed.tar.gz -C new sober-tunnel sober-tunnel-mimic
SOBER_TEST_ARCHIVE="$PWD/failed.tar.gz" SOBER_SYSTEMD_FIXTURE=github-hosted \
  "$1" -test.v -test.timeout=3m -test.run '^TestSystemdBundleRollback$'
sha256sum -c original.sha256
cat starts
for engine in main helper; do
  grep -qx "new $engine cilive" starts
  [[ $(grep -xc "old $engine cilive" starts) -ge 2 ]]
done
if grep -q cioff starts; then exit 1; fi
for prefix in sober-tunnel sober-mimic; do
  systemctl is-active --quiet "$prefix-cilive.service"
  [[ $(systemctl show -p ActiveState --value "$prefix-cioff.service") == inactive ]]
done
