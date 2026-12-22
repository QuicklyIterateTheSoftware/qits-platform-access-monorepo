state a project with a pitch
$ qits pitches list --project 00000000-0000-4000-8000-000000000003
$ echo '{"project": "00000000-0000-4000-8000-000000000003", "title": "Board", "html": "<h1>Board</h1>"}' | qits pitches create
$ echo '{"html": "<h1>Board</h1>", "note": "Saved filters"}' | qits pitches add-version --pitch 00000000-0000-4000-8000-000000000002
$ qits pitches archive --pitch 00000000-0000-4000-8000-000000000002
