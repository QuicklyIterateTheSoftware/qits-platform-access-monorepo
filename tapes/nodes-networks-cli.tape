# The subnets of the nodes, and a swarm of a node's own. The switch asks first.
state a node with a subnet for a swarm, asked by an admin
$ qits nodes subnets list
$ qits nodes subnets set --node laptop --subnet 172.16.16.0/20 --network-size 26
$ qits nodes swarms create --node laptop
see Type yes to go on
type yes
press Enter
state a swarm without services, asked by an admin
$ qits nodes swarms list
$ qits nodes swarms volumes --swarm laptop --name example-data
# A network that other nodes can use.
state a network that can be shared, asked by an admin about its node
$ echo '{"network":"qits-private","subnet":"10.231.0.0/20","ports":[443],"dns":"dev-dns:5300"}' | qits nodes shares set --node platform
state a shared network that nobody uses, asked by an admin
$ qits nodes shares use --node laptop --share platform --state trial --seconds 600
state a shared network whose trial has passed, asked by an admin
$ qits nodes shares list
$ qits nodes shares use --node laptop --share platform --state on
state a shared network that nobody uses, asked by an admin about its node
$ qits nodes shares upload-limit --node platform --mbit 60 --seconds 600
$ qits nodes shares remove --node platform
