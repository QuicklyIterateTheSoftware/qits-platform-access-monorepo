# .baselines

References to the VHS tape GIF recordings of this repository. The GIFs themselves, under
`tapes/recordings/`, are gitignored working-tree files. Git holds one small reference per
recording here, at the mirrored path:

    .baselines/tapes/recordings/<name>.gif.ref

Each `.ref` is one line, `sha256:<hex> <bytes>`.

- References are written only by the `cli-tapes` automation
  (`qits release-request regenerate --kind cli-tapes`), which renders any tape whose golden changed
  or whose `.ref` is missing, uploads the new GIFs to `qits-artifacts`'s `ci-baselines` repository,
  and commits the changed references. Never write or edit one by hand.
- To get the GIFs locally run `qits artifacts baselines pull`. It downloads every referenced file
  not already present with that hash.
- The blobs live in `qits-artifacts`'s `ci-baselines` repository and are never deleted. A released
  tag's recordings are retrievable: check out the tag and pull.
- This directory is also the opt-in marker the platform looks for; it must exist in a checkout.
