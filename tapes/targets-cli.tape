state a target reporting its usage
$ qits targets usage
$ qits targets usage -o json | head -n 25
$ qits targets disk-history --target lab
$ qits targets disk-history --target lab --hours 240 -o json
state a single-node swarm
$ qits targets swarm-services
state a running workspace lease
$ qits targets leases show 00000000-0000-4000-8000-000000000002
$ qits targets leases end 00000000-0000-4000-8000-000000000002
state no such lease
$ qits targets leases show 00000000-0000-4000-8000-000000000002
state an unused work volume
$ qits targets work-volumes purge qits-workspaces-goservice ws-17
