state two projects exist
$ qits projects list
$ qits projects list -o json | head -n 25
state no projects exist
$ qits projects list
state a container reported its harness capabilities
$ qits projects agent-capabilities
state a project with VERIFIED tickets in every wrapper verdict
$ qits projects wrapper-closings --project 00000000-0000-4000-8000-000000000001
