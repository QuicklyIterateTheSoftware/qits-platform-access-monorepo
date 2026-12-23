#!/usr/bin/env bash
# Presses TAB in real shells, old and new, in containers without a network.
# Needs Go and Docker. When zsh passes, it writes down which script passed:
# see TestTheZshScriptIsTested. Name images to run only those.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
images=("$@")
if ((${#images[@]} == 0)); then
    images=(bash:4.4 bash:5.1 zshusers/zsh:5.3.1 zshusers/zsh:5.8 zshusers/zsh:5.9)
fi
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT
CGO_ENABLED=0 go build -o "$out/qits" ./cmd/qits
CGO_ENABLED=0 go test -c -o "$out/tests" ./cmd/qits
chmod -R a+rX "$out"
for image in "${images[@]}"; do
    shell=bash
    [[ $image == *zsh* ]] && shell=zsh
    echo "== $image"
    timeout 180 docker run --rm --init --memory 1g --memory-swap 1g --pids-limit 200 --network none --user 1000:1000 -v "$out:/t:ro" --tmpfs /tmp:exec,mode=1777 --workdir /tmp \
        -e "QITS_TEST_SHELLS=$shell" -e QITS_TEST_PROGRAM=/t/qits --entrypoint /t/tests "$image" -test.v -test.run '^TestTAB'
done
if [[ " ${images[*]} " == *" zshusers/zsh:5.9 "* ]]; then
    sha256sum <internal/complete/zsh.sh | cut -d' ' -f1 >internal/complete/testdata/zsh-passed
fi
