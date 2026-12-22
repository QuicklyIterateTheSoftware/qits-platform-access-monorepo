state an agent declaring a timer
$ qits wait --agent 00000000-0000-4000-8000-0000000000a1 --after 2h --label 'sweep cancelled runs'
$ qits wait --agent 00000000-0000-4000-8000-0000000000a1 --until 2026-01-03T12:00:00Z
state an agent with an open wait
$ qits wait work contract-00000001-9 --status VERIFIED --agent 00000000-0000-4000-8000-0000000000a1
$ qits wait list --agent 00000000-0000-4000-8000-0000000000a1
$ qits wait cancel 00000000-0000-4000-8000-0000000000b1 --agent 00000000-0000-4000-8000-0000000000a1
state an agent declaring a wait on a release request
$ qits wait release-request 00000000-0000-4000-8000-0000000000c1 --agent 00000000-0000-4000-8000-0000000000a1
state a project agent declaring a wait on a live branch
$ qits wait branch ticket/contract-00000001-9 --until live
