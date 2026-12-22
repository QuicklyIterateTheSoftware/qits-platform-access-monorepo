# The front desk and the named agents of a project.
state a project whose front desk is running
$ qits projects desk prompt --project 00000000-0000-4000-8000-000000000001 What is ready for dev?
$ qits projects desk answer --project 00000000-0000-4000-8000-000000000001
state a project whose desk received a trigger message
$ qits projects desk triggers --project 00000000-0000-4000-8000-000000000001
state a project whose named agent is running
$ qits projects agents list --project 00000000-0000-4000-8000-000000000001
$ qits projects agents prompt --project 00000000-0000-4000-8000-000000000001 --name ui-builder Pitch a calmer header.
$ qits projects agents answer --project 00000000-0000-4000-8000-000000000001 --name ui-builder
state a daemon that drove one agent session
$ qits projects agent-sessions --project 00000000-0000-4000-8000-000000000001
