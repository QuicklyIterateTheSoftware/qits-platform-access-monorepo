package images

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

var uploadText = index.Command{
	Command: "images upload",
	Summary: "Upload an image file to a project's image store, and print the Markdown line that shows it, to paste into a comment or a page.",
	Notes: []string{
		"PNG, JPEG, GIF and WebP only, as the service reads them from the bytes, never from the file's name; at most 5 MiB. A larger file is refused before anything is sent; the service refuses any other type (HTTP 400).",
		"The label becomes the Markdown line's alt text. Default: the file's name.",
		"Only the project's signed-in readers can see the image: its URL needs a sign-in, so it shows nothing to anybody else.",
		"`qits images delete --id <id>` removes it again. A browser that already showed it may keep its copy for up to five minutes.",
		"-o json prints the whole answer: id, project, label, type, size, path, url and markdown.",
		"It is `qits images add` with the file read for you: that command takes the image as base64 on stdin.",
	},
	Examples: []string{
		"qits images upload --project qits shot.png",
		"qits images upload --project qits --label 'Login page' shot.png -o json",
	},
	ExitCodes: []string{
		"The image is stored, and its Markdown line (or its JSON) is printed.",
		"The image is larger than 5 MiB, or the platform refused (HTTP 400 not an image of those types, 403 another project, 404 no such project, 413 too large), or cannot be reached.",
		"Used wrongly: the file is missing, a directory or cannot be read; or not signed in, or the session ended.",
	},
	Method: "POST", Path: addPath,
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk", "qits:desk-admin"},
	Args: []index.Arg{
		{Key: "file", Name: "file", Position: 1, Type: "string", Label: "file", Required: true, Path: true, Description: "The image file to upload."},
		{Key: "project", Name: "project", Options: []string{"--project"}, Type: "string", Required: true, Completes: "projects list", Description: "The project: its slug, its name or its id."},
		{Key: "label", Name: "label", Options: []string{"--label"}, Type: "string", Description: "One line: the Markdown line's alt text. Default: the file's name."},
	},
}

var downloadText = index.Command{
	Command: "images download",
	Summary: "Download an image of the image store to a file, by its id or by its URL, and print the path written.",
	Notes: []string{
		"The URL is the one `qits images show` and `qits images add` print: https://projects.qits.<domain>/projects/api/images/<id>/content, or the same without /content. A URL of any other host or path is refused, and your credential is never sent to one.",
		"Default --out: ./<id>.png, .jpg, .gif or .webp, after the type the service answers. When --out is a directory, the file is written into it under that name. A file already there is replaced.",
		"Only the project's signed-in readers may read the image: another project's image is HTTP 404, as an unknown id is.",
	},
	Examples: []string{
		"qits images download 0194f3c2-...",
		"qits images download https://projects.qits.example.com/projects/api/images/0194f3c2-.../content --out shot.png",
	},
	ExitCodes: []string{
		"The image is written.",
		"The platform refused (HTTP 404 no such image), answered something that is no image, or cannot be reached; or the file could not be written.",
		"Used wrongly (an id or URL that is no image of the platform's), not signed in, or the session ended.",
	},
	Method: "GET", Path: contentPath,
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk", "qits:desk-admin", "qits:system"},
	Args: []index.Arg{
		{Key: "image", Name: "image", Position: 1, Type: "string", Label: "id-or-url", Required: true, Description: "The image: its id, or its URL."},
		{Key: "out", Name: "out", Options: []string{"--out"}, Type: "string", Label: "path", Path: true, Description: "The file to write, or a directory to write it into. Default: ./<id>.<type>."},
	},
	NoOutput: true,
}
