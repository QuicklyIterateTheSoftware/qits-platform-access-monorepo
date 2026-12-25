package artifacts

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const (
	suffix   = ".ref"
	parallel = 8
	// retry is the exit code when the same run may work later.
	retry = 2
)

// waits are before each new try while the store is away for a moment. Tests
// shorten them.
var waits = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second, 30 * time.Second}

var reference = regexp.MustCompile(`^sha256:([0-9a-f]{64}) (0|[1-9][0-9]{0,17})\n$`)

// pull puts each file in place that a reference names. One that fails stops
// no other.
func pull(ctx context.Context, call *handwritten.Call) error {
	repository := call.Text("store-repository")
	if !plain(repository) {
		return failure.Failedf("--store-repository '%s' is not a plain name", repository)
	}
	wanted, err := includes(call)
	if err != nil {
		return err
	}
	// The references are the repository's, and so not to be trusted: all goes
	// through the root, which no symbolic link and no .. leaves.
	root, err := os.OpenRoot(call.Text("root"))
	if err != nil {
		return failure.Failedf("--root %s is not a directory", call.Text("root"))
	}
	defer root.Close()
	refs := path.Clean(filepath.ToSlash(call.Text("refs")))
	if !fs.ValidPath(refs) {
		return failure.Failedf("--refs '%s' must be a folder below --root", refs)
	}
	var names []string // of the baselines, relative to the root
	err = fs.WalkDir(root.FS(), refs, func(at string, entry fs.DirEntry, err error) error {
		if err != nil {
			if at == refs && errors.Is(err, fs.ErrNotExist) {
				return nil // no baselines
			}
			return err
		}
		name, ok := strings.CutSuffix(strings.TrimPrefix(at, refs+"/"), suffix)
		if ok && name != "" && entry.Type().IsRegular() && wanted(name) {
			names = append(names, name)
		}
		return nil
	})
	if err != nil {
		return &failure.Error{Message: fmt.Sprintf("cannot read %s: %v", refs, err), Exit: retry}
	}

	failed := make([]error, len(names))
	var downloaded, there atomic.Int32
	var wait sync.WaitGroup
	slots := make(chan struct{}, parallel)
	var say sync.Mutex
	for i, name := range names {
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			one := baseline{call: call, repository: repository, name: name, root: root, reference: path.Join(refs, name+suffix)}
			fetched, err := one.pull(ctx)
			failed[i] = err
			switch {
			case err != nil:
			case !fetched:
				there.Add(1)
			default:
				downloaded.Add(1)
				if call.On("verbose") {
					say.Lock()
					fmt.Fprintf(call.Err, "downloaded %s\n", safetext.Line(name))
					say.Unlock()
				}
			}
		})
	}
	wait.Wait()
	fmt.Fprintf(call.Out, "%d references, %d downloaded, %d already there\n", len(names), downloaded.Load(), there.Load())
	exit, count := retry, 0
	for i, err := range failed {
		if err == nil {
			continue
		}
		count++
		fmt.Fprintf(call.Err, "%s: %s\n", safetext.Line(names[i]+suffix), safetext.Line(err.Error()))
		if !later(err) {
			exit = failure.Failed
		}
	}
	if count > 0 {
		return &failure.Error{Message: fmt.Sprintf("%d of %d references were not pulled.", count, len(names)), Exit: exit}
	}
	return nil
}

// later says whether a new run may work: nothing answered, the service
// failed, or this machine did.
func later(err error) bool {
	var refused *failure.Error
	return !errors.As(err, &refused) || refused.Exit == retry || refused.Status >= 500
}

type baseline struct {
	call                        *handwritten.Call
	root                        *os.Root
	repository, name, reference string
}

