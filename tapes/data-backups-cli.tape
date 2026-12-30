# Platform data backups: overview and one component's databases, directories, exclusions and restore test.
state a component with recorded backups
$ qits data-backups list
$ qits data-backups show --project qits --component qits-release-service
$ qits data-backups show --project qits --component qits-release-service -o json | head -n 20
