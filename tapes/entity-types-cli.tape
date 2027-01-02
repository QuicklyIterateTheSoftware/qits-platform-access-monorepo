state indexed entity types exist
$ qits entity-types around --entity WorkEntity --depth 1
$ qits entity-types search "release approval" --limit 10
$ qits entity-types show qits-projects:WorkEntity -o json | head -n 24
state entity-types around request has no selector
$ qits entity-types around
state entity-types show targets an unmapped service
$ qits entity-types show Missing --service qits-landing
state entity-types show name is ambiguous across services
$ qits entity-types show Project
