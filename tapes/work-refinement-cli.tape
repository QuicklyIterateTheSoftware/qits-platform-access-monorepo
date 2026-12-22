state a ticket with a design
$ qits work refinement open --entity contract-00000001-1
$ qits work refinement start --entity contract-00000001-1
$ qits work refinement stop --entity contract-00000001-1
$ qits work refinement discard --entity contract-00000001-1
$ echo '{"content": "Check the rounding."}' | qits work refinement prompt save --entity contract-00000001-1
state a refinement room with a prompt draft + a ticket with a design
$ qits work refinement prompt show --entity contract-00000001-1
$ qits work refinement prompt discard --entity contract-00000001-1
state a refined ticket
$ qits work refinement open --entity contract-00000001-1
