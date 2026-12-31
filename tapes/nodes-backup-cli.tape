# Platform backup store host and restore-test node roles (qits-6063).
state a Docker node configured as backup host and restore-test node, asked by an admin
$ qits nodes backup show
$ qits nodes backup show -o json | head -n 20
$ qits nodes backup host set --node platform
state a Docker node ready for backup roles, asked by an admin
$ qits nodes backup host set --node laptop
$ qits nodes backup host off --node laptop
$ qits nodes backup restore-test set --node laptop
$ qits nodes backup restore-test off --node laptop
state a node without Docker for backup roles, asked by an admin
$ qits nodes backup host set --node platform
$ qits nodes backup restore-test set --node platform
state a Docker node with port 443 in use for backup roles, asked by an admin
$ qits nodes backup host set --node laptop
state an unpinned public-endpoint, asked by an admin
$ qits nodes backup host set --node edge-eu
