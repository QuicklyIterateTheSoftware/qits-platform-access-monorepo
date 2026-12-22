# What one node of the swarm holds.
state a single-node swarm
$ qits swarm containers list --node local --all
$ qits swarm containers logs --node local --container dev-qits-ci.1.k4g0nn1ld7o272jl7fciatg6m
$ qits swarm images list --node local
$ qits swarm networks list --node local
$ qits swarm volumes list --node local
state a swarm node this service cannot reach
$ qits swarm volumes list --node no-such-node
