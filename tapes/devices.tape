# Phones and WireGuard clients in the network of the nodes: a person has their own.
state a person without devices, asked by the person
$ qits devices list
$ qits devices add --name tablet --public-key 'dGFibGV0ICAgICAgICAgICAgICAgICAgICAgICAgICA='
state a device of a person, asked by the person
$ qits devices list --owner me
state a device of a person, asked by an admin
$ qits devices show 00000000-0000-4000-8000-000000000001
$ qits devices remove 00000000-0000-4000-8000-000000000001
# The entrance is off by default. An admin sets it.
state a person without devices, asked by the person
$ qits devices entrance show
state a device of a person, asked by the person
$ qits devices config 00000000-0000-4000-8000-000000000001
state a node that can be the entrance for devices, asked by an admin
$ qits devices entrance set --node laptop
state an entrance for devices, asked by the person
$ qits devices entrance show
$ qits devices config 00000000-0000-4000-8000-000000000001
state an entrance for devices, asked by an admin
$ qits devices entrance off
