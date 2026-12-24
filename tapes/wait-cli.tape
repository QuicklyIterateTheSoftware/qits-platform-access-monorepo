state an agent declaring a timer
$ qits wait --agent 00000000-0000-4000-8000-0000000000a1 --after 2h --label 'sweep cancelled runs'
$ qits wait --agent 00000000-0000-4000-8000-0000000000a1 --until 2026-01-03T12:00:00Z
state an agent with an open wait for a work item
$ qits wait --agent 00000000-0000-4000-8000-0000000000a1 --work qits-123 --after 30m --label 'look at the deploy again'
$ qits wait list --agent 00000000-0000-4000-8000-0000000000a1 --work qits-123
state a project agent declaring a wait for a work item
$ qits wait work qits-123 --status VERIFIED
state a project agent with an open wait
$ qits wait list --work qits-123
$ qits wait cancel 00000000-0000-4000-8000-0000000000bb
state an agent declaring a wait on a pending release request
$ qits wait release-request contract-qits-rr-7 --agent 00000000-0000-4000-8000-0000000000a1 --timeout 2h
state a project agent declaring a wait on a live branch
$ qits wait branch ticket/qits-123 --until live --timeout 2h
