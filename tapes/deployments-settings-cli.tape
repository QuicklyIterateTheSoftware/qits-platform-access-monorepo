state an application with settings in an environment
$ echo debug | qits deployments settings set --application contract-app-00000001 --environment contract-00000001 --key LOG_LEVEL
state an application whose settings changed since its deployment
$ qits deployments settings preview --application contract-app-00000001 --environment contract-00000001
