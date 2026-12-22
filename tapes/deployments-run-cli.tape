# What an operator does with an application that runs, by its name.
state an application asked for by its name
$ qits deployments redeploy --application contract-app-00000001 --environment contract-00000001
$ qits deployments retire --application contract-app-00000001 --environment contract-00000001
state an application serving with a rollback version
$ qits deployments rollback --application 00000000-0000-4000-8000-000000000001:contract-app-00000001 --version 2026.101.110000 --reason "the newer version answers 500"
state a retired application asked for by its name
$ qits deployments decommission --application contract-app-00000001 --environment contract-00000001
$ qits deployments decommissions --application contract-app-00000001 --environment contract-00000001
state no application of that name
$ qits deployments retire --application contract-app-00000001 --environment contract-00000001
state an application name without its environment
$ qits deployments retire --application contract-app-00000001
