state a project with workspaces bound to work items
$ qits workspaces items
$ qits workspaces history 00000000-0000-4000-8000-000000000001
state a workspace slot hosting agents
$ qits workspaces active-process 1
state a stopped workspace slot
$ qits workspaces start 1
state a workspace slot running on a target
$ qits workspaces stop 1
state a workspace slot qits-system cannot be asked about
$ qits workspaces stop 1
state a stopped workspace slot with no agents
$ qits workspaces recreate 1
