state a queue with an item in work
# The queue that gives work to the workers.
$ qits work queue
$ qits work queue set --help
$ qits work queue set --mode DRY --per-worker 12 --target-per-worker 12 --new-worker-at 6 --workers-per-workspace 2 --max-worker-workspaces 3 -o json | head -n 17
# The workers, and what each one holds.
$ qits workers list
$ qits workers create
$ qits workers end --help
$ qits workers end --worker 00000000-0000-4000-8000-000000000002 --reason "It is not needed."
