# A branch whose work is never released.
state a ticket with a branch to give up
$ qits work branch give-up --entity contract-00000001-1 --repository contract-service --reason "Another change does the same."
state a ticket with a given-up branch
$ qits work details --entity contract-00000001-1
$ qits work details --entity contract-00000001-1 | grep -A 2 "Given-up"
