state a project exists + a project with ideas
$ echo '{"impetus": "Builds wait on downloads."}' | qits ideas spawn --entity 00000000-0000-4000-8000-000000000003 --archetype epic
state a project with a pitch
$ qits pitches show --pitch 00000000-0000-4000-8000-000000000002
$ qits pitches show --pitch 00000000-0000-4000-8000-000000000002 --number latest | head -n 10
