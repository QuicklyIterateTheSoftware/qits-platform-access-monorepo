state a connected target with leases
$ qits targets list
$ qits targets leases
state a target asked for by its name
$ qits targets show --target lab
$ qits targets leases --target lab
$ qits targets work-volumes list --target lab
state no target
$ qits targets list
$ qits targets create --name lab
state no target of that name
$ qits targets show --target nowhere
