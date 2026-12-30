state a target that has not joined, asked by an admin
$ qits nodes invite --node spare --ttl 60 --memory 256
$ qits nodes invite --node spare --ttl 60 --memory 256 -o json | head -n 8
# The machine has no way to the private network.
state a target that has not joined, asked by an admin for a machine outside
$ qits nodes invite --node spare --outside
state a service without a public address, asked by an admin for a machine outside
$ qits nodes invite --node spare --outside
state no such target, asked by an admin
$ qits nodes invite --node nowhere
# Public endpoints run the standalone public ingress without WireGuard or Docker.
state a signed public-ingress release, asked by an admin
$ qits nodes public-endpoint add --name edge-eu --address 203.0.113.10
state a signed public-ingress release without a public address, asked by an admin
$ qits nodes public-endpoint add --name edge-eu --address 203.0.113.10
state no signed public-ingress release, asked by an admin
$ qits nodes public-endpoint add --name edge-eu --address 203.0.113.10 --outside=false
# A list on stdin is the whole list. Empty stdin shows its schema.
state nodes, asked by an admin
$ echo '{"ports":[{"protocol":"tcp","port":22},{"protocol":"udp","port":53}]}' | qits nodes ports --node laptop
$ qits nodes ports --node laptop </dev/null | head -n 20
$ qits nodes proxy --node laptop --state on
$ echo '{"addresses":[{"address":"203.0.113.9","port":27812}]}' | qits nodes address --node laptop
$ qits nodes memory --node laptop --memory 256
$ qits nodes usable-memory set --node laptop --memory 6144
$ qits nodes usable-memory clear --node laptop
# Each service has its part of the memory of a node, once it is switched on there.
state a node with allotments, asked by an admin
$ qits nodes allotments set --node laptop --service dev-qits-release --percent 45
$ qits nodes allotments clear --node laptop --service dev-qits-release
$ qits nodes allotments switch --node laptop --state off
state nodes, asked by an admin
$ qits nodes direct set --node laptop --to platform --address 192.168.1.5 --port 27813
$ qits nodes direct delete --node laptop --to platform
$ qits nodes revoke-invite --node laptop
$ qits nodes rename --node laptop --name buildbox
$ qits nodes remove --node laptop
$ qits nodes delete --node laptop --leave-behind --yes
# What is still on the machine keeps the node on the list.
state a container that was given up, asked by an admin
$ qits nodes delete --node laptop --yes
state nodes without the one that is to be created, asked by an admin
$ qits nodes create --name buildbox
state a suggested direct connection, asked by an admin
$ qits nodes suggestions accept 00000000-0000-4000-8000-000000000001
$ qits nodes suggestions dismiss 00000000-0000-4000-8000-000000000001
state an update of the agents that has stopped, asked by an admin
$ qits nodes update retry
state an update of the agents that has stopped, asked by an admin to go on without that node
$ qits nodes update retry --skip
# No node has stopped the update.
state nodes, asked by an admin
$ qits nodes update retry
