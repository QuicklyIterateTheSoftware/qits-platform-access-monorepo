# qits-dns has no golden masters: these answers are made up.
answer GET /dns/api/records dns-records.json
answer GET /dns/api/shadow dns-shadow.json
$ qits dns records
answer GET /dns/api/records [{"name":"ci.qits","exposure":"private","environment":"dev","application":"qits-ci","target":"service","source":"deployment","answers":{"zone":null,"tunnel":"A 10.231.0.9","overlay":"A 10.231.0.9"}}]
$ qits dns records --application qits-ci
$ qits dns shadow --check
