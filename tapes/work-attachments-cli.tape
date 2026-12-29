# Work item attachments: upload a file, list and show metadata, download to a file, and delete.
state a work item with an attachment
$ echo iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg== | base64 -d > shot.png; qits work attachments add --entity contract-00000001-1 --file shot.png
$ qits work attachments list --entity contract-00000001-1
$ qits work attachments show --entity contract-00000001-1 --attachment 00000000-0000-4000-8000-000000000002
$ qits work attachments download --entity contract-00000001-1 --attachment 00000000-0000-4000-8000-000000000002 --output downloaded.png; ls downloaded.png
$ qits work attachments delete --entity contract-00000001-1 --attachment 00000000-0000-4000-8000-000000000002
