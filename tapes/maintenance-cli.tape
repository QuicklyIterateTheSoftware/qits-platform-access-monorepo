state bumps held and blocked
$ qits maintenance bumps
state a release some consumers adopted
$ qits maintenance adoption release contract-ui-jslib 2026.905.1
state external dependencies of a project, some behind
$ qits maintenance dependencies list --kind EXTERNAL
state released artifacts, some behind
$ qits maintenance dependencies dependents --ecosystem maven --name eu.wohlben.qits:contract-core
state an artifact released in several versions
$ qits maintenance sbom versions --ecosystem maven --name eu.wohlben.qits:contract-core
state a repository with pins and bumps
$ qits maintenance repositories show contract-javalib
$ qits maintenance repositories dependents contract-javalib
$ qits maintenance repositories downstream contract-javalib
state no such repository
$ qits maintenance repositories show contract-unknown-service
