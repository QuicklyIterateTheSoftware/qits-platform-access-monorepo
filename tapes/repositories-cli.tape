state a project with repository rows
$ qits repositories list --project 00000000-0000-4000-8000-000000000001
state two projects with a repository of the same name
$ qits repositories list --all
state a project with a wrapper repository
$ qits repositories create contract-docs-app --project 00000000-0000-4000-8000-000000000001 --component contract-docs --archetype app
$ qits repositories delete --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000004
$ qits repositories reconcile --project 00000000-0000-4000-8000-000000000001
state an archived repository and an active one
$ qits repositories archive --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002
$ qits repositories unarchive --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000003
$ qits repositories restore --project 00000000-0000-4000-8000-000000000001 --name contract-service
state two repositories
$ qits repositories stored
state a repository with counted lines
$ qits repositories loc
