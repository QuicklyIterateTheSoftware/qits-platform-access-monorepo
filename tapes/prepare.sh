# The tapes' hook (epic qits-881). SOURCED, never executed: qits-ci's cli-tapes generator runs
# `. ./tapes/prepare.sh` from the repository root, under bash `set -eu`, before it plays
# tapes/*.tape, and vhs hands the environment this leaves to the terminal it records. So this file
# must not `exit` (that would end the generator; a failing command fails it instead), must be
# `set -u` safe, sends the output of what it leaves running to a file, and stops it again with an
# EXIT trap. The generator is qits-ci-service's platform-pipelines/automations/cli-tapes.yml.
#
# What it does:
#   1. builds docker/Dockerfile's `tapes-kit` target with buildctl — the same arguments as the QA
#      build in .config/qits/release.yml (docker/buildctl-args.sh), so the native compile is a cache
#      hit — into a scratch directory: the static `qits` and the fake platform's class path
#   2. puts that `qits` first on PATH
#   3. starts the fake platform (FakePlatformMain, from the commands module's test classes) on
#      loopback, on two free ports it picks at start, its output in a file, and waits until it
#      answers
#   4. exports what the tapes' commands read, and nothing of the step's own platform: every QITS_*
#      variable the step had is dropped first, so no real address, token or agent id reaches a tape
#
# PLAYING TAPES BY HAND. Without buildctl there is no step's builder; name a kit instead:
#   QITS_TAPES_KIT=<dir>        a kit exported before (`docker build --target tapes-kit --output
#                               type=local,dest=<dir> -f docker/Dockerfile .`); nothing is built
#   QITS_TAPES_BINARY=<path>    the `qits` the tapes run, instead of the kit's (a host build, say)
#   QITS_TAPES_CLASSPATH=<cp>   the fake platform's class path, instead of the kit's
# With both of the last two, no kit is needed at all. README, "The tapes", has the recipes.
#
# Everything the tapes see is fixed, because a tape's text golden must be the same on every play:
# the token, the domain, the agent, the time zone and a scratch directory at a fixed path, which the
# tapes that need files (checkout-daemon, checkout, update, changelog) work in.
#
# The ports are the exception, and no golden shows them (qits-3750). Two automations of one release
# request share a network, and the fixed ports this used to bind (47080 and 47081, inside the
# kernel's ephemeral range) were already held while golden-recordings-maven ran on the same request
# (qplam-rr-24): `Address already in use`. So
# the fake binds free ports and writes them to a file, the QITS_URL_* below name them, and the
# `vhs` function at the end of this file writes 47080 and 47081 back over them in every text golden
# vhs records (a refusal and a stream's `connected to` print the address). Both ports have five
# digits, as those two do, so that rewrite moves no character on any line and changes no wrap. A
# GIF, rendered only for a golden that changed, shows the port that play bound.

