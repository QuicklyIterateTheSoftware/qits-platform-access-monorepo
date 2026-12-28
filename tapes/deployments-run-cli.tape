# What an operator does with an application that runs, by its name.
state an application asked for by its name
$ qits deployments redeploy --application contract-app-00000001 --environment contract-00000001
$ qits deployments retire --application contract-app-00000001 --environment contract-00000001
state an application to roll back asked for by its name
$ qits deployments rollback --application contract-app-00000001 --environment contract-00000001 --version 2026.101.110000 --reason "the newer version answers 500"
state an application with a rollback floor
$ qits deployments rollback --application contract-app --environment dev --version 2026.1.1 --reason "trying older version"
state a retired application asked for by its name
$ qits deployments decommission --application contract-app-00000001 --environment contract-00000001
$ qits deployments decommissions --application contract-app-00000001 --environment contract-00000001
state no application of that name
$ qits deployments retire --application contract-app-00000001 --environment contract-00000001
state an application name without its environment
$ qits deployments retire --application contract-app-00000001
