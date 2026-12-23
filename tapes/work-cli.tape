state a reported ticket
$ qits work block --entity contract-00000001-1 --reason "Waiting for the database team to confirm the new limit."
$ echo '{"archetype": "TICKET", "title": "Raise the limit"}' | qits work replace --entity contract-00000001-1
$ qits work delete --entity contract-00000001-1
state a bug ticket in detail
$ qits work unblock --entity contract-00000001-9 --reason "The database team confirmed the new limit."
state a ready for dev ticket
$ qits work dispatch --entity contract-00000001-1 --mode FLOW
state three reported tickets, one with a priority
$ qits work rank --entity contract-00000001-3 --below contract-00000001-1
state a ticket with a design
$ qits work refinement show --entity contract-00000001-1
