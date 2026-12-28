state a target asked for by its name
$ qits targets maintenance start --target lab --until 2h --reason "kernel upgrade" --end-leases
state a target in maintenance
$ qits targets maintenance schedule add --target 00000000-0000-4000-8000-000000000001 --days SAT,SUN --start 22:00 --end 06:00 --zone Europe/Berlin --reason "nightly backups"
$ qits targets maintenance end --target 00000000-0000-4000-8000-000000000001
state a target with a maintenance schedule
$ qits targets maintenance schedule list --target 00000000-0000-4000-8000-000000000001
$ qits targets maintenance schedule remove --target 00000000-0000-4000-8000-000000000001 --schedule 00000000-0000-4000-8000-000000000003
state a target pinned to its own runner image
$ qits targets runner-image set --target 00000000-0000-4000-8000-000000000001 --image registry.qits.example.test/qits/qits-system-runner:2026.1
$ qits targets runner-image clear --target 00000000-0000-4000-8000-000000000001
# The old VPN goes for some minutes, in maintenance only.
state a target in maintenance
$ qits targets tunnel-pause --target 00000000-0000-4000-8000-000000000001 --minutes 15 --reason nodes-15
