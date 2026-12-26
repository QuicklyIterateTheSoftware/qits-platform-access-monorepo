state a release request whose running build step counted failed tests
$ qits release-request step 104 --project 00000000-0000-4000-8000-000000000001
$ qits release-request list --project 00000000-0000-4000-8000-000000000001
state a release request whose running build step counted a part of its tests
$ qits release-request steps --project 00000000-0000-4000-8000-000000000001
$ qits release-request list --project 00000000-0000-4000-8000-000000000001
state a release request whose running build step counts the tests of its repository for the first time
$ qits release-request step 104 --project 00000000-0000-4000-8000-000000000001
