state a project whose mirrored apps released parity reports
$ qits parity list --project 00000000-0000-4000-8000-000000000001
$ qits parity ticket --project 00000000-0000-4000-8000-000000000001 --kind add --provider qits-observability-goservice --operation getMemoryReport --made-by contract-suite-app
$ qits parity ignore --project 00000000-0000-4000-8000-000000000001 --provider qits-observability-goservice --operation getMemoryReport --made-by contract-suite-app --reason "no memory report yet"
state a parity entry an agent asks to ignore
$ qits parity ignore --project 00000000-0000-4000-8000-000000000001 --provider qits-observability-goservice --operation getMemoryReport --made-by contract-suite-app --reason "no memory report yet"
