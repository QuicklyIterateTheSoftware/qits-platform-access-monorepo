# Work item attachments: upload a file, list and show metadata, download to a file, and delete.
answer POST /projects/api/work/qits-100/attachments {"id":"att-1","filename":"shot.png","mimeType":"image/png","size":68,"sha256":"abcd","uploadedBy":"u1","uploadedByName":"dana","createdAt":"2026-12-29T12:00:00Z","large":false,"path":"/projects/api/work/qits-100/attachments/att-1/content","url":"https://projects.qits.example.test/projects/api/work/qits-100/attachments/att-1/content"}
$ echo iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg== | base64 -d > shot.png; qits work attachments add --entity qits-100 --file shot.png
answer GET /projects/api/work/qits-100/attachments {"attachments":[{"id":"att-1","filename":"shot.png","mimeType":"image/png","size":68,"sha256":"abcd","uploadedBy":"u1","uploadedByName":"dana","createdAt":"2026-12-29T12:00:00Z","large":false,"path":"/projects/api/work/qits-100/attachments/att-1/content","url":"https://projects.qits.example.test/projects/api/work/qits-100/attachments/att-1/content"}]}
$ qits work attachments list --entity qits-100
answer GET /projects/api/work/qits-100/attachments/att-1 {"id":"att-1","filename":"shot.png","mimeType":"image/png","size":68,"sha256":"abcd","uploadedBy":"u1","uploadedByName":"dana","createdAt":"2026-12-29T12:00:00Z","large":false,"path":"/projects/api/work/qits-100/attachments/att-1/content","url":"https://projects.qits.example.test/projects/api/work/qits-100/attachments/att-1/content"}
$ qits work attachments show --entity qits-100 --attachment att-1
answer GET /projects/api/work/qits-100/attachments/att-1/content image.png
$ qits work attachments download --entity qits-100 --attachment att-1 --output downloaded.png; ls downloaded.png
answer DELETE /projects/api/work/qits-100/attachments/att-1 null
$ qits work attachments delete --entity qits-100 --attachment att-1
