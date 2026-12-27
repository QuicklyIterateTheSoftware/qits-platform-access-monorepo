state an epic in detail
$ qits work list --project 00000000-0000-4000-8000-00000000000e
$ qits work list --project 00000000-0000-4000-8000-00000000000e --archetype epic -o json | head -n 25
$ qits work details --entity contract-00000001-1
state a project with no work
$ qits work list --project 00000000-0000-4000-8000-000000000001
state two projects with open issues
$ qits work list --archetype ISSUE --status OPEN
state more open issues than the limit of a list
$ qits work list --archetype ISSUE --status OPEN --limit 1 2>&1
# What an agent holds, in every project.
state work of two projects that one agent holds
$ qits work list --assigned-to-me
state no entity with the given id
$ qits work details --entity 00000000-0000-4000-8000-000000000001
# Work whose holder is gone.
state a project with orphaned work
$ qits work orphaned --project 00000000-0000-4000-8000-000000000001
