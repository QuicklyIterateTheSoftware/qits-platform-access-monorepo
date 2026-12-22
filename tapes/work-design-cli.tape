# The pictures and the designs of a refinement room.
state an epic with a sketch to inline + a ticket with a design
$ qits work refinement images list --entity contract-00000001-1
$ echo '{"label": "Data flow", "source": "SKETCH", "dataBase64": "iVBORw0KGgo="}' | qits work refinement images replace --entity contract-00000001-1 --image 00000000-0000-4000-8000-000000000003
$ qits work refinement images delete --entity contract-00000001-1 --image 00000000-0000-4000-8000-000000000003
state a ticket with a design
$ echo '{"label": "Data flow", "source": "SKETCH", "dataBase64": "iVBORw0KGgo="}' | qits work refinement images add --entity contract-00000001-1
$ qits work design list --entity contract-00000001-1
$ qits work design get --entity contract-00000001-1 --design 00000000-0000-4000-8000-000000000001
$ echo '{"title": "Board", "html": "<h1>Board</h1>"}' | qits work design put --entity contract-00000001-1
$ qits work design delete --entity contract-00000001-1 --design 00000000-0000-4000-8000-000000000001
