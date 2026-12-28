state an announced private edge
$ qits network-access edge
state a joined node
$ qits network-access nodes
state a device peer behind a gateway that routes the overlay
$ qits network-access delete-edge qits-gateway
$ qits network-access upload-limit qits-gateway --mbit 60
state a device peer behind an announced private edge
$ qits network-access peers
$ qits network-access config --peer 00000000-0000-4000-8000-000000000001
state a device with a WireGuard app behind an announced private edge
$ qits network-access config --peer 00000000-0000-4000-8000-000000000001 --app
