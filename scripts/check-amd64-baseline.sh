#!/usr/bin/env bash
# Check the actual packaged binaries, not only the Go compiler's ISA setting.
set -euo pipefail
root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
archive="${1:-$root/build/sober-tunnel_linux_amd64.tar.gz}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
command -v readelf >/dev/null
command -v qemu-x86_64 >/dev/null
tar -xzf "$archive" -C "$work" sober-tunnel sober-tunnel-mimic
expected="$(tr -d '\r\n' < "$root/VERSION")"
for binary in sober-tunnel sober-tunnel-mimic; do
    notes="$(LC_ALL=C readelf -n "$work/$binary")"
    if grep -Eq 'x86 ISA needed:.*x86-64-v[234]' <<< "$notes"; then
        echo "Packaged $binary requires a newer x86-64 ISA than baseline." >&2
        exit 1
    fi
done
# qemu64 supplies a restricted guest CPU; explicitly remove the extensions
# missing on older KVM guests. Version probes execute the real startup path.
cpu='qemu64,-ssse3,-sse4.1,-sse4.2,-avx,-avx2,-popcnt'
main_version="$(qemu-x86_64 -cpu "$cpu" "$work/sober-tunnel" -v)"
native_version="$(qemu-x86_64 -cpu "$cpu" "$work/sober-tunnel-mimic" version)"
[[ "${main_version%%$'\n'*}" == "$expected" ]]
[[ "$native_version" == "sober-tunnel-mimic $expected "* ]]
echo "Both packaged Linux amd64 executables start on the restricted CPU."
