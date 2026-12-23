state a project exists
$ echo '{"project": "qits-00000001", "title": "The log view stops at 64 KiB", "ticketType": "BUG", "impetus": "A long log is cut."}' | qits work create --archetype ticket
state a reported ticket
$ echo '{"title": "Raise the limit"}' | qits work update --entity contract-00000001-1
$ echo '{"target": "REFINED"}' | qits work status --entity contract-00000001-1
$ echo '{}' | qits work transition --entity contract-00000001-1 --archetype ticket
state a bug ticket in detail
$ echo '{"title": "Reproduction", "body": "Export a month without invoices."}' | qits work dossier put --entity contract-00000001-9 --page reproduction
