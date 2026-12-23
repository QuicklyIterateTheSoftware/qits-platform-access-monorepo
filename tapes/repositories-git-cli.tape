# Branches and commits.
state a repository with a branch off main
$ qits repositories branches --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002
$ qits repositories commits --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 --branch feature/contract
$ qits repositories commit-subjects --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 --branch feature/contract
$ qits repositories commit-changes --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 --commit 0000000000000000000000000000000000000001
$ qits repositories commit-diff --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 --commit 0000000000000000000000000000000000000001 --path pom.xml
state a repository asked for by its name
$ qits repositories branches --project contract --repository contract-service
