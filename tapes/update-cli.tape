# qits update, on the command line. With a workspace token (QITS_TOKEN) it refuses (exit 2): the
# workspace's image decides which qits it has. On a workstation - the scene
# (tapes/scenes/update.sh) is a copy of this qits in a directory of its own and a session file -
# it asks the artifacts store for the newest qits (2100.1.0, its golden master), downloads it,
# checks its length, digest and `-V`, and replaces the copy, which then answers 2100.1.0. The
# "binary" the fake store serves is a two-line script that answers -V, a fixture
# (src/test/resources/tapes/released-qits.sh). The version this build was released as changes with
# every release, so the tape shows it as <this build>.
#
# Against the fake platform tapes/prepare.sh starts (FakePlatformMain). Each command is typed while
# hidden and shown once its prompt is back, so every frame of the text golden is a finished screen
# and the golden is the same on every play.
#
# "Its prompt is back" is a Wait+Screen on the command's own echoed line (qits-3682, qits-3687),
# never a bare `Wait /^\$$/` alone: that one checks only the cursor's line, so while the shell's
# echo lags behind the keys vhs types it finds the previous command's prompt and returns at once.
# Where the output runs past the recorded screen, the screen wait on the echo comes first and the
# cursor wait after it. TapesPromptWaitTest holds every *-cli tape to this.
Set Shell bash
Set FontFamily "DejaVu Sans Mono"
Set FontSize 14
Set Width 930
Set Height 504
Set Padding 0
Set TypingSpeed 10ms
Set WaitTimeout 60s
Env PROMPT_COMMAND "sleep 2"
Env TZ "UTC"
Env LANG "C.UTF-8"
Env QITS_TOKEN "qits-tapes-not-a-token"

# The shell, with a fixed prompt. bash's first prompt waits for PROMPT_COMMAND's sleep, so the
# frames vhs takes while it applies the settings above are all of an empty screen.
Hide
Type "unset PROMPT_COMMAND; export PS1='$ '; clear"
Enter
Wait+Screen /^\$\s*$/

Hide
Type "source tapes/scenes/update.sh"
Enter
Wait+Screen /(?m)^\$ source tapes\/scenes\/update\.sh\s*$(?s:.*)^\$\s*$/

Hide
Type "./qits update"
Enter
Wait+Screen /(?m)^\$ \.\/qits update\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "unset QITS_TOKEN; export XDG_CONFIG_HOME=/tmp/qits-tapes/update/config"
Enter
Wait+Screen /(?m)^\$ unset QITS_TOKEN; export XDG_CONFIG_HOME=\/tmp\/qits-tapes\/update\/config\s*$(?s:.*)^\$\s*$/

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type `./qits update --check | sed "s/$this_build/<this build>/"`
Enter
Wait+Screen /(?m)^\$ \.\/qits update --check \| sed "s\/\$this_build\/<this build>\/"\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type `./qits update | sed "s/$this_build/<this build>/"`
Enter
Wait+Screen /(?m)^\$ \.\/qits update \| sed "s\/\$this_build\/<this build>\/"\s*$(?s:.*)^\$\s*$/
Type "./qits -V"
Enter
Wait+Screen /(?m)^\$ \.\/qits -V\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s
