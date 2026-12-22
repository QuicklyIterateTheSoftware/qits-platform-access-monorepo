state an agent declaring a timer
$ qits wait --agent 00000000-0000-4000-8000-0000000000a1 --after 2h --label 'sweep cancelled runs'
$ qits wait --agent 00000000-0000-4000-8000-0000000000a1 --until 2026-01-03T12:00:00Z
# The published golden masters have no /workspaces/api/waits yet: these are the service's own.
answer POST /workspaces/api/waits wait-work.json
$ qits wait work qits-123 --status VERIFIED
answer GET /workspaces/api/waits wait-list.json
$ qits wait list
answer DELETE /workspaces/api/waits/00000000-0000-4000-8000-0000000000bb wait-cancelled.json
$ qits wait cancel 00000000-0000-4000-8000-0000000000bb
answer POST /workspaces/api/waits wait-release-request.json
$ qits wait release-request contract-qits-rr-7 --agent 00000000-0000-4000-8000-0000000000a1 --timeout 2h
answer POST /workspaces/api/waits wait-branch.json
$ qits wait branch ticket/qits-123 --until live
