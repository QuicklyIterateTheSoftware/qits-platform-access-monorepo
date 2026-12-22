# What a request changes, and what its release published.
state a folded release request with two branches
$ qits release-request changes --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1
$ qits release-request changes diff --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1 --path README.md
$ qits release-request changes submodule --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1 --path libs/ui
$ qits release-request changes submodule-diff --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1 --path libs/ui --file README.md
$ qits release-request set-priority --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1 --branch ticket/qits-12 --priority HIGH
$ qits release-request artifacts --project 00000000-0000-4000-8000-000000000001 --request csa-rr-1
state a release request waiting for approval by a person
$ qits release-request eligibility --project 00000000-0000-4000-8000-000000000001 --request 00000000-0000-4000-8000-000000000011
state a release request carrying a dependency bump
$ qits release-request waive-automations --project 00000000-0000-4000-8000-000000000001 --request 00000000-0000-4000-8000-000000000011 --sha 0000000000000000000000000000000000000001 --reason "The tapes need a node that is away." --yes
