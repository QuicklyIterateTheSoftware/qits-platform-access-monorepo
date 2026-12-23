package releases

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

const signingKey = "/release/api/signing-keys/android"

var noBase64 = regexp.MustCompile(`[^A-Za-z0-9+/=]`)

// export writes the platform's Android signing key and its password into two
// new files that only their owner may read. It never prints either.
func export(ctx context.Context, call *handwritten.Call) error {
	dir := filepath.Clean(call.Text("out"))
	keystore, password := filepath.Join(dir, "qits-android-signing.p12"), filepath.Join(dir, "qits-android-signing.password")
	// Before the key leaves the platform: each export is recorded there.
	for _, file := range []string{keystore, password} {
		if _, err := os.Lstat(file); err == nil {
			return failure.Failedf("%s exists already; nothing was exported. Move it away first.", file)
		}
	}
	fingerprint := call.Text("confirm")
	if fingerprint == "" {
		key, err := get(ctx, call, signingKey)
		if status(err) == http.StatusNotFound {
			return failure.Failedf("No Android signing key is stored; there is nothing to export.")
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(call.Err, "The stored key's fingerprint is %s.\nType it to export the key: ", clean(key.Text("certificateSha256")))
		typed, _ := bufio.NewReader(call.In).ReadString('\n')
		if fingerprint = strings.TrimSpace(typed); fingerprint == "" {
			return failure.Failedf("No fingerprint was typed; nothing was exported.")
		}
	}
	said, err := send(ctx, call, http.MethodPost, signingKey+"/export", body{"confirm": fingerprint})
	if err != nil {
		return err
	}
	key, err := base64.StdEncoding.DecodeString(noBase64.ReplaceAllString(said.Text("keystore"), ""))
	if err != nil {
		return failure.Failedf("qits-release answered with a keystore that is not base64.")
	}
	secret := said.Text("password")
	if len(key) == 0 || secret == "" {
		return failure.Failedf("qits-release answered without a keystore or a password.")
	}
	if err = os.MkdirAll(dir, 0o777); err == nil {
		if err = writeNew(keystore, key); err == nil {
			if err = writeNew(password, []byte(secret+"\n")); err != nil {
				_ = os.Remove(keystore) // useless without its password
			}
		}
	}
	var at *fs.PathError
	switch {
	case errors.Is(err, fs.ErrExist) && errors.As(err, &at):
		return failure.Failedf("%s exists already; it was not overwritten.", at.Path)
	case err != nil:
		return failure.Failedf("Cannot write in %s: %v", dir, err)
	}
	fmt.Fprintf(call.Out, "%s\n%s\n", keystore, password)
	return nil
}

// writeNew never writes over a file, and leaves none that is not whole.
func writeNew(path string, content []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(content)
	if closed := file.Close(); err == nil {
		err = closed
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}
