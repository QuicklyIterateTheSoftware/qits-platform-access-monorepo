state released artifacts, some behind
$ qits maintenance artifacts
state released artifacts of one repository
$ qits maintenance artifacts --repository contract-service
state released libraries, some adopted
$ qits maintenance adoption latest
state released libraries of a project named by its slug
$ qits maintenance adoption latest --project contract
state the memory-limit decision of one application
$ qits maintenance memory-limits --application contract-service
state manifests that pin artifacts
$ qits maintenance sbom reread --ecosystem maven --name eu.wohlben.qits:qits-eventstream --version 2026.811.1
