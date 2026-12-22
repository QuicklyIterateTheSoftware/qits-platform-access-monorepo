# The terminal of a command, and a sign-in of a harness in it.
state a workspace daemon with an agent running
$ qits workspaces attach 00000000-0000-4000-8000-000000000100 --workspace 1
see attached to
send $ npm test\r\n\e[2mrunning 212 tests\e[0m\r\n
see 212 tests
press Ctrl+]
state a workspace daemon with a harness nobody signed in
$ qits workspaces agents sign-in open --workspace 1 --harness CLAUDE
