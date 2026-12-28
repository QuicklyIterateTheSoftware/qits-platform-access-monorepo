// Package artifacts has the commands of `qits artifacts` that put files of
// the store on this machine, and the list of the Android packages.
package artifacts

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const (
	app   = "registry"
	apks  = "/artifacts/api/repositories/apk/apks"
	files = "it writes files on your machine"
)

// Commands are all of this package.
func Commands() []handwritten.Command {
	return []handwritten.Command{
		{Command: apkListText, Reads: true, Run: apkList},
		{Command: apkDownloadText, NoMCP: files, Behaves: handwritten.Local, Run: apkDownload},
		{Command: fetchDeployedPactsText, NoMCP: files, Behaves: handwritten.Local, Run: deployedPacts},
		{Command: baselinesPullText, NoMCP: files, Behaves: handwritten.Local, Run: pull},
	}
}

var plainName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// plain names are safe in a path and in a file name.
func plain(text string) bool { return plainName.MatchString(text) && !strings.Contains(text, "..") }

func notPlain(what, text string) error {
	return failure.Usagef("%s must be a plain name, such as qits-landing-kotlinapp or 2026.1218.1, not '%s'.", what, text)
}

// versionsOf are the versions of the apk, the newest first.
func versionsOf(ctx context.Context, call *handwritten.Call, name string) (*answer.Value, error) {
	v, err := answer.Get(ctx, call.Platform, app, answer.Path(apks+"/{}/versions", name))
	if err == nil && !v.At("versions").IsList() {
		err = failure.Failedf("qits-artifacts answered without a versions list.")
	}
	return v, err
}

func apkList(ctx context.Context, call *handwritten.Call) error {
	column := func(heading, path string) operation.Column { return operation.Column{Heading: heading, Path: path} }
	name := call.Text("name")
	if name == "" {
		v, err := answer.Get(ctx, call.Platform, app, apks)
		if err == nil && !v.At("apks").IsList() {
			err = failure.Failedf("qits-artifacts answered without an apks list.")
		}
		if err != nil {
			return err
		}
		return call.Print(v, func() {
			operation.Table(call, v.Items("apks"), column("NAME", "name"), column("LATEST", "latestVersion"),
				column("VERSION CODE", "latestVersionCode"), column("VERSIONS", "versionCount"))
		})
	}
	if !plain(name) {
		return notPlain("--name", name)
	}
	v, err := versionsOf(ctx, call, name)
	if err != nil {
		return err
	}
	return call.Print(v, func() {
		for _, one := range v.Items("versions") {
			one.Set("sizeBytes", operation.Bytes(one.Int("sizeBytes")))
		}
		operation.Table(call, v.Items("versions"), column("VERSION", "version"), column("VERSION CODE", "versionCode"), column("SIZE", "sizeBytes"),
			column("CERTIFICATE SHA-256", "certificateSha256"), column("PUBLISHED", "publishedAt"))
	})
}

func apkDownload(ctx context.Context, call *handwritten.Call) error {
	name, version, folder := call.Text("name"), call.Text("version"), call.Text("out")
	if !plain(name) {
		return notPlain("--name", name)
	}
	if version != "" && !plain(version) {
		return notPlain("--version", version)
	}
	all, err := versionsOf(ctx, call, name)
	if err != nil {
		return err
	}
	var found *answer.Value
	for _, one := range all.Items("versions") {
		if version == "" || one.Text("version") == version {
			found = one
			break
		}
	}
	switch {
	case found == nil && version == "":
		return failure.Failedf("No version of %s is published.", name)
	case found == nil:
		return failure.Failedf("%s has no version %s.", name, version)
	}
	version = found.Text("version")
	digest, known := strings.CutPrefix(strings.ToLower(found.Text("digest")), "sha256:")
	if !plain(version) {
		return failure.Failedf("The store lists the version '%s', which is no plain name.", version)
	}
	if !known || len(digest) != 64 {
		return failure.Failedf("qits-artifacts listed %s %s without a sha256 digest, so it cannot be checked.", name, version)
	}
	root, err := OpenFolder(folder)
	if err != nil {
		return err
	}
	defer root.Close()
	target := name + "-" + version + ".apk"
	err = Replace(root, target, func(file *os.File) error {
		if err := download(ctx, call.Platform, answer.Path("/artifacts/apk/{}/{}", name, version), file); err != nil {
			return err
		}
		got, _, err := sum(file)
		if err == nil && got != digest {
			err = failure.Failedf("The downloaded %s %s is sha256:%s, not the sha256:%s the store lists; nothing was written.", name, version, got, digest)
		}
		return err
	})
	if err == nil {
		fmt.Fprintln(call.Out, safetext.Line(filepath.Join(folder, target)))
	}
	return err
}

// OpenFolder makes the folder a person named, and opens it. What is written
// below it goes through the root, so no symbolic link in it leads outside.
func OpenFolder(folder string) (*os.Root, error) {
	if err := os.MkdirAll(folder, 0o777); err != nil {
		return nil, failure.Failedf("Cannot create %s: %v", folder, err)
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, failure.Failedf("Cannot write in %s: %v", folder, err)
	}
	return root, nil
}

// Replace fills a new file beside the target and moves it there. Nothing is
// left of it when fill fails.
func Replace(root *os.Root, target string, fill func(*os.File) error) error {
	part := path.Join(path.Dir(target), ".qits-"+rand.Text()+".part")
	file, err := root.OpenFile(part, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return failure.Failedf("Cannot write %s: %v", target, err)
	}
	defer root.Remove(part) // after the move there is none
	err = fill(file)
	if closed := file.Close(); err == nil && closed != nil {
		err = failure.Failedf("Cannot write %s: %v", target, closed)
	}
	if err != nil {
		return err
	}
	if err := root.Rename(part, target); err != nil {
		return failure.Failedf("Cannot write %s: %v", target, err)
	}
	return nil
}

