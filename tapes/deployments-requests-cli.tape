# A deployment that waits for a person.
state a deployment request held for approval
$ qits deployments requests show --request 00000000-0000-4000-8000-000000000002
$ qits deployments requests approve --request 00000000-0000-4000-8000-000000000002
state a deployment request held for decline
$ qits deployments requests decline --request 00000000-0000-4000-8000-000000000002 --note "the change is wrong"
