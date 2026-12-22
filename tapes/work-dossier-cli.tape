state an epic in detail
$ qits work dossier list --entity contract-00000001-1
$ qits work dossier get --entity contract-00000001-1 --page data-flow
$ qits work dossier assets --entity contract-00000001-1
state an epic with a sketch to inline
$ qits work dossier inline --entity contract-00000001-1 --kind IMAGE --source 00000000-0000-4000-8000-000000000003
state a bug ticket in detail
$ qits work dossier move --entity contract-00000001-9 --page affected-invoices --position 0
$ qits work dossier delete --entity contract-00000001-9 --page affected-invoices
