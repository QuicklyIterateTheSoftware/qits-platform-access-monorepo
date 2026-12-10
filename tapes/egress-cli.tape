# qits egress grants, on the command line: every repository's declared outbound routes, as a table
# and as JSON (qits-2611, qits-2616). qits-deployments records no egress-grants state in its golden
# masters yet, so the answer is a fixture (src/test/resources/tapes/egress-grants.json).
#
# Against the fake platform tapes/prepare.sh starts (FakePlatformMain). Each command is typed while
# hidden and shown once its prompt is back, so every frame of the text golden is a finished screen
# and the golden is the same on every play.
#
# "Its prompt is back" is a Wait+Screen on the command's own echoed line followed by a bare `$`,
# never a bare `Wait /^\$$/` (qits-3682). That one checks only the cursor's line, and vhs types
# through the browser, so when the shell's echo lags behind the keys it still finds the PREVIOUS
# command's prompt and returns at once: one regeneration then showed the table where the -o json
# frame belongs. Only the intended command, finished, puts its line and a prompt after it on screen.
# TapesPromptWaitTest holds every *-cli tape to this (qits-3687).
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
Type "qits egress grants list"
Enter
Wait+Screen /(?m)^\$ qits egress grants list\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits egress grants list -o json"
Enter
Wait+Screen /(?m)^\$ qits egress grants list -o json\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s
