# qits dns, on the command line: every name qits-dns serves with its zone, tunnel and overlay
# answers, the shadow report with its expected marks and its summary line, the --check exit code,
# and an override the fake refuses (qits-3268). The answers are qits-dns' golden master of a
# platform with public and private names.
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
Set Width 1200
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
Type "qits dns records"
Enter
Wait+Screen /(?m)^\$ qits dns records\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits dns shadow"
Enter
Wait+Screen /(?m)^\$ qits dns shadow\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits dns shadow --check; echo exit $?"
Enter
Wait+Screen /(?m)^\$ qits dns shadow --check; echo exit \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type `qits dns targets set qits-ci --target service --reason "the edge is down"`
Enter
Wait+Screen /(?m)^\$ qits dns targets set qits-ci --target service --reason "the edge is down"\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s
