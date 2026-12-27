# What an agent said and did.
state a resolved workspace slot with an archived agent session
$ qits agents sessions 00000000-0000-4000-8000-0000000000a1
$ qits agents transcript 00000000-0000-4000-8000-0000000000a1 00000000-0000-4000-8000-0000000000d1
$ qits agents transcript 00000000-0000-4000-8000-0000000000a1 00000000-0000-4000-8000-0000000000d1 --limit 1
$ qits agents transcript 00000000-0000-4000-8000-0000000000a1 00000000-0000-4000-8000-0000000000d1 --limit 1 --before 156
state a workspace daemon with an agent that has taken turns
$ qits agents chat 00000000-0000-4000-8000-0000000000a1
state an agent with a saved prompt draft
$ qits agents draft show 00000000-0000-4000-8000-0000000000a1
$ qits agents draft save 00000000-0000-4000-8000-0000000000a1 "Check the rounding."
$ qits agents draft discard 00000000-0000-4000-8000-0000000000a1
state an agent with no prompt draft
$ qits agents draft show 00000000-0000-4000-8000-0000000000a1
