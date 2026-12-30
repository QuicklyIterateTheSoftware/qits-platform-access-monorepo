state nodes, asked by an admin
$ qits nodes list
$ qits nodes show --node laptop
$ qits nodes paths --node laptop
$ qits nodes disk-history --node laptop
$ qits nodes disk-history --node laptop --hours 240 -o json
$ qits nodes direct list
state a node whose health check fails, asked by an admin
$ qits nodes list
$ qits nodes show --node laptop
state a suggested direct connection, asked by an admin
$ qits nodes suggestions list
state no nodes, asked by an admin
$ qits nodes list
state nodes, asked by an admin
$ qits nodes update show
state an update of the agents that has stopped, asked by an admin
$ qits nodes update show
state the resources of nodes, asked by an agent of the platform
$ qits nodes resources
$ qits nodes resources -o json | head -n 28
state a node with allotments, asked by an admin
$ qits nodes allotments list --node laptop
