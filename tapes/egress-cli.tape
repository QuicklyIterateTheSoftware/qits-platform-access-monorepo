state an egress grant table with a project route
$ qits egress grants list
state the egress grants of one application
$ qits egress grants list --application qits-edge
state an empty egress grant table
$ qits egress grants list
$ qits egress forward --listen 127.0.0.1:0 2>&1 | (trap '' INT; sed -u 's/127.0.0.1:[0-9]*/(address)/')
see on (address)
press Ctrl+C
