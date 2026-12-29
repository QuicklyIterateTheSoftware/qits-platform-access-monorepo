# Who writes each service, and the move of one to nodes-control and back.
state services at home in Docker and at nodes-control
$ qits deployments homes list
$ qits deployments homes compare --application contract-app --environment dev
$ qits deployments homes move --application contract-app --environment dev --to nodes
state a service whose move to nodes-control would replace its tasks
$ qits deployments homes compare --application contract-app --environment dev
$ qits deployments homes move --application contract-app --environment dev --to nodes
