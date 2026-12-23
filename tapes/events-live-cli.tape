# The live stream, until Ctrl+C.
$ qits events --filter SCMRelease,DeploymentActive
see connected to
send {"id": "00000000-0000-4000-8000-000000000011", "name": "SCMRelease", "occurredAt": "2026-01-01T12:00:00Z", "publisher": "qits-release", "payload": "{\"repoName\":\"contract-service\",\"version\":\"2026.101.120000\"}"}
see SCMRelease","occurredAt
send {"id": "00000000-0000-4000-8000-000000000012", "name": "DeploymentActive", "occurredAt": "2026-01-01T12:00:00Z", "publisher": "qits-release", "payload": "{\"repoName\":\"contract-service\"}"}
see 00000000-0000-4000-8000-000000000012
press Ctrl+C
$ qits events --filter 'Build*'
state a few recent events
$ qits events query --since 2026-01-01T00:00:00Z --until 2026-01-01T01:00:00Z --limit 20
