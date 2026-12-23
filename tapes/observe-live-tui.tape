open observe
type /--filter
see /--filter
press Down
see > * --filter ▸
press Enter
see type the value
type service=qits-example
press Enter
see qits observe --filter service=qits-example
press Ctrl+R
see connected to
send {"kind": "log", "source": {"service": "qits-example"}, "record": {"epochNanos": 1767268801000000000, "severityText": "INFO", "body": "The invoice is stored.", "serviceName": "qits-example"}}
see invoice is stored
press Ctrl+C
see stopped
type q
