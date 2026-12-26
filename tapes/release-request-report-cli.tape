state a release request with a test report + a release request that changes the contracts of its repository
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1 --tests
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1 --test 3
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1 --test clock
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1 --coverage
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1 --contracts
state a release request whose changed lines are compared in part + a release request whose contract changes are compared in part
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1 --coverage
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1 --contracts
state a release request whose test report was pruned + a release request that changes no contract of its repository
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1
state a release request without a test report + a folded release request on a released version
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1
