#!/usr/bin/env bash
# Lab-only deterministic packet ordinal loss with constant netem delay.
set -euo pipefail
test "${SOBER_MATCHED_LOAD:-}" = isolated
test "$(ip -o link show | awk -F': ' '{print $2}')" = lo
phase="${SOBER_FIXED_PHASE:-}"
[[ "$phase" =~ ^(0|7|13)$ ]]
dst=SBRFIXDST
src=SBRFIXSRC
ipt() { iptables -w -t filter "$@"; }
check_port() {
  [[ "$1" = tcp && "$2" =~ ^[0-9]+$ ]]
  (( 10#$2 > 0 && 10#$2 <= 65535 ))
}
case "$1" in
  start)
    check_port "$2" "$3"
    port="$3"
    test "$4" = 5
    # Only the classified outer TCP port receives delay. No random jitter or loss.
    tc qdisc add dev lo root handle 1: prio bands 3 priomap 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0
    tc qdisc add dev lo parent 1:2 handle 20: netem limit 10000 delay 20ms
    tc filter add dev lo parent 1: protocol ip pref 1 flower ip_proto tcp dst_port "$port" classid 1:2
    tc filter add dev lo parent 1: protocol ip pref 2 flower ip_proto tcp src_port "$port" classid 1:2
    # A separate counter in each direction, freshly reset for this workload.
    # The second direction uses a different fixed offset, not a random seed.
    ipt -N "$dst"
    ipt -N "$src"
    ipt -A "$dst" -m statistic --mode nth --every 20 --packet "$phase" -j DROP
    ipt -A "$dst" -j RETURN
    ipt -A "$src" -m statistic --mode nth --every 20 --packet "$(( (phase+11)%20 ))" -j DROP
    ipt -A "$src" -j RETURN
    ipt -A OUTPUT -o lo -p tcp --dport "$port" -j "$dst"
    ipt -A OUTPUT -o lo -p tcp --sport "$port" -j "$src"
    ;;
  stats)
    # DROP plus RETURN counters are the number of classified packets.
    for dir in dst src; do
      if [[ "$dir" = dst ]]; then chain="$dst"; else chain="$src"; fi
      ipt -n -v -x -L "$chain" | awk -v dir="$dir" '$3=="DROP"{drop+=$1; d++} $3=="RETURN"{pass+=$1; p++} END{if(d!=1||p!=1)exit 3; printf "FIXED_LOSS dir=%s total=%d dropped=%d\n",dir,drop+pass,drop}'
    done
    stats="$(tc -s qdisc show dev lo | awk '/^qdisc netem 20:/{found=1; next} found && /Sent /{print; exit}')"
    test -n "$stats"
    echo "FIXED_DELAY $stats"
    # Any qdisc overflow would add a second uncontrolled loss source.
    grep -Eq 'dropped 0,' <<< "$stats"
    ;;
  stop)
    check_port "$2" "$3"
    port="$3"
    if ipt -C OUTPUT -o lo -p tcp --dport "$port" -j "$dst" >/dev/null 2>&1; then
      ipt -D OUTPUT -o lo -p tcp --dport "$port" -j "$dst"
    fi
    if ipt -C OUTPUT -o lo -p tcp --sport "$port" -j "$src" >/dev/null 2>&1; then
      ipt -D OUTPUT -o lo -p tcp --sport "$port" -j "$src"
    fi
    for chain in "$dst" "$src"; do
      if ipt -S "$chain" >/dev/null 2>&1; then
        ipt -F "$chain"
        ipt -X "$chain"
      fi
    done
    if tc qdisc show dev lo | grep -q '^qdisc prio 1:'; then
      tc qdisc del dev lo root
    fi
    ;;
  *) exit 2 ;;
esac
