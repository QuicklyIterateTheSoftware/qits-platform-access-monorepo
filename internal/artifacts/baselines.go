package artifacts

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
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
	root, repository := call.Text("root"), call.Text("store-repository")
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return failure.Failedf("--root %s is not a directory", root)
	}
	if !plain(repository) {
		return failure.Failedf("--store-repository '%s' is not a plain name", repository)
	}
	wanted, err := includes(call)
	if err != nil {
		return err
	}
	refs := filepath.Join(root, call.Text("refs"))
	var names []string // of the baselines, relative to the root
	err = filepath.WalkDir(refs, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if path == refs && errors.Is(err, fs.ErrNotExist) {
				return nil // no baselines
			}
			return err
		}
		relative, _ := filepath.Rel(refs, path)
		if name, ok := strings.CutSuffix(filepath.ToSlash(relative), suffix); ok && name != "" && entry.Type().IsRegular() && wanted(name) {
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
			one := baseline{call: call, repository: repository, name: name, target: filepath.Join(root, filepath.FromSlash(name)),
				reference: filepath.Join(refs, filepath.FromSlash(name)+suffix)}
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
	call                                *handwritten.Call
	repository, name, target, reference string
}

// pull says whether it had to download the file. An error of this machine is
// no *failure.Error.
func (b baseline) pull(ctx context.Context) (bool, error) {
	text, err := os.ReadFile(b.reference)
	if err != nil {
		return false, err
	}
	found := reference.FindStringSubmatch(string(text))
	if found == nil {
		return false, failure.Failedf("it is not a baseline reference: it must be exactly one line, 'sha256:<64 lowercase hex> <size in bytes>'")
	}
	digest := found[1]
	size, _ := strconv.ParseInt(found[2], 10, 64)
	holds := func(path string) (string, int64, error) {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return "", 0, err
		}
		return sum(path)
	}
	if got, length, err := holds(b.target); err == nil && got == digest && length == size {
		return false, nil
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(b.target), 0o777); err != nil {
		return false, err
	}
	path := answer.Path("/artifacts/api/repositories/{}/blobs/{}", b.repository, digest)
	for try := 0; ; try++ {
		err = replace(b.target, func(file *os.File) error {
			if err := download(ctx, b.call.Platform, path, file); err != nil {
				return err
			}
			got, length, err := sum(file.Name())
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
	return func(path string) bool {
		for _, pattern := range patterns {
			if pattern.MatchString(path) {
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
