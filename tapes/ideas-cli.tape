# qits ideas, on the command line: a project's ideas in rank order, as a table and as JSON, a write
# the platform refuses - archiving an idea, which a qits:agent token may not do (403, exit 1) - and
# a rank that names no anchor, which the CLI refuses before sending anything (exit 2). The answers
# are qits-projects' golden masters.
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
Type "qits ideas list --project contract-00000001"
Enter
Wait+Screen /(?m)^\$ qits ideas list --project contract-00000001\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits ideas list --project contract-00000001 -o json"
Enter
Wait+Screen /(?m)^\$ qits ideas list --project contract-00000001 -o json\s*$/
Wait /^\$$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits ideas --entity 00000000-0000-4000-8000-000000000003 archive --reason 'Folded into the cache epic.'"
Enter
Wait+Screen /(?m)^\$ qits ideas --entity 00000000-0000-4000-8000-000000000003 archive --reason 'Folded into the cache e\s*pic\.'\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits ideas --entity 00000000-0000-4000-8000-000000000003 rank"
Enter
Wait+Screen /(?m)^\$ qits ideas --entity 00000000-0000-4000-8000-000000000003 rank\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s
