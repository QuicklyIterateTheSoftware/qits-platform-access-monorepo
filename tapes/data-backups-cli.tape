# Platform data backups: overview, component details, and component restore dry-run.
state a component with recorded backups
$ qits data-backups list
$ qits data-backups show --project qits --component qits-release-service
$ qits data-backups show --project qits --component qits-release-service -o json | head -n 20
$ qits data-backups restore --project qits --component qits-release-service --dry-run
$ qits data-backups restore --project qits --component qits-release-service --dry-run -o json
