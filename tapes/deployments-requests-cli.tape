# A deployment that waits for a person.
state a deployment request held for approval
$ qits deployments requests show --request 00000000-0000-4000-8000-000000000002
$ qits deployments requests approve --request 00000000-0000-4000-8000-000000000002
state a deployment request held for decline
$ qits deployments requests decline --request 00000000-0000-4000-8000-000000000002 --note "the change is wrong"
# It waits for a release request of another project, and starts by itself then.
state a held deployment request that can wait for a release request
$ qits deployments requests auto-resolve --request 00000000-0000-4000-8000-000000000001 --when-request qprgs-rr-203
state a held deployment request that waits for a release request
$ qits deployments requests show --request 00000000-0000-4000-8000-000000000001
$ qits deployments requests auto-resolve off --request 00000000-0000-4000-8000-000000000001
state a held deployment request and a release request nobody knows
$ qits deployments requests auto-resolve --request 00000000-0000-4000-8000-000000000001 --when-request qprgs-rr-999
# Or it waits for a toggle.
state a held deployment request that can wait for a toggle
$ qits deployments requests auto-resolve --request 00000000-0000-4000-8000-000000000001 --when-toggle new-ui --value on
# What it waited for was withdrawn, so a person has to decide.
state a held deployment request whose criterion can no longer be met
$ qits deployments requests show --request 00000000-0000-4000-8000-000000000001
state a deployment request started by its criterion
$ qits deployments requests show --request 00000000-0000-4000-8000-000000000001
