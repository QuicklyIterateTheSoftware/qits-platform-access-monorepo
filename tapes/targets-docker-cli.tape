state a connected target with a lease container
$ qits targets docker ps --target lab
$ qits targets docker df --target lab
$ qits targets docker audit --target lab
$ qits targets docker inspect --target lab qits-system-runner-lease-00000000-0000-4000-8000-000000000002-00000000 | head -n 25
$ qits targets docker volume --target lab qits-system-runner-work-ws-17-00000000
$ qits targets docker stop --target lab qits-system-runner-lease-00000000-0000-4000-8000-000000000002-00000000
$ qits targets docker rm --target lab qits-system-runner-lease-00000000-0000-4000-8000-000000000002-00000000
