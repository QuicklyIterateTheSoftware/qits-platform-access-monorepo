#!/usr/bin/env bash
# Offline test for install.sh, against stub servers on this machine.
#
# It never reaches a real idp or a real qits-artifacts. It starts one
# python3 http.server standing in for both (they are addressed through
# different env vars, so one stub can serve both), feeds install.sh a fake
# authorization code twice (the first try fails, like a mistyped code), and
# checks: the binary lands, the PATH hint appears, the Git credential helper
# is set up (replacing an old entry and leaving an unrelated one alone),
# docker-credential-qits is written beside the binary, and the access token
# never appears in what install.sh prints.
#
# Run it from anywhere; it finds install.sh next to this script's parent
# directory. Needs bash, curl, git and python3.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$HERE/.." && pwd)"
INSTALL_SCRIPT="$REPO_ROOT/install.sh"

WORKDIR="$(mktemp -d)"
cleanup() {
    if [[ -n "${SERVER_PID:-}" ]]; then
        kill "$SERVER_PID" >/dev/null 2>&1 || true
        wait "$SERVER_PID" 2>/dev/null || true
    fi
    rm -rf "$WORKDIR"
}
trap cleanup EXIT

TEST_VERSION="2026.913.99"
OLD_VERSION="2026.912.7"
TEST_TOKEN="FAKE-ACCESS-TOKEN-DO-NOT-PRINT"
STUB_MARKER="qits-test-stub-ran"

fail() {
    echo "FAIL: $*" >&2
    echo "--- install.sh stdout+stderr ---" >&2
    cat "$WORKDIR/output.log" >&2 2>/dev/null || true
    exit 1
}

# ---- the stub server ------------------------------------------------------

cat >"$WORKDIR/stub_server.py" <<PYEOF
import hashlib
import http.server
import os
import sys

VERSION = "$TEST_VERSION"
OLD_VERSION = "$OLD_VERSION"
TOKEN = "$TEST_TOKEN"
STUB_MARKER = "$STUB_MARKER"

token_attempts = {"count": 0}
# What is wrong with a version's file, by version.
WRONG = {"2026.913.2": "bytes", "2026.913.3": "cut", "2026.913.4": "no digest"}
seen = open(sys.argv[1] + ".forms", "a", buffering=1)

BINARY = (
    "#!/usr/bin/env bash\n"
    "echo " + STUB_MARKER + "\n"
    "exit 0\n"
).encode("utf-8")


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass  # keep the test output quiet

    def _send_json(self, status, body):
        payload = body.encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

    def _authorized(self):
        return self.headers.get("Authorization") == "Bearer " + TOKEN

    def do_POST(self):
        if self.path == "/token":
            seen.write(self.rfile.read(int(self.headers["Content-Length"])).decode() + "\n")
            token_attempts["count"] += 1
            if token_attempts["count"] == 1:
                self._send_json(400, '{"error":"invalid_grant","error_description":"expired, used or mistyped"}')
            else:
                self._send_json(200, '{"access_token":"' + TOKEN + '","expires_in":600,'
                                      '"refresh_token":"unused","refresh_expires_in":86400}')
            return
        self._send_json(404, "{}")

    def do_HEAD(self):
        self.do_GET()

    def do_GET(self):
        if self.path == "/artifacts/api/repositories/daemons/daemons":
            if not self._authorized():
                self._send_json(401, "{}")
                return
            self._send_json(200, '{"daemons":[{"name":"qits-platform-access-cli","latestVersion":"' + VERSION + '"}]}')
            return
        if self.path in ["/artifacts/daemons/qits-platform-access-cli/" + v for v in (VERSION, OLD_VERSION, *WRONG)]:
            if not self._authorized():
                self._send_json(401, "{}")
                return
            binary = BINARY
            if self.path.endswith("/" + OLD_VERSION):
                binary = BINARY.replace(STUB_MARKER.encode(), STUB_MARKER.encode() + b"-old")
            wrong = WRONG.get(self.path.rsplit("/", 1)[1])
            digest = hashlib.sha256(binary).hexdigest()
            if self.command == "GET" and wrong == "bytes":
                binary = binary.replace(b"exit 0", b"exit  ")
            if self.command == "GET" and wrong == "cut":
                binary = binary[:-7]
            self.send_response(200)
            self.send_header("Content-Type", "application/octet-stream")
            self.send_header("Content-Length", str(len(binary)))
            if wrong != "no digest":
                self.send_header("Docker-Content-Digest", "sha256:" + digest)
            self.end_headers()
            if self.command == "GET":
                self.wfile.write(binary)
            return
        self._send_json(404, "{}")


# A free port, which the script reads from the file named first (qits-3750): a fixed one collides
# with anything else that holds it on the same network.
server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
with open(sys.argv[1] + ".partial", "w") as ports:
    ports.write(str(server.server_address[1]) + "\n")
os.replace(sys.argv[1] + ".partial", sys.argv[1])
server.serve_forever()
PYEOF

python3 "$WORKDIR/stub_server.py" "$WORKDIR/stub.port" &
SERVER_PID=$!

