# The containers that the agents run for consumers.
state a running container, asked by an admin
$ qits nodes containers list
$ qits nodes containers show 00000000-0000-4000-8000-000000000001
state a running container whose node answers for its logs, asked by an admin
$ qits nodes containers logs 00000000-0000-4000-8000-000000000001 --cursor 1767600000000000000-1 --limit 100
state a running container, asked by an admin
$ qits nodes containers stop 00000000-0000-4000-8000-000000000001
state a stopped container, asked by an admin
$ qits nodes containers start 00000000-0000-4000-8000-000000000001
$ qits nodes containers give-up 00000000-0000-4000-8000-000000000001
# Its volumes are orphans from then on.
state a container that was given up, asked by an admin
$ qits nodes orphans list
$ qits nodes orphans remove --node laptop --kind volume --id 00000000-0000-4000-8000-000000000002
