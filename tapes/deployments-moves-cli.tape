# The move of a service to another node: only asked, begun, and refused.
state a service that can move to another node, only asked
$ qits deployments move --application contract-app --environment dev --to workstation --check
state a service that can move to another node
$ qits deployments move --application contract-app --environment dev --to workstation
state services that were moved
$ qits deployments moves
$ qits deployments moves | cat
state a service that keeps data on its node
$ qits deployments move --application contract-app --environment dev --to workstation --check
