# qits checkout sync, on the command line: a workstation clone of a wrapper brought up to date. The
# scene (tapes/scenes/checkout-sync.sh) is a wrapper with a service (which has a nested webui) and a
# library, and a clone of it with every submodule on its own main; the origins have moved on since,
# and the wrapper declares a new submodule. The first sync fast-forwards the wrapper, the service and
# its webui, initialises the new submodule on main, and skips the library, whose tracked file is
# edited here (exit 1). With the edit undone the second sync moves the library too (exit 0). Last,
# the same clone with its root detached at a release tag - a project agent container's checkout -
# is refused, nothing touched (exit 2).
#
# Pure git: the command reads no token and calls no platform, so the fake platform tapes/prepare.sh
# starts (FakePlatformMain) is not asked anything. Each command is typed while hidden and shown
# once its prompt is back, so every frame of the text golden is a finished screen and the golden is
# the same on every play. No -tui tape: the command is LOCAL, and TapesCoverageTest lists it as
# CLI-only.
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
Type "source tapes/scenes/checkout-sync.sh"
Enter
Wait+Screen /(?m)^\$ source tapes\/scenes\/checkout-sync\.sh\s*$/
Wait /^\$$/

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits checkout sync"
Enter
Wait+Screen /(?m)^\$ qits checkout sync\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "git -C components/qits-demo/qits-demo-javalib restore Lib.java"
Enter
Wait+Screen /(?m)^\$ git -C components\/qits-demo\/qits-demo-javalib restore Lib\.java\s*$(?s:.*)^\$\s*$/
Type "qits checkout sync"
Enter
Wait+Screen /(?m)^\$ qits checkout sync\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "git tag 2026.101.90000 && git switch -q --detach 2026.101.90000"
Enter
Wait+Screen /(?m)^\$ git tag 2026\.101\.90000 && git switch -q --detach 2026\.101\.90000\s*$(?s:.*)^\$\s*$/
Type "qits checkout sync"
Enter
Wait+Screen /(?m)^\$ qits checkout sync\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s
