# qits docker-credential, on the command line: Docker's credential helper, given what Docker gives
# it. It answers only on a workstation signed in with `qits login`; with a workspace token
# (QITS_TOKEN, the fake one tapes/prepare.sh sets) `get` answers "credentials not found in native
# keychain" and exits 1 for every registry, which Docker reads as no login. `list` prints {}.
# Without an action it refuses (exit 2). No platform call is made.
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
Type "printf 'registry.qits.example.test' | qits docker-credential get"
Enter
Wait+Screen /(?m)^\$ printf 'registry\.qits\.example\.test' \| qits docker-credential get\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "printf '' | qits docker-credential list"
Enter
Wait+Screen /(?m)^\$ printf '' \| qits docker-credential list\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits docker-credential"
Enter
Wait+Screen /(?m)^\$ qits docker-credential\s*$/
Wait /^\$$/
# Below the recorded screen: the usage above fills the text frame, so no screen wait can see this
# line, and the frame is the same whenever it lands; only the GIF shows it.
Type "echo $?"
Enter
Wait /^\$$/
Show
Sleep 2s
