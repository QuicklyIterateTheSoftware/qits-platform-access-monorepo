# The swarm services that the agents run, or take over from qits-deployments.
state a healthy service, asked by an admin
$ qits nodes services list
$ qits nodes services show 00000000-0000-4000-8000-000000000001
state a healthy service whose manager answers about logs, asked by an admin
$ qits nodes services logs 00000000-0000-4000-8000-000000000001
$ qits nodes services logs 00000000-0000-4000-8000-000000000001 --task t1k9m3c7r5b8n4d6f0ghw2x5y --limit 100 -o json
state a healthy service whose manager has an older agent, asked by an admin
$ qits nodes services logs 00000000-0000-4000-8000-000000000001
state a healthy service whose manager does not answer about logs, asked by an admin
$ qits nodes services logs 00000000-0000-4000-8000-000000000001
state a healthy service, asked by an admin
$ qits nodes services scale 00000000-0000-4000-8000-000000000001 --replicas 2 --deployment scale-1
$ qits nodes services restart 00000000-0000-4000-8000-000000000001 --deployment restart-1
state a service that was rolled back, asked by an admin
$ qits nodes services results 00000000-0000-4000-8000-000000000001
state a service that nobody has taken over, asked by an admin
$ qits nodes services take-over 00000000-0000-4000-8000-000000000001 --consumer qits-deployments --swarm laptop --application dev:example
state a service that was taken over, asked by an admin
$ qits nodes services hand-back 00000000-0000-4000-8000-000000000001
state a healthy service, asked by an admin
$ qits nodes services remove 00000000-0000-4000-8000-000000000001
state a service that was updated, asked by an admin
$ qits nodes services roll-back 00000000-0000-4000-8000-000000000001 --deployment rollback-1
# There is no version before.
state a healthy service, asked by an admin
$ qits nodes services roll-back 00000000-0000-4000-8000-000000000001 --deployment rollback-1
