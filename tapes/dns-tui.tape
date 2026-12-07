# qits dns, in qits tui: the dns group, its records, and the run's answer
# (qits-3268). The filter "dns" also keeps deployments, whose description names DNS servers,
# and deployments comes first, so Down 1 moves the cursor to dns.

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
Wait /^\$$/

Hide
Type "qits tui"
Enter
Wait+Screen /⌃R run · q quit/
Sleep 500ms
Show
Sleep 1s

Hide
Type "/dns "
Down 1
Wait+Screen /(?s)\/dns  ┐.*│ . dns *▸/
Sleep 500ms
Show
Sleep 1s

Hide
Enter
Wait+Screen /┌ dns ─/
Sleep 500ms
Show
Sleep 1s

Hide
Type "/records "
Wait+Screen /(?s)\/records  ┐.*│ . records +▸/
Sleep 500ms
Show
Sleep 1s

Hide
Enter
Wait+Screen /┌ dns ▸ records ─/
Sleep 500ms
Show
Sleep 1s

Hide
Ctrl+R
Wait+Screen /exit 0/
Sleep 500ms
Show
Sleep 2s

Hide
Type "q"
Wait /^\$$/
Sleep 500ms
Show
Sleep 500ms
