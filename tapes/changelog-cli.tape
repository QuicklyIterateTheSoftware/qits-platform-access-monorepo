# qits changelog, on the command line: the commit message of a dependency-bump step, from the
# changes it applied and its body (the scene, tapes/scenes/changelog.sh); no change carries a
# changelog, so nothing is fetched. Then a missing --group, which it refuses (exit 1). There is no
# screen tape: it belongs in qits-maintenance's bump step.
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
Type "source tapes/scenes/changelog.sh"
Enter
Wait+Screen /(?m)^\$ source tapes\/scenes\/changelog\.sh\s*$(?s:.*)^\$\s*$/

Hide
Type "cat applied.tsv"
Enter
Wait+Screen /(?m)^\$ cat applied\.tsv\s*$(?s:.*)^\$\s*$/
Type "qits changelog bump-message --group golden-masters --applied applied.tsv --body body.txt"
Enter
Wait+Screen /(?m)^\$ qits changelog bump-message --group golden-masters --applied applied\.tsv --body body\.txt\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits changelog bump-message --applied applied.tsv --body body.txt"
Enter
Wait+Screen /(?m)^\$ qits changelog bump-message --applied applied\.tsv --body body\.txt\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s
