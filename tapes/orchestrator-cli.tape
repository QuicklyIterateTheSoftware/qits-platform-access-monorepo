state the scan process
$ qits orchestrator processes
state a finished scan run
$ qits orchestrator runs --kind scan
$ qits orchestrator runs --kind scan -o json
$ qits orchestrator run --id 00000000-0000-4000-8000-000000000001 | head -n 25
state no active scan run
$ qits orchestrator start --kind scan
state a running gc run
$ qits orchestrator start --kind gc --dry-run
