# qits artifacts, on the command line: its argument checks only, each refusing before anything is
# sent (exit 1). `qits artifacts publish` is a CI step's: it reaches the store at
# https://registry.qits.<QITS_DOMAIN>, which no QITS_URL_* overrides, so the fake platform cannot
# stand in for it, and there is no screen tape for a command that belongs in a CI step.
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
Type "qits artifacts publish exists daemon qits-platform-access-cli"
Enter
Wait+Screen /(?m)^\$ qits artifacts publish exists daemon qits-platform-access-cli\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits artifacts publish exists bogus qits-platform-access-cli 2100.1.0"
Enter
Wait+Screen /(?m)^\$ qits artifacts publish exists bogus qits-platform-access-cli 2100\.1\.0\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s
