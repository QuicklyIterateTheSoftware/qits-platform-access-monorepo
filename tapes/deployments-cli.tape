state an environment
$ qits deployments environments
state an application running in an environment
$ qits deployments applications
state an application deployed in an environment
$ qits deployments list --environment 00000000-0000-4000-8000-000000000001
state a private service whose resolvers drift
$ qits deployments resolver-drift
$ qits deployments resolver-drift align
state an application with settings in an environment
$ qits deployments settings list --application contract-app-00000001 --environment contract-00000001
$ qits deployments settings list --application contract-app-00000001 --environment contract-00000001 -o json
$ qits deployments settings delete --application contract-app-00000001 --environment contract-00000001 --key LOG_LEVEL
