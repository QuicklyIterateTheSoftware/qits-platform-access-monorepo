# What a person decides about a request.
state a release request waiting for approval by a person
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 approve --request 00000000-0000-4000-8000-000000000011 --note "Read the diff."
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 decline --request 00000000-0000-4000-8000-000000000011 --note "The README promises too much."
state a release request held by an upstream request
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 override --request 00000000-0000-4000-8000-000000000011 --upstream csl-rr-1 --note "A change of the documentation only."
state a mirrored release request waiting for release memory
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 relocate --request 00000000-0000-4000-8000-000000000011
state a mirrored release request whose build failed
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 rerun --request 00000000-0000-4000-8000-000000000011 --phase QA
state a release request carrying a dependency bump
$ qits release-request --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 regenerate --request 00000000-0000-4000-8000-000000000011 --kind cli-tapes
