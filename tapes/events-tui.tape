# A stream in the TUI. Ctrl+C stops it, and the screen stays.
open events
press Ctrl+R
see connected to
send {"id": "00000000-0000-4000-8000-000000000011", "name": "SCMRelease", "occurredAt": "2026-01-01T12:00:00Z", "publisher": "qits-release", "payload": "{\"repoName\":\"contract-service\"}"}
see SCMRelease","occurredAt
press Ctrl+C
see stopped
type q
