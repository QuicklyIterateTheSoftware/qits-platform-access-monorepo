state a project with steps running, next and waiting
$ qits release-request list --project 00000000-0000-4000-8000-000000000001
state a project with a finalized release request
$ qits release-request list --project 00000000-0000-4000-8000-000000000001 --state all
state a repository with a branch to release
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 create --branch ticket/qits-12
state a folded release request with two branches
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 join --request csa-rr-1 --branch ticket/qits-13
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 move --request csa-rr-1 --branch ticket/qits-12 --reason "It conflicts with ticket/qits-13."
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 hold-deploy --request csa-rr-1 --reason "The owner tries the new login first."
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 withdraw --request csa-rr-1 --reason "The log view moves."
state no release request with the given id
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 withdraw --request 00000000-0000-4000-8000-000000000099
