state no node listed for release containers at nodes-control
$ qits release-request placement-nodes set workstation
state a node listed for release containers at nodes-control
$ qits release-request placement-nodes show
$ qits release-request placement-nodes clear
state no node with a shared image builder
$ qits release-request image-builders set workstation
state a node with a shared image builder
$ qits release-request image-builders list
$ qits release-request image-builders set workstation --memory-mb 8192
$ qits release-request image-builders off workstation
