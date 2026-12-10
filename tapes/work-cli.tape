# qits work, on the command line: a project's work items of every archetype and status, as a table
# and as JSON, and a write the platform refuses - blocking an item, which a qits:agent token may
# not do (403, exit 1). The answers are qits-projects' golden masters; --project is the slug, as
# the screen's dropdown fills it in.
# Last, the options a project's long-running agent picks its next work with (epic qits-2520). They
# are shown as help, because the fake platform replays one unfiltered list whatever the query asks.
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
Type "qits work list --project contract-00000001"
Enter
Wait+Screen /(?m)^\$ qits work list --project contract-00000001\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits work list --project contract-00000001 -o json"
Enter
Wait+Screen /(?m)^\$ qits work list --project contract-00000001 -o json\s*$/
Wait /^\$$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits work --entity contract-00000001-1 block --reason 'Waiting on the DB team.'"
Enter
Wait+Screen /(?m)^\$ qits work --entity contract-00000001-1 block --reason 'Waiting on the DB team\.'\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits work list --help | grep -A 2 -E -- '--(unassigned|by-priority|limit|assigned-to-me)'"
Enter
Wait+Screen /(?m)^\$ qits work list --help \| grep -A 2 -E -- '--\(unassigned\|by-priority\|limit\|assigned-to-me\)'\s*$/
Wait /^\$$/
Show
Sleep 2s
