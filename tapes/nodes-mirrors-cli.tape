# The mirror of each node: git, packages and images, from which releases and image builds there read.
state a node whose mirror its agent has, asked by an admin
$ qits nodes mirrors list
$ qits nodes mirrors show --node laptop
$ qits nodes mirrors reset --node laptop --part git --yes
$ qits nodes mirrors switch --node laptop --manager runner
state a node whose mirror the runner of qits-system has, asked by an admin
$ qits nodes mirrors switch --node laptop --manager agent
# Not every node can have one.
state nodes, asked by an admin
$ qits nodes mirrors switch --node laptop --manager agent
state a node whose mirror its agent has, asked by an admin
$ qits nodes mirrors cancel-reset --node laptop --part git
