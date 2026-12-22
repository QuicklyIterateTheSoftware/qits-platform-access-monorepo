state a ticket with a comment
$ echo '{"body": "The range 2026-07-01 to 2026-09-30 reproduces it."}' | qits work comment create --entity contract-00000001-1
$ echo '{"body": "It answers 500."}' | qits work comment update --entity contract-00000001-1 --comment 00000000-0000-4000-8000-000000000001
$ qits work comment delete --entity contract-00000001-1 --comment 00000000-0000-4000-8000-000000000001
