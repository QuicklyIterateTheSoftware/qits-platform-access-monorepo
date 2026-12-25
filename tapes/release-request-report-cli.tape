state a release request with a test report
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1 --tests
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1 --test 3
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1 --test clock
state a release request whose test report was pruned
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1
state a release request without a test report
$ qits release-request report --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1
