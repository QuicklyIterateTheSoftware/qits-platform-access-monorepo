# The golden masters of nodes-control-goservice

A copy of `golden-masters/` from the Go module `qits.wohlben.eu/nodes-control-golden-masters` at
`v0.20261228.201452`, the release 2026.1228.201452 of nodes-control-goservice. The pacts of `qits nodes invite`,
`qits nodes resources` and `qits network-access`, and the tapes of `qits nodes` and `qits devices`, are made from it.

Now it is the copy of the branch ticket/nodes-65, before a release has `qits nodes allotments`: replace it by that of
the release, and write its version above, before this is released.

It is a copy because that service belongs to the project `nodes`. A repository of the project `qits`
names no module of another project in a `go.mod` or `go.sum`: a new platform has only its own project,
and could not build this one (qits-5163).

The service checks the released pact before each of its releases, so an old copy hides no break. Refresh
it when a command asks something new. No bump does it. Do not edit the files by hand:

    cd "$(mktemp -d)" && go mod init copy
    go mod download -json qits.wohlben.eu/nodes-control-golden-masters@<version>   # says "Dir"

Replace `golden-masters/` here by the one in that folder, make it writable, and write the version above.
Then write the pact and the tapes again (AGENTS.md).