qits_tapes_prepare() {
  local root scratch kit binary classpath java_bin waited
  root=$(pwd)
  scratch=/tmp/qits-tapes
  rm -rf "$scratch"
  mkdir -p "$scratch/bin" "$scratch/config" "$scratch/cache"

  kit=${QITS_TAPES_KIT:-}
  if [ -z "$kit" ] && { [ -z "${QITS_TAPES_BINARY:-}" ] || [ -z "${QITS_TAPES_CLASSPATH:-}" ]; }; then
    kit="$scratch/kit"
    if ! command -v buildctl > /dev/null 2>&1; then
      echo "tapes/prepare.sh: no buildctl here, and no QITS_TAPES_KIT, QITS_TAPES_BINARY or QITS_TAPES_CLASSPATH to play with instead (README, The tapes)" >&2
      return 1
    fi
    # The QA build's arguments, argument for argument (docker/buildctl-args.sh), and the QA build's
    # secrets: then `build` is the same vertex as the QA step's `binary` build, and only the kit's
    # own RUN executes. Before anything below replaces QITS_TOKEN, which the tarball secret reads.
    . docker/buildctl-args.sh
    echo "tapes/prepare.sh: building the tapes' kit (docker/Dockerfile, target tapes-kit)"
    # shellcheck disable=SC2086 # tarball_auth is empty or two words, as in release.yml
    buildctl build --frontend dockerfile.v0 \
      --local context=. --local dockerfile=docker \
      --opt target=tapes-kit \
      --opt build-arg:MUSL_URL="$musl_url" \
      --opt build-arg:ZLIB_URL="$zlib_url" \
      $tarball_auth \
      --opt build-arg:QITS_DOMAIN="$qits_domain" \
      --secret id=qits-client-id,src=/tmp/qits-client-id \
      --secret id=qits-client-secret,src=/tmp/qits-client-secret \
      --output "type=local,dest=$kit"
    unset qits_domain maven_root musl_url zlib_url tarball_auth tarball_host
  fi

  binary=${QITS_TAPES_BINARY:-$kit/qits}
  classpath=${QITS_TAPES_CLASSPATH:-$kit/test-classes:$kit/classes:$kit/lib/*}
  if [ ! -f "$binary" ]; then
    echo "tapes/prepare.sh: there is no qits at $binary" >&2
    return 1
  fi
  # A copy, not a link: the local export loses the mode bit, and `qits update`'s tape replaces a
  # copy of its own, never this one.
  cp "$binary" "$scratch/bin/qits"
  chmod +x "$scratch/bin/qits"

  if [ -n "${JAVA_HOME:-}" ] && [ -x "$JAVA_HOME/bin/java" ]; then
    java_bin="$JAVA_HOME/bin/java"
  elif [ -x /opt/java/openjdk/bin/java ]; then
    java_bin=/opt/java/openjdk/bin/java
  else
    java_bin=$(command -v java) || {
      echo "tapes/prepare.sh: no java to run the fake platform with" >&2
      return 1
    }
  fi

  # The fake platform, in the background, its output in a file and never on this shell's: a
  # process holding the step's output open would keep the step from ending. Small and quick to
  # start; it only answers canned JSON. Port 0 twice: it binds two free ports and, once every answer
  # is in place, writes them to fake-platform.ports. A port of other than five digits (a kernel
  # whose ephemeral range starts low) would move the goldens' text, so that start is retried.
  local attempt=0 ports_file="$scratch/fake-platform.ports"
  while :; do
    attempt=$((attempt + 1))
    rm -f "$ports_file"
    "$java_bin" -Xmx256m -XX:+UseSerialGC -XX:TieredStopAtLevel=1 \
      -cp "$classpath" eu.wohlben.qits.cli.access.FakePlatformMain 0 0 "$ports_file" \
      > "$scratch/fake-platform.log" 2>&1 < /dev/null &
    qits_tapes_fake_pid=$!
    trap 'kill "$qits_tapes_fake_pid" 2> /dev/null || true' EXIT
    waited=0
    until [ -s "$ports_file" ]; do
      if ! kill -0 "$qits_tapes_fake_pid" 2> /dev/null || [ "$waited" -ge 120 ]; then
        echo "tapes/prepare.sh: the fake platform did not answer; its log:" >&2
        cat "$scratch/fake-platform.log" >&2
        return 1
      fi
      sleep 0.5
      waited=$((waited + 1))
    done
    read -r qits_tapes_http_port qits_tapes_socket_port < "$ports_file"
    case "$qits_tapes_http_port $qits_tapes_socket_port" in
      [1-9][0-9][0-9][0-9][0-9]' '[1-9][0-9][0-9][0-9][0-9]) break ;;
    esac
    kill "$qits_tapes_fake_pid" 2> /dev/null || true
    wait "$qits_tapes_fake_pid" 2> /dev/null || true
    if [ "$attempt" -ge 5 ]; then
      echo "tapes/prepare.sh: the fake platform bound ports $qits_tapes_http_port and $qits_tapes_socket_port five times; a golden needs five-digit ports" >&2
      return 1
    fi
  done
  if ! curl -fsS -o /dev/null "http://127.0.0.1:$qits_tapes_http_port/tapes/ready"; then
    echo "tapes/prepare.sh: the fake platform named port $qits_tapes_http_port but does not answer there; its log:" >&2
    cat "$scratch/fake-platform.log" >&2
    return 1
  fi
  echo "tapes/prepare.sh: the fake platform answers on 127.0.0.1:$qits_tapes_http_port and 127.0.0.1:$qits_tapes_socket_port (the goldens show 47080 and 47081)"

  # Nothing of the step's own platform reaches a tape: its token, its addresses, its agent.
  local name
  for name in $(compgen -e); do
    case "$name" in
      QITS_*) unset "$name" ;;
    esac
  done

  export PATH="$scratch/bin:$PATH"
  # The token home (QITS_TOKEN), as in every agent container, with a token that is no token: the
  # fake reads none, and `qits git-credential get` is the one command that prints it.
  export QITS_TOKEN=qits-tapes-not-a-token
  export QITS_TOKEN_SUBJECT=tapes
  export QITS_DOMAIN=example.test
  export QITS_AGENT_ID=00000000-0000-4000-8000-0000000000a1
  local app
  for app in PROJECTS AGENTS DEPLOYMENTS MAINTENANCE ORCHESTRATOR IDP WORKSPACES EVENTS SYSTEM REGISTRY MIRROR GITHOST LANDING TOGGLES DNS RELEASE; do
    export "QITS_URL_$app=http://127.0.0.1:$qits_tapes_http_port"
  done
  export QITS_URL_OBSERVABILITY="http://127.0.0.1:$qits_tapes_socket_port"
  # No session file, no update state and no Git setup of the step's own.
  export XDG_CONFIG_HOME="$scratch/config"
  export XDG_CACHE_HOME="$scratch/cache"
  export GIT_CONFIG_GLOBAL="$scratch/gitconfig"
  git config --file "$GIT_CONFIG_GLOBAL" protocol.file.allow always
  export TZ=UTC
  export LANG=C.UTF-8
  # A pager would wait for a key in the middle of a tape (`git log`, say).
  export PAGER=cat GIT_PAGER=cat
  cd "$root"
}

# The ports the fake bound, which a golden never shows: vhs below writes these over them.
qits_tapes_http_port=47080
qits_tapes_socket_port=47081

# 127.0.0.1:<bound> becomes 127.0.0.1:<shown> in a text golden, wherever vhs wrapped the line
# inside it. Same length, so every other character stays where it was.
qits_tapes_unport() {
  QITS_TAPES_FROM_HTTP=$qits_tapes_http_port QITS_TAPES_FROM_SOCKET=$qits_tapes_socket_port \
    perl -0777 -pi -e '
      for my $pair ([$ENV{QITS_TAPES_FROM_HTTP}, "47080"], [$ENV{QITS_TAPES_FROM_SOCKET}, "47081"]) {
        my ($from, $to) = @$pair;
        next if $from eq $to;
        my $pattern = join "(?:\r?\n)?", map { quotemeta } split //, "127.0.0.1:$from";
        my @shown = split //, "127.0.0.1:$to";
        s{($pattern)(?!(?:\r?\n)?[0-9])}{ my $i = 0; (my $m = $1) =~ s/[^\r\n]/$shown[$i++]/ge; $m }ge;
      }' "$1"
}

# The generator calls `vhs` from this shell, which finds this function before the binary: it plays
# the tape, then takes the bound ports out of every text Output (.txt, .ascii) the tape names, before
# the generator compares that golden with git's.
vhs() {
  command vhs "$@" || return
  local tape output
  for tape in "$@"; do
    case "$tape" in
      *.tape) [ -f "$tape" ] || continue ;;
      *) continue ;;
    esac
    while IFS= read -r output; do
      if [ -f "$output" ] && ! qits_tapes_unport "$output"; then
        echo "tapes/prepare.sh: could not take the fake platform's ports out of $output" >&2
        return 1
      fi
    done < <(sed -n -E 's/^[[:space:]]*Output[[:space:]]+"?([^"]*\.(txt|ascii))"?[[:space:]]*$/\1/p' "$tape")
  done
}

qits_tapes_prepare
