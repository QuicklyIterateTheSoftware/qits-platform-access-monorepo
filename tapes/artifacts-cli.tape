# What the artifacts store and the mirror hold.
state a daemon with two versions
$ qits artifacts daemon versions --name contract-daemon
state a docs site published by two releases
$ qits artifacts docs versions --site contract-docs-site
state an image with a manifest no tag names
$ qits artifacts image list
$ qits artifacts image tags --name contract-image
$ qits artifacts image manifests --name contract-image
state a maven coordinate with an sbom on one of two versions
$ qits artifacts maven versions --name eu.wohlben.qits:contract-maven
state a scoped npm package with an sbom on one of two versions
$ qits artifacts npm versions --name @contract/contract-scoped
state a go module with an sbom
$ qits artifacts sbom versions --name contract-module --type go
state the default caches
$ qits artifacts mirror repositories
$ qits artifacts mirror upstreams
state a mirror holding a pinned and an unpinned tag
$ qits artifacts mirror packages --repository hub
state no cache root of that name
$ qits artifacts mirror packages --repository contract-absent-root
