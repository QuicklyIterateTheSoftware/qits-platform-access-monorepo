state a project with agents needing attention
$ qits agents list --state ACTIVE
state an agent working on a ticket
$ qits agents show 00000000-0000-4000-8000-0000000000a1
$ qits agents prompt 00000000-0000-4000-8000-0000000000a1 "Check the rounding first."
$ qits agents stop 00000000-0000-4000-8000-0000000000a1
state an agent in the middle of a turn
$ qits agents interrupt 00000000-0000-4000-8000-0000000000a1
state a stopped workspace slot
$ qits agents restart 00000000-0000-4000-8000-0000000000a1
state an agent holding a commissioned token
$ qits agents renew-token 00000000-0000-4000-8000-0000000000a1
$ qits agents cancel-renew-token 00000000-0000-4000-8000-0000000000a1
state an agent waiting for a workspace slot
$ qits agents discard 00000000-0000-4000-8000-0000000000a5
state an agent with leftover work
$ qits agents discard 00000000-0000-4000-8000-0000000000a1
state no agent with that id
$ qits agents show 00000000-0000-4000-8000-0000000000a9
state a resolved workspace slot with an archived agent session
$ qits agents usage 00000000-0000-4000-8000-0000000000a1