func download(ctx context.Context, p *platform.Platform, address string, into io.Writer) error {
	response, err := p.Do(ctx, platform.Request{App: app, Method: http.MethodGet, Path: address, Header: http.Header{"Accept": {"*/*"}}, Stream: true})
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if _, err := io.Copy(into, response.Body); err != nil {
		return failure.Failedf("Cannot download %s: %v", response.Request.URL, err)
	}
	return nil
}

// sum is the sha-256 of the whole file, in hex, and its size.
func sum(file *os.File) (string, int64, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", 0, err
	}
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	return fmt.Sprintf("%x", hash.Sum(nil)), size, err
}

// deployedPacts writes the pacts that the provider's deployed consumers were
// built against. The Go services' contract tests run it.
func deployedPacts(ctx context.Context, call *handwritten.Call) error {
	provider, out := call.Text("provider"), call.Text("out")
	if !plain(provider) {
		return failure.Usagef("--provider is a repository name, such as qits-projects-service, not '%s'.", provider)
	}
	v, err := answer.Get(ctx, call.Platform, "maintenance", "/maintenance/api/deployed-pacts"+answer.Query("provider", provider))
	if refused, _ := err.(*failure.Error); refused != nil && refused.Exit == failure.Failed {
		return failure.Failedf("Cannot list the deployed consumer pacts of %s, so none was fetched: %s", provider, refused.Message)
	}
	if err != nil {
		return err
	}
	if !v.At("pacts").IsList() {
		return failure.Failedf("qits-maintenance answered without a pacts list.")
	}
	// All names become paths, so they are checked before the first is written.
	pacts := v.Items("pacts")
	for _, pact := range pacts {
		for _, field := range []string{"consumerRepository", "pactVersion", "artifactId", "groupId"} {
			if text := pact.Text(field); !plain(text) || field == "groupId" && strings.HasSuffix(text, ".") {
				return failure.Failedf("qits-maintenance answered a pact whose %s is not a plain name: '%s'.", field, text)
			}
		}
	}
	root, err := OpenFolder(out)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, pact := range pacts {
		written, err := fetchPact(ctx, call, pact, provider, root)
		if err != nil {
			return err
		}
		if !call.Line.JSON {
			fmt.Fprintf(call.Out, "fetched %s pact %s for deployed %s\n", pact.Cell("consumerRepository"), pact.Cell("pactVersion"),
				operation.Cell(pact.At("deployedVersions")))
		}
		pact.Set("files", written)
	}
	v.Set("out", out)
	return call.Print(v, func() {
		switch len(pacts) {
		case 0:
			fmt.Fprintf(call.Out, "no deployed consumer pacts for %s\n", provider)
		case 1:
			fmt.Fprintf(call.Out, "fetched 1 pact for %s into %s\n", provider, safetext.Line(out))
		default:
			fmt.Fprintf(call.Out, "fetched %d pacts for %s into %s\n", len(pacts), provider, safetext.Line(out))
		}
	})
}

// fetchPact writes the pact files of one jar to <out>/<consumer>/<version>.
func fetchPact(ctx context.Context, call *handwritten.Call, pact *answer.Value, provider string, root *os.Root) ([]string, error) {
	group, artifact, version := pact.Text("groupId"), pact.Text("artifactId"), pact.Text("pactVersion")
	name := group + ":" + artifact + ":" + version
	var raw bytes.Buffer
	address := "/artifacts/maven/maven/" + strings.ReplaceAll(group, ".", "/") + "/" + artifact + "/" + version + "/" + artifact + "-" + version + ".jar"
	if err := download(ctx, call.Platform, address, &raw); err != nil {
		return nil, failure.Failedf("Cannot download %s: %v", name, err)
	}
	jar, err := zip.NewReader(bytes.NewReader(raw.Bytes()), int64(raw.Len()))
	if err != nil {
		return nil, failure.Failedf("%s is not a readable jar: %v", name, err)
	}
	folder := path.Join(pact.Text("consumerRepository"), version)
	var written []string
	for _, entry := range jar.File {
		file, ok := strings.CutPrefix(entry.Name, "pacts/")
		if suffix := "_" + provider + ".json"; !ok || !plain(file) || !strings.HasSuffix(file, suffix) || file == suffix {
			continue
		}
		if written == nil { // what an earlier run wrote goes
			if err := root.RemoveAll(folder); err != nil {
				return nil, failure.Failedf("Cannot write %s: %v", folder, err)
			}
			if err := root.MkdirAll(folder, 0o777); err != nil {
				return nil, failure.Failedf("Cannot write %s: %v", folder, err)
			}
		}
		content, err := entry.Open()
		if err != nil {
			return nil, failure.Failedf("Cannot read %s: %v", name, err)
		}
		text, err := io.ReadAll(content)
		content.Close()
		if err != nil {
			return nil, failure.Failedf("Cannot read %s: %v", name, err)
		}
		target := path.Join(folder, file)
		if err := root.WriteFile(target, text, 0o666); err != nil {
			return nil, failure.Failedf("Cannot write %s: %v", target, err)
		}
		written = append(written, filepath.Join(root.Name(), target))
	}
	if written == nil {
		return nil, failure.Failedf("%s holds no pacts/*_%s.json.", name, provider)
	}
	return written, nil
}