// pull says whether it had to download the file. An error of this machine is
// no *failure.Error.
func (b baseline) pull(ctx context.Context) (bool, error) {
	text, err := b.root.ReadFile(b.reference)
	if err != nil {
		return false, err
	}
	found := reference.FindStringSubmatch(string(text))
	if found == nil {
		return false, failure.Failedf("it is not a baseline reference: it must be exactly one line, 'sha256:<64 lowercase hex> <size in bytes>'")
	}
	digest := found[1]
	size, _ := strconv.ParseInt(found[2], 10, 64)
	if err := b.check(); err != nil {
		return false, err
	}
	if file, err := b.root.Open(b.name); err == nil {
		got, length, err := sum(file)
		file.Close()
		if err == nil && got == digest && length == size {
			return false, nil
		}
	}
	if err := b.root.MkdirAll(path.Dir(b.name), 0o777); err != nil {
		return false, err
	}
	address := answer.Path("/artifacts/api/repositories/{}/blobs/{}", b.repository, digest)
	for try := 0; ; try++ {
		err = Replace(b.root, b.name, func(file *os.File) error {
			if err := download(ctx, b.call.Platform, address, file); err != nil {
				return err
			}
			got, length, err := sum(file)
			if err == nil && (got != digest || length != size) {
				err = &failure.Error{Exit: failure.Failed, Status: 422, Message: fmt.Sprintf(
					"the store's blob is sha256:%s, %d bytes, not what the reference names (sha256:%s, %d bytes)", got, length, digest, size)}
			}
			return err
		})
		var refused *failure.Error
		if !errors.As(err, &refused) || refused.Exit != failure.Failed {
			return true, err
		}
		away := refused.Status == 0 || refused.Status >= 502 && refused.Status <= 504
		if !away {
			return true, err
		}
		if try == len(waits) || ctx.Err() != nil {
			return true, &failure.Error{Message: refused.Message, Exit: retry}
		}
		select {
		case <-time.After(waits[try]):
		case <-ctx.Done():
		}
	}
}

// check refuses a place where no baseline belongs: outside of the root, in
// git's own folder, or behind a symbolic link.
func (b baseline) check() error {
	if !fs.ValidPath(b.name) {
		return failure.Failedf("%s is no path below --root", b.name)
	}
	parts := strings.Split(b.name, "/")
	if slices.ContainsFunc(parts, func(part string) bool { return strings.EqualFold(part, ".git") }) {
		return failure.Failedf("%s is in git's own folder", b.name)
	}
	at := ""
	for _, part := range parts {
		at = path.Join(at, part)
		info, err := b.root.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return failure.Failedf("%s is a symbolic link; no baseline is written there", at)
		}
	}
	return nil
}

// includes says whether a path matches one --include; without any, all do.
func includes(call *handwritten.Call) (func(string) bool, error) {
	given, _ := call.Line.Values["include"].([]any)
	var patterns []*regexp.Regexp
	for _, one := range given {
		glob := fmt.Sprint(one)
		if strings.TrimSpace(glob) == "" {
			return nil, failure.Failedf("--include is empty")
		}
		if strings.HasPrefix(glob, "/") || strings.Contains(glob, `\`) {
			return nil, failure.Failedf("--include '%s' must be relative to --root, with / between directories", glob)
		}
		pattern, err := regexp.Compile(expression(glob))
		if err != nil {
			return nil, failure.Failedf("--include '%s' is not a glob: %v", glob, err)
		}
		patterns = append(patterns, pattern)
	}
	return func(name string) bool {
		for _, pattern := range patterns {
			if pattern.MatchString(name) {
				return true
			}
		}
		return len(patterns) == 0
	}, nil
}

// expression is the glob as a regular expression: * and ? stay inside one
// directory, ** crosses them, {a,b} is either, [a-z] and [!a] are sets.
func expression(glob string) string {
	var out strings.Builder
	depth := 0
	for i := 0; i < len(glob); i++ {
		switch c := glob[i]; {
		case strings.HasPrefix(glob[i:], "**"):
			out.WriteString(".*")
			i++
		case c == '*':
			out.WriteString("[^/]*")
		case c == '?':
			out.WriteString("[^/]")
		case c == '[' && strings.HasPrefix(glob[i:], "[!"):
			out.WriteString("[^/")
			i++
		case c == '[' || c == ']' || c == '-':
			out.WriteByte(c)
		case c == '{':
			depth++
			out.WriteString("(?:")
		case c == '}' && depth > 0:
			depth--
			out.WriteByte(')')
		case c == ',' && depth > 0:
			out.WriteByte('|')
		case c >= 0x80:
			out.WriteByte(c)
		default:
			out.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return "^(?s:" + out.String() + ")$"
}
