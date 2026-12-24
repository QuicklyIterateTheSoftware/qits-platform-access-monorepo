# What an item needs besides other items: a release request, a branch, a date.
state a ticket that waits for a release
$ qits work list --project 00000000-0000-4000-8000-000000000001
$ qits work details --entity contract-00000001-1
$ echo '{"needs": [{"releaseRequest": "contract-service-rr-4"}, {"repository": "contract-service", "branch": "ticket/contract-9"}, {"at": "2099-01-01T10:00:00+01:00"}]}' | qits work update --entity contract-00000001-1
