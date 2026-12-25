# A project's image store: add one as base64 on stdin, show it, delete it.
state a project exists
$ echo '{"label":"Login page","dataBase64":"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="}' | qits images add --project 00000000-0000-4000-8000-000000000001
state a project with an image
$ qits images show --id 00000000-0000-4000-8000-000000000001
$ qits images show --id 00000000-0000-4000-8000-000000000001 -o json
$ qits images delete --id 00000000-0000-4000-8000-000000000001
