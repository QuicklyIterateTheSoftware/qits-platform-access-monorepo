# What is in a request, and how its builds went.
state a release request carrying a dependency bump
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 dependencies --request 00000000-0000-4000-8000-000000000011
state a release request folded again after its release failed
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 builds --request 00000000-0000-4000-8000-000000000011
state a project whose mirrored apps released parity reports
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 parity
state no release request with the given id
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 builds --request 00000000-0000-4000-8000-000000000099