PORT=""
READY=0
for _ in $(seq 1 50); do
    if [[ -z "$PORT" && -s "$WORKDIR/stub.port" ]]; then
        read -r PORT < "$WORKDIR/stub.port"
    fi
    if [[ -z "$PORT" ]]; then
        sleep 0.1
        continue
    fi
    # No -f: the stub answers 401 here without a token, which still proves it is up.
    if curl -sS -o /dev/null "http://127.0.0.1:$PORT/artifacts/api/repositories/daemons/daemons" 2>/dev/null; then
        READY=1
        break
    fi
    sleep 0.1
done
[[ $READY -eq 1 ]] || fail "the stub server never came up${PORT:+ on port $PORT}"

# ---- Git scratch config, pre-seeded to prove replace and leave-alone -------

GIT_CONFIG_GLOBAL="$WORKDIR/gitconfig"
export GIT_CONFIG_GLOBAL
touch "$GIT_CONFIG_GLOBAL"
OLD_QITS_PATH="/home/someone/old-checkout/target/qits"
git config --file "$GIT_CONFIG_GLOBAL" --add credential.https://githost.test.example.helper "!${OLD_QITS_PATH} git-credential"
git config --file "$GIT_CONFIG_GLOBAL" --add credential.https://github.com.helper "manager-core"

# ---- every program install.sh starts writes down its arguments --------------

ARGS="$WORKDIR/arguments"
: >"$ARGS"
# $1 is a folder of wrappers, the rest are the programs that it has.
wrappers() {
    local folder="$1" name real
    shift
    mkdir -p "$folder"
    for name in "$@"; do
        real="$(command -v "$name" || true)"
        [[ -n "$real" ]] || continue
        {
            printf '#!/bin/sh\nprintf "%%s\\n" "%s $*" >>"%s"\n' "$name" "$ARGS"
            # Only install.sh itself has the small PATH: a program may need the rest.
            [[ "$name" == bash ]] || printf "PATH='%s'\n" "$PATH"
            printf 'exec "%s" "$@"\n' "$real"
        } >"$folder/$name"
        chmod +x "$folder/$name"
    done
}
COMMON=(bash base64 cat chmod curl cut date env git head mkdir mktemp mv rm sed tr wc)
wrappers "$WORKDIR/all" "${COMMON[@]}" jq openssl python3 sha256sum
wrappers "$WORKDIR/python" "${COMMON[@]}" python3 # neither jq, openssl nor sha256sum
CODE='a fake+code&x=1'

# ---- run install.sh --------------------------------------------------------

# A fresh, never-created directory: install.sh must create it, and it is
# never already on PATH, so the PATH hint is exercised.
INSTALL_DIR="$WORKDIR/bin"
mkdir -p "$WORKDIR/home"

set +e
printf '%s\n%s\n' "$CODE" "$CODE" | env \
    PATH="$WORKDIR/all" \
    HOME="$WORKDIR/home" \
    GIT_CONFIG_GLOBAL="$GIT_CONFIG_GLOBAL" \
    QITS_IDP_URL="http://127.0.0.1:$PORT" \
    QITS_ARTIFACTS_URL="http://127.0.0.1:$PORT" \
    QITS_GIT_HOST_URL="https://githost.test.example" \
    QITS_INSTALL_DIR="$INSTALL_DIR" \
    "$INSTALL_SCRIPT" >"$WORKDIR/output.log" 2>&1
STATUS=$?
set -e

echo "--- install.sh stdout+stderr ---"
cat "$WORKDIR/output.log"
echo "--- end ---"

[[ $STATUS -eq 0 ]] || fail "install.sh exited $STATUS"

# ---- assertions -------------------------------------------------------------

[[ -x "$INSTALL_DIR/qits" ]] || fail "the binary was not installed at $INSTALL_DIR/qits"

RUN_OUTPUT="$("$INSTALL_DIR/qits" --help)"
[[ "$RUN_OUTPUT" == "$STUB_MARKER" ]] || fail "the installed binary did not run as expected (got: $RUN_OUTPUT)"

grep -q "$TEST_TOKEN" "$WORKDIR/output.log" && fail "the access token appeared in install.sh's output"

grep -q "is not on PATH" "$WORKDIR/output.log" || fail "the PATH hint did not appear"
grep -qF "export PATH=\"\$PATH:$INSTALL_DIR\"" "$WORKDIR/output.log" || fail "the suggested PATH line did not appear"
grep -qF "qits network-access browser" "$WORKDIR/output.log" || fail "the browser access hint did not appear"

# --replace-all with an empty value is Git's own idiom for "clear the helper
# chain up to here"; it leaves one blank entry ahead of the new one, exactly
# as `qits git-login --configure`'s own two commands do (GitSetup.commands).
HELPER_VALUES="$(git config --file "$GIT_CONFIG_GLOBAL" --get-all credential.https://githost.test.example.helper)"
EXPECTED_HELPER="!$INSTALL_DIR/qits git-credential"
LAST_HELPER="$(printf '%s\n' "$HELPER_VALUES" | tail -n1)"
[[ "$LAST_HELPER" == "$EXPECTED_HELPER" ]] || fail "the git credential helper is '$HELPER_VALUES', expected it to end with '$EXPECTED_HELPER'"
printf '%s\n' "$HELPER_VALUES" | grep -qF "$OLD_QITS_PATH" && fail "the old qits binary's helper entry was not replaced"

