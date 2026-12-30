state a node with unused images, asked by an admin
$ qits nodes cleanups list
$ qits nodes cleanups show --node laptop
$ qits nodes cleanups show --node laptop -o json | head -n 28
# Somebody asks for a clean-up now, with a shorter time. Without --no-dry-run it only lists what is due.
state a node that cleans up on request, asked by an admin for a dry run
$ qits nodes cleanups run --node laptop
$ qits nodes cleanups run --node laptop --unused-for 1h -o json | head -n 20
# A real one goes on after the answer: state is running, and runs shows how it does.
state a node that cleans up on request, asked by an admin to remove
$ qits nodes cleanups run --node laptop --no-dry-run
$ qits nodes cleanups run --node laptop --no-dry-run -o json | head -n 20
state a node that was cleaned up on request, asked by an admin
$ qits nodes cleanups runs --node laptop
$ qits nodes cleanups runs --node laptop -o json | head -n 20
# What refuses a run. Nothing is kept of it, so nothing happens later.
state a node that cleans up already, asked by an admin
$ qits nodes cleanups run --node laptop --no-dry-run
state a node whose agent only reports what is unused, asked by an admin
$ qits nodes cleanups run --node laptop --no-dry-run
state a node whose agent cannot clean up on request yet, asked by an admin
$ qits nodes cleanups run --node laptop
state nodes, asked by an admin
$ qits nodes cleanups run --node laptop
state nodes, asked by an admin with wrong values
$ qits nodes cleanups run --node laptop --unused-for 9m
# Not everybody may ask, for a dry run too. The refusal says which role does.
state nodes, asked by somebody without a role
$ qits nodes cleanups run --node laptop
