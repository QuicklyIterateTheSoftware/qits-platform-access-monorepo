state an egress grant table with a project route
$ qits egress grants list
state the egress grants of one application
$ qits egress grants list --application qits-edge
state an empty egress grant table
$ qits egress grants list
state egress secrets are tracked
$ qits egress secrets list
state no grant table is held
$ qits egress secrets list
state egress secrets are tracked + an application with settings in an environment
$ qits egress secrets set HETZNER_DNS
see input hidden
secret example-secret-token
press Enter
$ qits egress forward --listen 127.0.0.1:0 2>&1 | (trap '' INT; sed -u 's/127.0.0.1:[0-9]*/(address)/')
see on (address)
press Ctrl+C
