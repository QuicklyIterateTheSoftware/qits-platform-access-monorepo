state a project with steps running, next and waiting
$ qits release-request steps --project 00000000-0000-4000-8000-000000000001
$ qits release-request step 322 --project 00000000-0000-4000-8000-000000000001
$ qits release-request cancel-step 322 --project 00000000-0000-4000-8000-000000000001 --reason "Superseded by a fix."
state a mirrored release request whose build failed
$ qits release-request step 104 --project 00000000-0000-4000-8000-000000000001 --logs
$ qits release-request rerun-step 104 --project 00000000-0000-4000-8000-000000000001
state a release preparer with a command running and one waiting
$ qits release-request preparers
state a project with a flaky test
$ qits release-request flaky-tests --project 00000000-0000-4000-8000-000000000001
state a failed release request with its measured use
$ qits release-request usage --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1
