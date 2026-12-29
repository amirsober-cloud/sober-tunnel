#!/usr/bin/env bash
# Test-only, inside a fresh loopback-only network namespace.
set -euo pipefail
test "${SOBER_MATCHED_LOAD:-}" = isolated
test "$(ip -o link show | awk -F': ' '{print $2}')" = lo
action="$1"
case "$action" in
  start)
    proto="$2"; port="$3"; loss="$4"
    [[ "$proto" =~ ^(tcp|udp)$ && "$port" =~ ^[0-9]+$ && "$loss" =~ ^(0|1|3|5)$ ]]
    (( port > 0 && port <= 65535 ))
    # All unclassified packets use the unimpaired first band.
    tc qdisc add dev lo root handle 1: prio bands 3 priomap 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0
    if [[ "$loss" != 0 ]]; then
      tc qdisc add dev lo parent 1:2 handle 20: netem limit 10000 delay 20ms 5ms loss "${loss}%"
    else
      tc qdisc add dev lo parent 1:2 handle 20: netem limit 10000
    fi
    tc filter add dev lo parent 1: protocol ip pref 1 flower ip_proto "$proto" dst_port "$port" classid 1:2
    tc filter add dev lo parent 1: protocol ip pref 2 flower ip_proto "$proto" src_port "$port" classid 1:2
    ;;
  stats)
    tc -s qdisc show dev lo | awk '/^qdisc netem 20:/{found=1; next} found && /Sent /{print; exit}'
    ;;
  stop)
    tc qdisc del dev lo root
    ;;
  *) exit 2 ;;
esac
