# Where a project's wrapper is copied to outside of the platform: looked at, listed, set, ended.
state a project whose wrapper can get a copy
$ qits repositories backup set --project contract --backup-url https://forge.example.test/contract/contract-contract.git --reason "a copy outside of the platform"
state a project whose wrapper gets its copy
$ qits repositories backup set --project contract --backup-url https://forge.example.test/contract/contract-contract.git --reason "a copy outside of the platform" --confirm
state a project whose wrapper has a copy
$ qits repositories backup show --project contract
$ qits repositories backup remove --project contract --reason "the organisation closes"
state a project whose wrapper loses its copy
$ qits repositories backup remove --project contract --reason "the organisation closes" --confirm
