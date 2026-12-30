# Shared Claude and Antigravity login status from qits-egress.
state a configured workspace image
$ qits workspaces logins
# Interactive sign-in: starts a sign-in, pauses for a code, or resumes with --sign-in and --code.
answer POST /workspaces/api/sign-ins {"signInId":"00000000-0000-4000-8000-000000000009","harness":"claude","state":"AWAITING_CODE","url":"https://auth.example/sign-in","detail":"waiting for browser code"}
$ qits workspaces sign-in --harness claude --timeout 1s
see Paste the code
press Enter
answer GET /workspaces/api/sign-ins/00000000-0000-4000-8000-000000000009 {"signInId":"00000000-0000-4000-8000-000000000009","harness":"agy","state":"AWAITING_CODE","url":"https://auth.example/sign-in"}
answer POST /workspaces/api/sign-ins/00000000-0000-4000-8000-000000000009/code {"signInId":"00000000-0000-4000-8000-000000000009","harness":"agy","state":"COMPLETED","url":"https://auth.example/sign-in"}
$ qits workspaces sign-in --harness agy --sign-in 00000000-0000-4000-8000-000000000009 --code made-up --timeout 1s
