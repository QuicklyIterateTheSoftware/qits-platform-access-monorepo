# The maintenance windows of a node: one by hand, and recurring ones.
state a node in maintenance, asked by an admin
$ qits nodes maintenance show --node laptop
# What a window with stop would stop is in running, and what it has stopped in stopped.
$ qits nodes maintenance show --node laptop -o json | tail -n 12
# A stop asks first, and names what it stops: here nothing runs any more. A script or an agent passes --yes.
$ qits nodes maintenance start --node laptop --until 2h --reason "kernel upgrade" --containers stop
see Type yes to go on
type yes
press Enter
$ qits nodes maintenance start --node laptop --until 2h --containers stop < /dev/null
$ qits nodes maintenance start --node laptop --starts-at 2020-01-01T00:00:00Z --until 2h
$ qits nodes maintenance end --node laptop
$ qits nodes maintenance schedule list --node laptop
$ qits nodes maintenance schedule add --node laptop --days SAT,SUN --start 22:00 --end 06:00 --zone Europe/Berlin --reason backups
$ qits nodes maintenance schedule add --node laptop --days SAT,SUN --start 22:00 --end 06:00 --zone Europe/Berlin --containers stop
see Type yes to go on
type no
press Enter
$ qits nodes maintenance schedule remove --node laptop --schedule 00000000-0000-4000-8000-000000000003
# One that holds can be ended for this time.
$ qits nodes maintenance schedule end --node laptop --schedule 00000000-0000-4000-8000-000000000003
state a node whose recurring maintenance holds, asked by an admin
$ qits nodes maintenance schedule end --node laptop --schedule 00000000-0000-4000-8000-000000000003
# With --started-at only the one that is meant is ended, never the next one.
state a node whose recurring maintenance holds, asked by an admin for the occurrence before
$ qits nodes maintenance schedule end --node laptop --schedule 00000000-0000-4000-8000-000000000003 --started-at 2026-01-04T00:00:00Z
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
