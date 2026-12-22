# The live stream, until Ctrl+C.
$ qits observe --filter service=qits-example
see connected to
send {"kind": "log", "source": {"service": "qits-example"}, "record": {"epochNanos": 1767268801000000000, "severityText": "INFO", "body": "The invoice is stored.", "serviceName": "qits-example"}}
see invoice is stored
send {"kind": "log", "source": {"service": "qits-example"}, "record": {"epochNanos": 1767268802000000000, "severityText": "ERROR", "body": "The invoice store is closed.", "serviceName": "qits-example"}}
see store is closed
press Ctrl+C
$ qits observe
