# qits parity, on the command line: the project's CLI/landing parity, each mirrored app's report at
# its newest release, as a table and as JSON, and an ignore the platform refuses - ignoring an entry
# is a person's with qits:admin, so this token is refused (403, exit 1) and told to file a ticket
# instead. The answers are qits-release's golden masters. The table is wider than the terminal, and
# wraps as it would for a person.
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
Type "qits parity --project contract-00000001 list"
Enter
Wait+Screen /(?m)^\$ qits parity --project contract-00000001 list\s*$/
Wait /^\$$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits parity --project contract-00000001 list -o json"
Enter
Wait+Screen /(?m)^\$ qits parity --project contract-00000001 list -o json\s*$/
Wait /^\$$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits parity --project contract-00000001 ignore --provider qits-observability-goservice --operation getMemoryReport --made-by contract-suite-app --reason 'no memory report yet'"
Enter
Wait+Screen /(?m)^\$ qits parity --project contract-00000001 ignore --provider qits-observability-goservice --operation\s*getMemoryReport --made-by contract-suite-app --reason 'no memory report yet'\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s
