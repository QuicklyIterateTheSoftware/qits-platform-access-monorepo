package work

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/artifacts"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const (
	// maxAttachmentBytes is the per-file limit enforced by qits-projects (10 MiB decoded).
	// A larger file is refused locally so it is neither read whole nor sent.
	maxAttachmentBytes = 10 << 20
	// largeAttachmentBytes is the threshold above which attachments carry a large-file warning (64 KiB).
	largeAttachmentBytes = 64 << 10
)

var attachmentRoles = []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk", "qits:desk-admin", "qits:system"}

func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func addAttachment(ctx context.Context, call *handwritten.Call) error {
	path := call.Text("file")
	data, err := readAttachment(path)
	if err != nil {
		return err
	}
	filename := call.Text("name")
	if _, given := call.Line.Values["name"]; !given || filename == "" {
		filename = filepath.Base(path)
	}
	body := map[string]any{
		"filename":   filename,
		"dataBase64": base64.StdEncoding.EncodeToString(data),
	}
	if mimeType := call.Text("type"); mimeType != "" {
		body["mimeType"] = mimeType
	}
	request := platform.Request{
		App:    projects,
		Method: http.MethodPost,
		Path:   item(call) + "/attachments",
		Roles:  attachmentRoles,
	}
	v, err := answer.Call(ctx, call.Platform, request, body)
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		large := "no"
		if v.True("large") || v.Int("size") > largeAttachmentBytes {
			large = "yes (search in it or read parts, do not read whole)"
		}
		rest.Fields(call,
			"id", v.Text("id"),
			"filename", v.Text("filename"),
			"type", v.Text("mimeType"),
			"size", humanSize(int64(v.Int("size"))),
			"large", large,
			"sha256", v.Text("sha256"),
			"?url", v.Text("url"),
		)
	})
}

// readAttachment reads a local file up to maxAttachmentBytes, refusing empty files,
// directories, and files larger than 10 MiB before anything is sent.
func readAttachment(name string) ([]byte, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, failure.Usagef("Cannot read %s: %v", name, unwrappedPathError(err))
	}
	defer file.Close()
	info, err := file.Stat()
	switch {
	case err != nil:
		return nil, failure.Usagef("Cannot read %s: %v", name, unwrappedPathError(err))
	case info.IsDir():
		return nil, failure.Usagef("%s is a directory: name a file to attach.", name)
	case info.Mode().IsRegular() && info.Size() == 0:
		return nil, failure.Failedf("%s is empty (0 bytes). Nothing was sent.", name)
	case info.Mode().IsRegular() && info.Size() > maxAttachmentBytes:
		return nil, attachmentTooLarge(name, info.Size(), false)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxAttachmentBytes+1))
	if err != nil {
		return nil, failure.Usagef("Cannot read %s: %v", name, unwrappedPathError(err))
	}
	if len(data) == 0 {
		return nil, failure.Failedf("%s is empty (0 bytes). Nothing was sent.", name)
	}
	if len(data) > maxAttachmentBytes {
		return nil, attachmentTooLarge(name, int64(len(data)), true)
	}
	return data, nil
}

func attachmentTooLarge(name string, size int64, cut bool) error {
	has := "it has"
	if cut {
		has = "it has at least"
	}
	return failure.Failedf("%s: The file is larger than 10 MiB (%d bytes): %s %d bytes. Nothing was sent.", name, maxAttachmentBytes, has, size)
}

func unwrappedPathError(err error) error {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}

func downloadAttachment(ctx context.Context, call *handwritten.Call) error {
	out := call.Text("output")
	if out == "" {
		return failure.Usagef("--output <file> is required.")
	}
	if info, err := os.Stat(out); err == nil && info.IsDir() || strings.HasSuffix(out, string(filepath.Separator)) {
		return failure.Usagef("%s is a directory: name a file to write.", out)
	}
	path := answer.Path(root+"/{}/attachments/{}/content", call.Text("entity"), call.Text("attachment"))
	response, err := call.Platform.Do(ctx, platform.Request{
		App:    projects,
		Method: http.MethodGet,
		Path:   path,
		Stream: true,
		Roles:  attachmentRoles,
	})
	if err != nil {
		return err
	}
	defer response.Body.Close()
	folder, target := filepath.Dir(out), filepath.Base(out)
	rootDir, err := artifacts.OpenFolder(folder)
	if err != nil {
		return err
	}
	defer rootDir.Close()
	err = artifacts.Replace(rootDir, target, func(file *os.File) error {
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
