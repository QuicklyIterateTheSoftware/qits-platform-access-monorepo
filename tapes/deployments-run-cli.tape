# What an operator does with an application that runs.
state an application running in an environment
$ qits deployments redeploy --application 00000000-0000-4000-8000-000000000001:contract-app-00000001
$ qits deployments retire --application 00000000-0000-4000-8000-000000000001:contract-app-00000001
state an application serving with a rollback version
$ qits deployments rollback --application 00000000-0000-4000-8000-000000000001:contract-app-00000001 --version 2026.101.110000 --reason "the newer version answers 500"
state an application whose only deployment failed
$ qits deployments decommission --application 00000000-0000-4000-8000-000000000001:contract-app-00000001
state an application decommissioned with its artifacts purged
$ qits deployments decommissions --application 00000000-0000-4000-8000-000000000001:contract-app-00000001
