package winsetup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/tray"
)

var (
	releasePattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)
	sha256Pattern  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

const binaryAccept = "application/octet-stream"

// LatestVersion queries qits-artifacts for the newest released version of
// qits-tray-windows-amd64.
func LatestVersion(ctx context.Context, p *platform.Platform) (string, error) {
	resp, err := p.Do(ctx, platform.Request{
		App:    "registry",
		Method: http.MethodGet,
		Path:   "/artifacts/api/repositories/daemons/daemons",
		Header: http.Header{"Accept": {"application/json"}},
	})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var list struct {
		Daemons []struct {
			Name          string `json:"name"`
			LatestVersion string `json:"latestVersion"`
		} `json:"daemons"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return "", failure.Failedf("The list of daemons at %s cannot be read: %v", resp.Request.URL, err)
	}
	for _, d := range list.Daemons {
		if d.Name != ArtifactName {
			continue
		}
		if len(d.LatestVersion) > 64 || !releasePattern.MatchString(d.LatestVersion) {
			return "", failure.Failedf("The store's latest version of %s is not a release version.", ArtifactName)
		}
		return d.LatestVersion, nil
	}
	return "", failure.Failedf("The store at %s names no released version of %s.", resp.Request.URL, ArtifactName)
}

// DownloadVersion downloads version of qits-tray-windows-amd64 and verifies its
// Content-Length, Docker-Content-Digest SHA-256, and PE32+ Windows GUI header.
func DownloadVersion(ctx context.Context, p *platform.Platform, version string) ([]byte, error) {
	path := "/artifacts/daemons/" + ArtifactName + "/" + version

	headResp, err := p.Do(ctx, platform.Request{
		App:    "registry",
		Method: http.MethodHead,
		Path:   path,
		Header: http.Header{"Accept": {binaryAccept}},
		Stream: true,
	})
	if err != nil {
		return nil, err
	}
	headResp.Body.Close()

	digest := strings.ToLower(strings.TrimSpace(headResp.Header.Get("Docker-Content-Digest")))
	size := headResp.ContentLength
	if size <= 0 || !sha256Pattern.MatchString(digest) {
		return nil, failure.Failedf("HEAD %s did not say the file's length and sha256 digest, so the download could not be verified.", headResp.Request.URL)
	}

	getResp, err := p.Do(ctx, platform.Request{
		App:    "registry",
		Method: http.MethodGet,
		Path:   path,
		Header: http.Header{"Accept": {binaryAccept}},
		Stream: true,
	})
	if err != nil {
		return nil, err
	}
	defer getResp.Body.Close()

	var buf bytes.Buffer
	sum := sha256.New()
	if _, err := io.Copy(io.MultiWriter(&buf, sum), getResp.Body); err != nil {
		return nil, failure.Failedf("Cannot download %s: %v", getResp.Request.URL, err)
	}
	data := buf.Bytes()
	if int64(len(data)) != size {
		return nil, failure.Failedf("The download of %s %s is %d bytes, not the %d the store announced.", ArtifactName, version, len(data), size)
	}
	if got := fmt.Sprintf("sha256:%x", sum.Sum(nil)); got != digest {
		return nil, failure.Failedf("The download of %s %s does not have the sha256 digest the store announced.", ArtifactName, version)
	}
	if err := tray.ValidatePE32PlusGUI(data); err != nil {
		return nil, failure.Failedf("The download of %s %s is not a valid Windows GUI executable: %v", ArtifactName, version, err)
	}
	return data, nil
}
