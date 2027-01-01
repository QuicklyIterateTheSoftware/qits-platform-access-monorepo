#!/usr/bin/env bash
# Builds what a release builds from docker/Dockerfile and tries it: the file `qits` and the MCP
# service. Needs Docker, QITS_DOMAIN and the registry's login in ~/.netrc (`qits registry-login`).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
: "${QITS_DOMAIN:?name the platform}"

work=$(mktemp -d)
image=qits-test-image:$$
container=
cleanup() {
    [ -z "$container" ] || docker rm -f "$container" >/dev/null
    docker image rm -f "$image" >/dev/null 2>&1 || true
    rm -rf "$work"
}
trap cleanup EXIT

field() { awk -v host="registry.qits.$QITS_DOMAIN" -v name="$1" '{ for (i = 1; i < NF; i++) {
    if ($i == "machine") on = $(i + 1) == host; if (on && $i == name) { printf "%s", $(i + 1); exit } } }' ~/.netrc; }
(umask 077; field login > "$work/id"; field password > "$work/secret")

version=2000.101.1
build() {
    docker build -q -f docker/Dockerfile --build-arg QITS_DOMAIN="$QITS_DOMAIN" --build-arg QITS_VERSION=$version \
        --secret "id=qits-client-id,src=$work/id" --secret "id=qits-client-secret,src=$work/secret" "$@" .
}
build --target binary --output "$work/out"
[ -f "$work/out/qits" ]
[ "$("$work/out/qits" -V)" = $version ]
tray="$work/out/windows-tray/out/qits-tray.exe"
[ -f "$tray" ]
[ "$(od -An -tx1 -N 2 "$tray" | tr -d ' \t\n')" = "4d5a" ]
pe_off="$(od -An -tu4 -j 60 -N 4 "$tray" | tr -d ' \t\n')"
[ "$(od -An -tx1 -j "$pe_off" -N 4 "$tray" | tr -d ' \t\n')" = "50450000" ]
[ "$(od -An -tx2 -j "$((pe_off + 24))" -N 2 "$tray" | tr -d ' \t\n')" = "020b" ]
[ "$(od -An -tu2 -j "$((pe_off + 92))" -N 2 "$tray" | tr -d ' \t\n')" = "2" ]

build --target service -t "$image" >/dev/null
[ "$(docker run --rm --entrypoint /work/qits "$image" -V)" = $version ]
container=$(docker run -d -p 127.0.0.1::8080 -e QITS_DOMAIN=example.invalid "$image")
at=http://$(docker port "$container" 8080)
curl -fsS --retry 20 --retry-delay 1 --retry-all-errors "$at/q/health/ready" >/dev/null
[ "$(curl -s -o /dev/null -w '%{http_code}' -X POST "$at/mcp")" = 401 ]
echo "the image and the file work"
