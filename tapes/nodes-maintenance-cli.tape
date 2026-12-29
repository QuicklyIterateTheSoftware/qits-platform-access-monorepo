# The maintenance windows of a node: one by hand, and recurring ones.
state a node in maintenance, asked by an admin
$ qits nodes maintenance show --node laptop
# What a window with stop would stop is in running, and what it has stopped in stopped.
$ qits nodes maintenance show --node laptop -o json | tail -n 12
$ qits nodes maintenance start --node laptop --until 2h --reason "kernel upgrade" --containers stop
$ qits nodes maintenance end --node laptop
$ qits nodes maintenance schedule list --node laptop
$ qits nodes maintenance schedule add --node laptop --days SAT,SUN --start 22:00 --end 06:00 --zone Europe/Berlin --reason backups
$ qits nodes maintenance schedule remove --node laptop --schedule 00000000-0000-4000-8000-000000000003
state nodes, asked by an admin with wrong values
$ qits nodes maintenance start --node laptop --until tomorrow
state no such target, asked by an admin
$ qits nodes maintenance show --node nowhere
# An agent reads the windows, but sets none. It learns which role does.
state nodes, asked by an agent of the platform
$ qits nodes maintenance start --node laptop --until 2h
$ qits nodes maintenance end --node laptop
$ qits nodes maintenance schedule add --node laptop --start 03:00 --end 04:00 --zone UTC
$ qits nodes maintenance schedule remove --node laptop --schedule 00000000-0000-4000-8000-0000000000ff
