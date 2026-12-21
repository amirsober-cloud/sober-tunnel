#!/usr/bin/env bash
# Build the original BackPack alongside Sober Tunnel on Linux.
set -euo pipefail
root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
commit=9bb4a4af1ebe7ff862df57c4c42f5415d432ae79
digest=3a1fab165eaa480d3aca04cd425ff3174a360f9bc03e37af4e1a584ea70dbd7f
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT
if [[ $# == 1 ]]; then
    cp -- "$1" "$tmp/source.zip"
    (cd "$tmp" && printf '%s  source.zip\n' "$digest" | sha256sum -c -)
    unzip -q "$tmp/source.zip" -d "$tmp"
    cd "$tmp/BackPack-main"
elif [[ $# == 0 ]]; then
    git init -q "$tmp/source"
    cd "$tmp/source"
    git fetch --depth=1 https://github.com/AminMGMT/BackPack.git "$commit"
    git checkout -q --detach "$commit"
else
    echo 'Usage: bash scripts/build-backpack.sh [BackPack-main.zip]' >&2
    exit 2
fi
[[ "$(cat VERSION)" == v2.1.0 ]]
export GOWORK=off CGO_ENABLED=1 GOOS=linux
prefix="${LIBPCAP_PREFIX:-$HOME/.cache/backpack-2.1-libpcap}"
bash scripts/build-libpcap.sh "$prefix"
export CGO_CFLAGS="-I$prefix/include ${CGO_CFLAGS:-}"
export CGO_LDFLAGS="-L$prefix/lib -lpcap ${CGO_LDFLAGS:-}"
go build -mod=readonly -tags netgo,osusergo -trimpath -o "$tmp/backpack" .
[[ "$("$tmp/backpack" -v)" == v2.1.0 ]]
mkdir -p "$root/build"
install -m 755 "$tmp/backpack" "$root/build/backpack"
