# The front desk and the named agents: without --project, those of the project qits.
state a project whose front desk is running
$ qits projects desk prompt What is ready for dev?
$ qits projects desk answer
state a project whose desk received a trigger message
$ qits projects desk triggers
$ qits projects desk triggers --project 00000000-0000-4000-8000-000000000001
state a project whose named agent is running
$ qits projects agents list
$ qits projects agents prompt --name ui-builder Pitch a calmer header.
$ qits projects agents answer --name ui-builder
# A new conversation, and the message that it begins with.
state a desk in a conversation
$ qits projects desk conversation show
$ qits projects desk conversation new
$ qits projects desk harness AGY
state a desk whose conversation is to be replaced
$ qits projects desk conversation cancel
state a platform with work for a new desk
$ qits projects desk opening
