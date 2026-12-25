# An image file goes up, and comes down again by its URL.
state a project exists
$ echo iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg== | base64 -d > shot.png; qits images upload --project 00000000-0000-4000-8000-000000000001 --label 'Login page' shot.png
state a project with an image
answer GET /projects/api/images/00000000-0000-4000-8000-000000000001/content image.png
$ qits images download https://projects.qits.example.test/projects/api/images/00000000-0000-4000-8000-000000000001/content; ls
# A link to another host never gets the credential.
$ qits images download https://elsewhere.example/projects/api/images/00000000-0000-4000-8000-000000000001/content
