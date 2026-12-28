# The logs, a command inside, and the clean-up. A clean-up is a rehearsal unless told otherwise.
state a connected target with a lease container
$ qits targets docker logs --target 00000000-0000-4000-8000-000000000001 qits-system-runner-lease-00000000-0000-4000-8000-000000000002-00000000
$ qits targets docker logs --lease 00000000-0000-4000-8000-000000000002
$ qits targets docker exec --target 00000000-0000-4000-8000-000000000001 qits-system-runner-lease-00000000-0000-4000-8000-000000000002-00000000 -- cat /etc/hostname
$ qits targets docker volumes --target 00000000-0000-4000-8000-000000000001 --size
$ qits targets docker gc images --target 00000000-0000-4000-8000-000000000001
$ qits targets docker gc volumes --target 00000000-0000-4000-8000-000000000001
$ qits targets docker gc build-cache --target 00000000-0000-4000-8000-000000000001 --no-dry-run
$ qits targets use-off --target 00000000-0000-4000-8000-000000000001 --reason nodes-15
