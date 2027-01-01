package update

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// published is the name each release has in the store, the Java ones too.
const published = "qits-platform-access-cli"

var sha256Digest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// store is qits-artifacts' daemons, which install.sh reads too.
type store struct{ platform *platform.Platform }

const binary = "application/octet-stream"

func (s store) do(ctx context.Context, method, path, accept string) (*http.Response, error) {
	return s.platform.Do(ctx, platform.Request{App: "registry", Method: method, Path: path,
		Header: http.Header{"Accept": {accept}}, Stream: accept == binary})
}

func (s store) latest(ctx context.Context) (string, error) {
	cliLatest, _, err := s.latestVersions(ctx)
	return cliLatest, err
}

func (s store) latestVersions(ctx context.Context) (cliLatest, trayLatest string, err error) {
	response, err := s.do(ctx, http.MethodGet, "/artifacts/api/repositories/daemons/daemons", "application/json")
	if err != nil {
		return "", "", err
	}
	defer response.Body.Close()
	var list struct {
		Daemons []struct{ Name, LatestVersion string }
	}
	if err := json.NewDecoder(response.Body).Decode(&list); err != nil {
		return "", "", failure.Failedf("The list of versions at %s cannot be read: %v", response.Request.URL, err)
	}
	foundCLI := false
	for _, daemon := range list.Daemons {
		switch daemon.Name {
		case published:
			if !isRelease(daemon.LatestVersion) {
				return "", "", failure.Failedf("The store's latest version of %s is not a release version.", published)
			}
			cliLatest = daemon.LatestVersion
			foundCLI = true
		case "qits-tray-windows-amd64":
			if isRelease(daemon.LatestVersion) {
				trayLatest = daemon.LatestVersion
			}
		}
	}
	if !foundCLI {
		return "", "", failure.Failedf("The store at %s names no released version of %s.", response.Request.URL, published)
	}
	return cliLatest, trayLatest, nil
}

func filePath(version string) string { return "/artifacts/daemons/" + published + "/" + version }

// describe is the size and the digest (sha256:...) of a version's file.
func (s store) describe(ctx context.Context, version string) (int64, string, error) {
	response, err := s.do(ctx, http.MethodHead, filePath(version), binary)
	if err != nil {
		return 0, "", err
	}
	response.Body.Close()
	digest := strings.ToLower(strings.TrimSpace(response.Header.Get("Docker-Content-Digest")))
	if response.ContentLength <= 0 || !sha256Digest.MatchString(digest) {
		return 0, "", failure.Failedf("HEAD %s did not say the file's length and sha256 digest, so a download could not be checked.", response.Request.URL)
	}
	return response.ContentLength, digest, nil
}

func (s store) download(ctx context.Context, version string, to io.Writer) error {
	response, err := s.do(ctx, http.MethodGet, filePath(version), binary)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if _, err := io.Copy(to, response.Body); err != nil {
		return failure.Failedf("Cannot download %s: %v", response.Request.URL, err)
	}
	return nil
}
