# qits-dns has no golden masters: these answers are made up.
answer GET /dns/api/records dns-records.json
answer GET /dns/api/shadow dns-shadow.json
$ qits dns records
$ qits dns records --application qits-ci
$ qits dns shadow --check