UNRELATED_HELPER="$(git config --file "$GIT_CONFIG_GLOBAL" --get credential.https://github.com.helper)"
[[ "$UNRELATED_HELPER" == "manager-core" ]] || fail "an unrelated credential helper was touched (now '$UNRELATED_HELPER')"

# The Docker credential helper: beside the binary, executable, running `qits docker-credential`.
SHIM="$INSTALL_DIR/docker-credential-qits"
[[ -x "$SHIM" ]] || fail "docker-credential-qits was not written executable at $SHIM"
EXPECTED_SHIM="$(printf '#!/bin/sh\nexec %s docker-credential "$@"\n' "'$INSTALL_DIR/qits'")"
[[ "$(cat "$SHIM")" == "$EXPECTED_SHIM" ]] || fail "docker-credential-qits is '$(cat "$SHIM")', expected '$EXPECTED_SHIM'"
SHIM_OUTPUT="$("$SHIM" get </dev/null)"
[[ "$SHIM_OUTPUT" == "$STUB_MARKER" ]] || fail "docker-credential-qits did not run the installed binary (got: $SHIM_OUTPUT)"

# ---- a stated version ---------------------------------------------------------

# Prints what install.sh says to QITS_CLI_VERSION=$1. The first code works now.
install_version() {
    printf '%s\n' "$CODE" | env \
        PATH="${TOOLS:-$WORKDIR/all}" \
        HOME="$WORKDIR/home" \
        GIT_CONFIG_GLOBAL="$GIT_CONFIG_GLOBAL" \
        QITS_IDP_URL="http://127.0.0.1:$PORT" \
        QITS_ARTIFACTS_URL="http://127.0.0.1:$PORT" \
        QITS_GIT_HOST_URL="https://githost.test.example" \
        QITS_INSTALL_DIR="$INSTALL_DIR" \
        QITS_CLI_VERSION="$1" \
        "$INSTALL_SCRIPT" 2>&1
}
OLD_OUTPUT="$(install_version "$OLD_VERSION")" || fail "QITS_CLI_VERSION=$OLD_VERSION failed: $OLD_OUTPUT"
[[ "$("$INSTALL_DIR/qits")" == "$STUB_MARKER-old" ]] || fail "QITS_CLI_VERSION did not install that version"
[[ "$OLD_OUTPUT" == *"QITS_AUTO_UPDATE=false"* ]] || fail "it did not say how to stay on the version"
# 2 has other bytes than announced, 3 is cut, 4 comes without a digest.
for WRONG in 2026.913.1 2026.913.2 2026.913.3 2026.913.4 ../secret; do
    if WRONG_OUTPUT="$(install_version "$WRONG")"; then
        fail "QITS_CLI_VERSION=$WRONG was installed: $WRONG_OUTPUT"
    fi
    [[ "$("$INSTALL_DIR/qits")" == "$STUB_MARKER-old" ]] || fail "QITS_CLI_VERSION=$WRONG changed the installed file"
done

[[ -z "$(find "$INSTALL_DIR" -name '.qits.*')" ]] || fail "a refused download was left behind"

# With python3 alone, for a machine that has no other tool.
OUTPUT="$(TOOLS="$WORKDIR/python" install_version "$TEST_VERSION")" || fail "it failed with python3 alone: $OUTPUT"
[[ "$("$INSTALL_DIR/qits")" == "$STUB_MARKER" ]] || fail "python3 alone did not install the version"
if OUTPUT="$(TOOLS="$WORKDIR/python" install_version 2026.913.2)"; then
    fail "python3 alone installed a file with another sha256: $OUTPUT"
fi

# ---- no secret is an argument ---------------------------------------------------

python3 - "$WORKDIR/stub.port.forms" "$ARGS" "$CODE" "$TEST_TOKEN" <<'PYEOF' || fail "a secret was an argument, or the idp got the wrong form"
import sys
import urllib.parse

forms, arguments, code, token = open(sys.argv[1]).read().splitlines(), open(sys.argv[2]).read(), sys.argv[3], sys.argv[4]
assert forms and "curl" in arguments, "nothing was recorded"
for line in forms:
    form = dict(urllib.parse.parse_qsl(line, strict_parsing=True))
    assert form["code"] == code and form["grant_type"] == "authorization_code" and form["redirect_uri"].endswith("/connect/cli"), form
    for secret in (form["code_verifier"], code, urllib.parse.quote(code, safe=""), token):
        assert secret not in arguments, "a secret is an argument"
PYEOF

echo "PASS: install.sh installed the binary, showed the PATH hint, set up Git, wrote the Docker credential helper, and never printed the token."
