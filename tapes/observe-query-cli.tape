state telemetry records of every kind
$ qits observe query --filter service=qits-example --since 2026-01-01T00:00:00Z --until 2026-01-01T01:00:00Z
state telemetry from one platform service
$ qits observe errors --source _service/qits-example
$ qits observe slow-spans --source _service/qits-example
$ qits observe metrics --source _service/qits-example
state metric history from one platform service
$ qits observe metrics --source _service/qits-example --history --name http.server.request.duration
state daily memory of two platform services
$ qits observe memory --days 3
state stored error issues
$ qits observe issues show 0123456789abcdef0123456789abcdef
state metric rules of a deployed repository
$ qits observe rules list
state metric rules asked for by the names of project and repository
$ qits observe rules list --project contract --repository-id qits-example-service
$ qits observe rules show qits-example-service latency-p95 --project contract
state an empty telemetry buffer
$ qits observe query --filter nonsense=1
