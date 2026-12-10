# qits git-credential, on the command line: Git's credential helper, given what Git gives it. With
# a workspace token (QITS_TOKEN) `get` answers the platform's git host,
# https://githost.qits.<QITS_DOMAIN>, with that token - the fake one tapes/prepare.sh sets - and
# answers no other host, so Git asks its other helpers. Without an action it refuses (exit 2).
# No platform call is made.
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
Type "printf 'protocol=https\nhost=githost.qits.example.test\n\n' | qits git-credential get"
Enter
Wait+Screen /(?m)^\$ printf 'protocol=https\\nhost=githost\.qits\.example\.test\\n\\n' \| qits git-credential get\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "printf 'protocol=https\nhost=github.com\n\n' | qits git-credential get"
Enter
Wait+Screen /(?m)^\$ printf 'protocol=https\\nhost=github\.com\\n\\n' \| qits git-credential get\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits git-credential"
Enter
Wait+Screen /(?m)^\$ qits git-credential\s*$/
Wait /^\$$/
# Below the recorded screen: the usage above fills the text frame, so no screen wait can see this
# line, and the frame is the same whenever it lands; only the GIF shows it.
Type "echo $?"
Enter
Wait /^\$$/
Show
Sleep 2s
