package update

import (
	"context"
	"os"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

// A qits that runs for hours is older than the file it came from: `Before`
// replaces that file, and another command may have done so (qits-5299).

// Newest is the released version that is newer than this program; "" when none
// is, or when qits does not update itself here.
func Newest(ctx context.Context, call *handwritten.Call) (string, error) {
	if refusal(call.Platform.Env) != "" || !isRelease(call.Version) {
		return "", nil
	}
	latest, err := store{call.Platform}.latest(ctx)
	if err != nil || !newer(latest, call.Version) {
		return "", err
	}
	return latest, nil
}

// Renew makes sure that the newest release is installed, and is the file to
// start instead of this program.
func Renew(ctx context.Context, call *handwritten.Call) (string, error) {
	path, err := os.Readlink("/proc/self/exe")
	if err != nil {
		return "", failure.Failedf("Cannot find this program: %v", err)
	}
	return renew(ctx, call, strings.TrimSuffix(path, " (deleted)")) // it was replaced since the start
}

func renew(ctx context.Context, call *handwritten.Call, installed string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if refused := refusal(call.Platform.Env); refused != "" {
		return "", failure.Usagef("%s", refused)
	}
	u := &updater{store: store{call.Platform}, running: call.Version, installed: installed, staging: call.Platform.Env.CacheHome()}
	u.before, _ = os.Stat(installed)
	if u.before == nil || !isInstallation(installed) {
		return "", failure.Failedf("This process does not run from an installed qits, so it does not replace itself.")
	}
	latest, err := u.store.latest(ctx)
	if err != nil {
		return "", err
	}
	if there, err := versionOf(ctx, installed); err == nil && isRelease(there) && !newer(latest, there) {
		return installed, nil
	}
	if _, err := u.install(ctx, latest); err != nil {
		return "", err
	}
	return installed, nil
}
