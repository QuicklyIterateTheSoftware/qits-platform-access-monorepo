package adhoc

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The lease of an ad-hoc workspace is qits-workspaces' (qits-5350): this
// installation claims it, gets the container's spec, and then says about every
// minute that the container runs.

// What the platform calls the states and its refusals.
const (
	stateRunning = "RUNNING"
	stateExited  = "EXITED"
	stateFailed  = "FAILED"
	stateEnding  = "ENDING"
	stateEnded   = "ENDED"

	codeEnded      = "LEASE_ENDED"
	codeEnding     = "LEASE_ENDING"
	codeNotRunning = "LEASE_NOT_RUNNING"
	codeClaimed    = "LEASE_CLAIMED"
	codeNotClaimed = "LEASE_NOT_CLAIMED"
	codeNoLease    = "NO_SUCH_LEASE"
)

func codeOf(err error) string {
	var refused *failure.Error
	if errors.As(err, &refused) {
		return refused.Code
	}
	return ""
}

// lease is one as this installation holds it.
type lease struct {
	p                  *platform.Platform
	id, claimant, host string
	// inSystem has the ids of leases that qits-system answered for. Copies share
	// it, and a copy may get another id.
	inSystem *sync.Map
}

var claimantForm = regexp.MustCompile(`^[0-9a-f]{64}$`)

// claimantOf is the secret id of this installation. It is made once.
func claimantOf(folder string) (string, error) {
	path := filepath.Join(folder, "claimant")
	failed := func(err error) error {
		return failure.Failedf("Cannot keep this installation's id in %s: %v", path, err)
	}
	lock, err := private.Acquire(path + ".lock")
	if err != nil {
		return "", failed(err)
	}
	defer lock.Release()
	if raw, err := os.ReadFile(path); err == nil && claimantForm.Match(raw) {
		return string(raw), nil
	}
	id := make([]byte, 32)
	if _, err := rand.Read(id); err != nil {
		return "", failed(err)
	}
	made := fmt.Sprintf("%x", id)
	if err := private.Write(path, []byte(made)); err != nil {
		return "", failed(err)
	}
	return made, nil
}

func hostname() string {
	name, err := os.Hostname()
	if err != nil || strings.TrimSpace(name) == "" {
		return "a workstation"
	}
	return safetext.Line(name)
}

func (l lease) call(ctx context.Context, verb string, body any) (*answer.Value, error) {
	ask := func(app, path string) (*answer.Value, error) {
		return answer.Call(ctx, l.p, platform.Request{App: app, Method: http.MethodPost, Path: answer.Path(path+"/{}/"+verb, l.id)}, body)
	}
	// All about qits-system goes when no lease is left there (qits-5350).
	system := func() (*answer.Value, error) { return ask("system", "/system/api/leases") }
	if _, there := l.inSystem.Load(l.id); there { // also while qits-workspaces is away
		said, err := system()
		if codeOf(err) != codeNoLease {
			return said, err
		}
		l.inSystem.Delete(l.id)
	}
	said, err := ask("workspaces", "/workspaces/api/adhoc/leases")
	if !unknown(err) {
		return said, err
	}
	old, refused := system()
	switch {
	case refused == nil:
		l.inSystem.Store(l.id, true)
	case codeOf(refused) == codeNoLease && codeOf(err) != codeNoLease:
		return nil, err // qits-workspaces may have it, and be an older version for now
	}
	return old, refused
}

// unknown says whether the service does not have the lease, or, as one of
// before qits-5350, no such operation. A service that is away says neither.
func unknown(err error) bool {
	var refused *failure.Error
	return errors.As(err, &refused) && (refused.Code == codeNoLease ||
		refused.Status == http.StatusNotFound || refused.Status == http.StatusMethodNotAllowed)
}

// claim takes the lease, or takes it again, and gets its spec. Each claim also
// counts as a sign of life.
func (l lease) claim(ctx context.Context) (*spec, error) {
	said, err := l.call(ctx, "claim", struct {
		Claimant string `json:"claimant"`
		Host     string `json:"host"`
	}{l.claimant, l.host})
	if err != nil {
		return nil, err
	}
	return specOf(said.At("spec"))
}

// report says what the container does, and returns the state of the lease.
func (l lease) report(ctx context.Context, state, detail string, exit *int) (string, error) {
	said, err := l.call(ctx, "report", struct {
		Claimant string `json:"claimant"`
		State    string `json:"state"`
		Detail   string `json:"detail,omitempty"`
		Exit     *int   `json:"exitCode,omitempty"`
	}{l.claimant, state, detail, exit})
	if err != nil {
		return "", err
	}
	return said.Text("state"), nil
}

// spec is all that a claimed lease may say of the container. Whatever else
// stands in the answer is not read.
type spec struct {
	image    string
	env      map[string]string
	uid, gid int

	memory, swap, pids, cpus int64 // 0 is no limit; swap counts the memory too
	oomScore                 int64
}

var (
	imageForm = regexp.MustCompile(`^[a-z0-9.-]+(:[0-9]+)?(/[a-z0-9]+([._-]+[a-z0-9]+)*)+(:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127})?(@sha256:[a-f0-9]{64})?$`)
	nameForm  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
)

// specOf reads the spec. An error names a field, never a value of the
// environment.
func specOf(said *answer.Value) (*spec, error) {
	unusable := func(what string) error {
		return failure.Failedf("The platform gave a container spec that this qits does not start: %s.", what)
	}
	s := &spec{image: said.Text("image"), env: map[string]string{}}
	if !imageForm.MatchString(s.image) {
		return nil, unusable("its image has no usable name")
	}
	if env := said.At("env"); env.Object() {
		for _, name := range env.Names() {
			value := env.Field(name)
			if !nameForm.MatchString(name) || !value.IsText() || strings.ContainsRune(value.String(), 0) {
				return nil, unusable("its environment has an unusable variable")
			}
			s.env[name] = value.String()
		}
	}
	user, group, _ := strings.Cut(said.Text("user"), ":")
	uid, err := strconv.Atoi(user)
	if err != nil || uid <= 0 || uid > 1<<30 {
		return nil, unusable("its user is no number above 0")
	}
	s.uid = uid
	if group != "" {
		if s.gid, err = strconv.Atoi(group); err != nil || s.gid < 0 || s.gid > 1<<30 {
			return nil, unusable("its group is no number")
		}
	}
	limits := said.At("limits")
	for _, one := range []struct {
		name string
		into *int64
	}{{"memory", &s.memory}, {"memorySwap", &s.swap}} {
		if text := limits.Text(one.name); text == "-1" && one.name == "memorySwap" {
			*one.into = -1
		} else if text != "" {
			if *one.into, err = size(text); err != nil {
				return nil, unusable("its " + one.name + " is no size")
			}
		}
	}
	if text := limits.Text("cpus"); text != "" {
		n, err := strconv.ParseFloat(text, 64)
		if err != nil || !(n >= 0 && n < 1<<20) {
			return nil, unusable("its cpus is no number")
		}
		s.cpus = int64(n * 1e9)
	}
	s.pids = limits.Int("pidsLimit")
	// Below 0 the kernel would stop the person's own programs before it.
	s.oomScore = min(max(limits.Int("oomScoreAdj"), 0), 1000)
	return s, nil
}

// limit sets another memory limit; the swap on top of it stays the same.
func (s *spec) limit(memory int64) {
	if memory == 0 {
		return
	}
	if s.swap > 0 {
		s.swap = memory + max(0, s.swap-s.memory)
	}
	s.memory = memory
}
