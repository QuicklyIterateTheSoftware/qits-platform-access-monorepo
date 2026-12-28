state a queue with several harnesses
# Several harnesses take turns: whose turn it is, and who is passed over.
$ qits work queue
$ qits workers list
# New workers run Antigravity first, then Claude Code.
$ qits work queue set --harnesses AGY,CLAUDE -o json | head -n 7
