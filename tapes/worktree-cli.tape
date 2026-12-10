# qits worktree, on the command line: an item's worktrees in a long-running agent's container. The
# scene (tapes/scenes/worktree.sh) is a wrapper clone with one submodule, and item qits-7's two
# worktrees beside it with the item's own Maven repository. show prints the worktrees and the Maven
# flags; drop-artifact deletes one stale version from the item's Maven repository; remove takes the
# service's worktree away through the submodule's clone; and with QITS_WORKTREE_COMMANDS=false, as
# the delivery desk and its refinement rooms run, the group refuses and names the variable (exit 2).
#
# take, create and finish read the item from the platform and take, the first, a write the tapes'
# fake refuses; WorktreeCommandsTest drives them against real repositories and a fake platform. The
# commands shown here ask the platform nothing. Each command is typed while hidden and shown once
# its prompt is back, so every frame of the text golden is a finished screen. No -tui tape: the
# group is LOCAL, and TapesCoverageTest lists it as CLI-only.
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
Type "source tapes/scenes/worktree.sh"
Enter
Wait+Screen /(?m)^\$ source tapes\/scenes\/worktree\.sh\s*$/
Wait /^\$$/

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits worktree show qits-7"
Enter
Wait+Screen /(?m)^\$ qits worktree show qits-7\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "qits worktree drop-artifact qits-7 eu.wohlben.qits:qits-demo-javalib:2026.101.90000"
Enter
Wait+Screen /(?m)^\$ qits worktree drop-artifact qits-7 eu\.wohlben\.qits:qits-demo-javalib:2026\.101\.90000\s*$(?s:.*)^\$\s*$/
Type "qits worktree remove qits-7 --repo qits-demo-service"
Enter
Wait+Screen /(?m)^\$ qits worktree remove qits-7 --repo qits-demo-service\s*$(?s:.*)^\$\s*$/
Type "qits worktree show qits-7"
Enter
Wait+Screen /(?m)^\$ qits worktree show qits-7\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s

Hide
Type "clear"
Enter
Wait+Screen /^\$\s*$/
Type "QITS_WORKTREE_COMMANDS=false qits worktree show qits-7"
Enter
Wait+Screen /(?m)^\$ QITS_WORKTREE_COMMANDS=false qits worktree show qits-7\s*$(?s:.*)^\$\s*$/
Type "echo $?"
Enter
Wait+Screen /(?m)^\$ echo \$\?\s*$(?s:.*)^\$\s*$/
Show
Sleep 2s
