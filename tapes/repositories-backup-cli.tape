# The twin at the forge, and the sign-in there.
state a repository whose backup twin has other history
$ qits repositories backup reset --project 00000000-0000-4000-8000-000000000001 --repository 00000000-0000-4000-8000-000000000002 --reason "The forge seeded the twin with a commit."
state a project whose components back up to twins, asked for by its slug
# Without --repository it is the project's own, which has no twin here.
$ qits repositories remote-login --project contract-00000001
state a project whose components back up to twins
$ qits repositories remote-login --project contract-00000001 --repository 00000000-0000-4000-8000-000000000003
see attached to
send ! First copy your one-time code: AB12-CD34\r\nOpen https://github.com/login/device\r\n
see github.com/login/device
close
