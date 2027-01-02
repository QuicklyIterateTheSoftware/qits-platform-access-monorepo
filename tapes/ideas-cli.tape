state a project with ideas
$ qits ideas list --project 00000000-0000-4000-8000-000000000004
$ qits ideas list --project 00000000-0000-4000-8000-000000000004 -o json | head -n 25
$ qits ideas details --entity 00000000-0000-4000-8000-000000000003
$ echo '{"title": "Share the build cache across runners"}' | qits ideas update --entity 00000000-0000-4000-8000-000000000002
$ qits ideas archive --entity 00000000-0000-4000-8000-000000000002 --reason "Folded into the cache epic."
$ qits ideas unarchive --entity 00000000-0000-4000-8000-000000000001
$ echo '{"project": "00000000-0000-4000-8000-000000000004", "title": "Faster builds. Fewer waits. Less cost"}' | qits ideas create
state a project with no work
$ echo '{"project": "00000000-0000-4000-8000-000000000001", "title": "Faster builds"}' | qits ideas create
state a project with three ideas, one with a priority
$ qits ideas rank --entity 00000000-0000-4000-8000-000000000002 --below 00000000-0000-4000-8000-000000000001
$ qits ideas rank 2>&1 | head -n 5
state an idea with IMPLEMENTS work
$ qits ideas graduate --entity 00000000-0000-4000-8000-000000000002
