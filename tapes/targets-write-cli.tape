state a registered runner
$ qits targets rotate-token --target 00000000-0000-4000-8000-000000000001
state a connected target
$ qits targets update --target 00000000-0000-4000-8000-000000000001 --reserved-workspace 2 --reserved-desk 1
$ qits targets update --target 00000000-0000-4000-8000-000000000001 --name lab
$ qits targets healthcheck --target 00000000-0000-4000-8000-000000000001
state a target sized by its memory
$ qits targets recalculate --target 00000000-0000-4000-8000-000000000001
state a target keeping a node mirror
$ qits targets reset-mirror --target 00000000-0000-4000-8000-000000000001 --mirror git
state a target pinned to its own node mirror image
$ qits targets mirror-image set --target 00000000-0000-4000-8000-000000000001 --image registry.example/qits/qits-mirror-node-go:2026.1224.33746
$ qits targets mirror-image clear --target 00000000-0000-4000-8000-000000000001
state a quarantined target
$ qits targets greenlight --target 00000000-0000-4000-8000-000000000001
state a declared target
$ qits targets healthcheck --target 00000000-0000-4000-8000-000000000001
$ qits targets delete --target 00000000-0000-4000-8000-000000000001
