state workspaces of two projects
$ qits workspaces list
state a project with workspace slots hosting agents
$ qits workspaces list --repository 00000000-0000-4000-8000-000000000013
state a workspace slot hosting agents
$ qits workspaces show 1
state a stopped workspace slot
$ qits workspaces log 00000000-0000-4000-8000-000000000101
send {"kind": "segment-open", "segment": "container"}
send {"kind": "line", "segment": "container", "line": "Creating the container."}
send {"kind": "segment-settled", "segment": "container", "status": "SUCCEEDED"}
send {"kind": "done", "status": "SUCCEEDED"}
state two placement nodes
$ qits workspaces placement-nodes show
$ qits workspaces placement-nodes set ws-proof
$ qits workspaces placement-nodes clear
state a placement node that joined again
$ qits workspaces placement-nodes same-machine nas gone
state workspace capacity on a placement node and lease targets
$ qits workspaces capacity
