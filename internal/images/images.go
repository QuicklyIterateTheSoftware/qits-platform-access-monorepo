// Package images has the commands of `qits images` that read or write a file
// of this machine: upload and download. The others come from the spec of
// qits-projects.
package images

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/artifacts"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const (
	app         = "projects"
	addPath     = "/projects/api/projects/{projectId}/images"
	contentPath = "/projects/api/images/{id}/content"
	// maxBytes is the store's own limit, decoded. A larger file is refused
	// here, so that it is neither read whole nor sent.
	maxBytes = 5 << 20
)

// Commands are all of this package.
func Commands() []handwritten.Command {
	return []handwritten.Command{
		{Command: uploadText, NoMCP: "it reads a file on your machine; `images add` takes the image as base64 on stdin", Run: upload},
		{Command: downloadText, NoMCP: "it writes files on your machine", Behaves: handwritten.Local, Run: download},
	}
}

func upload(ctx context.Context, call *handwritten.Call) error {
	name, project := call.Text("file"), call.Text("project")
	data, err := readImage(name)
	if err != nil {
		return err
	}
	label := call.Text("label")
	if _, given := call.Line.Values["label"]; !given {
		label = filepath.Base(name)
	}
	body := map[string]any{"dataBase64": base64.StdEncoding.EncodeToString(data), "label": label}
	request := platform.Request{App: app, Method: http.MethodPost, Path: answer.Path("/projects/api/projects/{}/images", project), Roles: uploadText.Roles}
	v, err := answer.Call(ctx, call.Platform, request, body)
	if err != nil {
		return err
	}
	if v == nil || v.Text("markdown") == "" {
		return failure.Failedf("qits-projects stored the image but answered without its Markdown line.")
	}
	if call.Line.JSON {
		return call.Print(v, nil)
	}
	return call.WriteText(v.Text("markdown") + "\n")
}

// readImage reads the file whole, but refuses one larger than the store
// takes: a stat tells most, and the limit holds for a pipe or a device too.
func readImage(name string) ([]byte, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, failure.Usagef("Cannot read %s: %v", name, unwrapped(err))
	}
	defer file.Close()
	info, err := file.Stat()
	switch {
	case err != nil:
		return nil, failure.Usagef("Cannot read %s: %v", name, unwrapped(err))
	case info.IsDir():
		return nil, failure.Usagef("%s is a directory: name an image file.", name)
	case info.Mode().IsRegular() && info.Size() > maxBytes:
		return nil, tooLarge(name, info.Size(), false)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, failure.Usagef("Cannot read %s: %v", name, unwrapped(err))
	}
	if len(data) > maxBytes {
		return nil, tooLarge(name, int64(len(data)), true)
	}
	return data, nil
}

// tooLarge says what the service would answer with HTTP 413. A stream that
// was cut at the limit is at least that large.
func tooLarge(name string, size int64, cut bool) error {
	has := "it has"
	if cut {
		has = "it has at least"
	}
	return failure.Failedf("%s: The image is larger than 5 MiB (%d bytes): %s %d bytes. Nothing was sent.", name, maxBytes, has, size)
}

// unwrapped drops the path from an *os.PathError, since the message names it.
func unwrapped(err error) error {
	var path *os.PathError
	if errors.As(err, &path) {
		return path.Err
	}
	return err
}

var (
	plainID   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	imagePath = regexp.MustCompile(`^/projects/api/images/([^/]+)(/content)?/?$`)
)

// imageID is the id the person named, by itself or in the image's URL. A URL
// is taken only on the platform's own projects host, so that nothing which
// looks like an image link sends the credential elsewhere.
func imageID(p *platform.Platform, given string) (string, error) {
	if !strings.Contains(given, "://") {
		if !plainID.MatchString(given) || strings.Contains(given, "..") {
			return "", failure.Usagef("'%s' is no image id, nor an image's URL.", given)
		}
		return given, nil
	}
	address, err := url.Parse(given)
	if err != nil {
		return "", failure.Usagef("'%s' is no image's URL: %v", given, unwrapped(err))
	}
	base, err := p.Base(app)
	if err != nil {
		return "", err
	}
	own, err := url.Parse(base)
	if err != nil {
		return "", failure.Usagef("'%s' is not a usable %s address.", base, app)
	}
	if !strings.EqualFold(address.Scheme, own.Scheme) || !strings.EqualFold(address.Host, own.Host) || address.User != nil {
		return "", failure.Usagef("%s is no address of the platform's images: they are at %s/projects/api/images/<id>. Nothing was sent.",
			safetext.Line(given), base)
	}
	found := imagePath.FindStringSubmatch(address.Path)
	if found == nil || address.RawQuery != "" || address.Fragment != "" || !plainID.MatchString(found[1]) || strings.Contains(found[1], "..") {
		return "", failure.Usagef("%s is no image's URL: it is %s/projects/api/images/<id>/content. Nothing was sent.", safetext.Line(given), base)
	}
	return found[1], nil
}

// extensions are the types the store keeps.
var extensions = map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp"}

func download(ctx context.Context, call *handwritten.Call) error {
	id, err := imageID(call.Platform, call.Text("image"))
	if err != nil {
		return err
	}
	response, err := call.Platform.Do(ctx, platform.Request{App: app, Method: http.MethodGet, Path: answer.Path("/projects/api/images/{}/content", id),
		Header: http.Header{"Accept": {"image/png, image/jpeg, image/gif, image/webp"}}, Stream: true, Roles: downloadText.Roles})
	if err != nil {
		return err
	}
	defer response.Body.Close()
	kind, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	extension := extensions[strings.ToLower(kind)]
	if extension == "" {
		return failure.Failedf("%s answered '%s', which is no PNG, JPEG, GIF or WebP image. Nothing was written.",
			response.Request.URL, safetext.Line(response.Header.Get("Content-Type")))
	}
	folder, target := targetOf(call.Text("out"), id+"."+extension)
	root, err := artifacts.OpenFolder(folder)
	if err != nil {
		return err
	}
	defer root.Close()
	err = artifacts.Replace(root, target, func(file *os.File) error {
		if _, err := io.Copy(file, response.Body); err != nil {
			return failure.Failedf("Cannot download %s: %v", response.Request.URL, err)
		}
		return nil
	})
	if err == nil {
		fmt.Fprintln(call.Out, safetext.Line(filepath.Join(folder, target)))
	}
	return err
}

// targetOf is the folder and the file's name in it: --out names the file, or
// a directory that is there, which gets the name the image has.
func targetOf(out, name string) (string, string) {
	if out == "" {
		return ".", name
	}
	if info, err := os.Stat(out); err == nil && info.IsDir() || strings.HasSuffix(out, string(filepath.Separator)) {
		return out, name
	}
	return filepath.Dir(out), filepath.Base(out)
}
