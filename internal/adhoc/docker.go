package adhoc

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// engine is this machine's Docker, over its API: a container's environment
// then stands on no command line and in no file, and the container has exactly
// what is written down here.
type engine struct {
	client  *http.Client
	socket  string
	secrets []string // never in an error
}

// elsewhere is what a person can do on a machine that cannot run a workspace.
const elsewhere = "`qits agents open` needs neither Docker nor a git mirror here: it shows the agents that run on other machines, and you can work with them."

const (
	engineLimit = time.Minute
	stopSeconds = 15
	mostAnswer  = 8 << 20
)

// refusedByEngine is an answer of Docker that is no success.
type refusedByEngine struct {
	status  int
	message string
}

func (r *refusedByEngine) Error() string { return "Docker refused: " + r.message }

func missing(err error) bool {
	var refused *refusedByEngine
	return errors.As(err, &refused) && refused.status == http.StatusNotFound
}

// engineOf is the Docker that the docker command uses, if it runs here.
func engineOf(ctx context.Context, env platform.Env) (*engine, error) {
	if program.Find(env, "docker") == "" {
		return nil, failure.Failedf("There is no docker on the PATH. An ad-hoc agent runs in a container: install Docker.\n%s", elsewhere)
	}
	address := env["DOCKER_HOST"]
	if address == "" {
		said, err := program.Run(ctx, program.Command{Args: []string{"docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}"}, Env: env, Limit: engineLimit})
		if err == nil && said.OK() {
			address = strings.TrimSpace(said.Out)
		}
	}
	if address == "" {
		address = "unix:///var/run/docker.sock"
	}
	socket, ok := strings.CutPrefix(address, "unix://")
	if !ok {
		return nil, failure.Failedf("Docker is at %s, not on this machine. An ad-hoc agent needs the Docker of this machine.\n%s", safetext.Line(address), elsewhere)
	}
	e := &engine{socket: socket, client: &http.Client{Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "unix", socket)
		}}}}
	if err := e.call(ctx, http.MethodGet, "/version", nil, nil); err != nil {
		return nil, failure.Failedf("Docker does not answer: %v. Start Docker.", err)
	}
	return e, nil
}

// send is one request. The caller closes the body.
func (e *engine) send(ctx context.Context, method, path string, kind string, body io.Reader) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, body)
	if err != nil {
		return nil, errors.New("cannot make a request for Docker")
	}
	if body != nil {
		request.Header.Set("Content-Type", kind)
	}
	response, err := e.client.Do(request)
	if err != nil {
		var wrapped *url.Error
		if errors.As(err, &wrapped) {
			err = wrapped.Err
		}
		return nil, err
	}
	if response.StatusCode < 400 {
		return response, nil
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	var said struct{ Message string }
	if json.Unmarshal(raw, &said) != nil || said.Message == "" {
		said.Message = fmt.Sprintf("HTTP %d", response.StatusCode)
	}
	return nil, &refusedByEngine{response.StatusCode, e.masked(safetext.Line(said.Message))}
}

// masked is the text without the values of the environment: Docker may quote
// one that it does not like.
func (e *engine) masked(text string) string {
	for _, secret := range e.secrets {
		if len(secret) > 3 {
			text = strings.ReplaceAll(text, secret, "***")
			text = strings.ReplaceAll(text, safetext.Line(secret), "***")
		}
	}
	return text
}

func (e *engine) call(ctx context.Context, method, path string, body, into any) error {
	return e.within(ctx, engineLimit, method, path, body, into)
}

func (e *engine) within(ctx context.Context, limit time.Duration, method, path string, body, into any) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var content io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return errors.New("cannot write a request for Docker")
		}
		content = bytes.NewReader(raw)
	}
	response, err := e.send(ctx, method, path, "application/json", content)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if into == nil {
		_, _ = io.Copy(io.Discard, response.Body)
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, mostAnswer)).Decode(into); err != nil {
		return errors.New("Docker answered no JSON that qits can read")
	}
	return nil
}

// inspected is what qits reads of a container.
type inspected struct {
	ID    string `json:"Id"`
	State struct {
		Running   bool
		ExitCode  int
		OOMKilled bool
	}
	Config struct {
		Image  string
		Labels map[string]string
		Env    []string
	}
	HostConfig      struct{ Memory, MemorySwap int64 }
	NetworkSettings struct {
		Networks map[string]struct{ IPAddress string }
		Ports    map[string][]struct{ HostIP, HostPort string }
	}
}

// inspect is nil without an error when there is no such container.
func (e *engine) inspect(ctx context.Context, name string) (*inspected, error) {
	var found inspected
	err := e.call(ctx, http.MethodGet, "/containers/"+name+"/json", nil, &found)
	if missing(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &found, nil
}

func (e *engine) hasImage(ctx context.Context, image string) (bool, error) {
	err := e.call(ctx, http.MethodGet, "/images/"+image+"/json", nil, nil)
	if missing(err) {
		return false, nil
	}
	return err == nil, err
}

func (e *engine) create(ctx context.Context, name string, body any) error {
	return e.call(ctx, http.MethodPost, "/containers/create?name="+name, body, nil)
}

func (e *engine) start(ctx context.Context, name string) error {
	return e.call(ctx, http.MethodPost, "/containers/"+name+"/start", nil, nil)
}

func (e *engine) stop(ctx context.Context, name string) error {
	err := e.call(ctx, http.MethodPost, fmt.Sprintf("/containers/%s/stop?t=%d", name, stopSeconds), nil, nil)
	if missing(err) {
		return nil
	}
	return err
}

func (e *engine) rename(ctx context.Context, name, to string) error {
	return e.call(ctx, http.MethodPost, "/containers/"+name+"/rename?name="+to, nil, nil)
}

// remove removes the container, never its named volumes.
func (e *engine) remove(ctx context.Context, name string) error {
	err := e.call(ctx, http.MethodDelete, "/containers/"+name+"?force=true", nil, nil)
	if missing(err) {
		return nil
	}
	return err
}

// ended waits until the container has ended, and is its exit code.
func (e *engine) ended(ctx context.Context, name string) (int, error) {
	var said struct{ StatusCode int }
	err := e.call(ctx, http.MethodPost, "/containers/"+name+"/wait", nil, &said)
	return said.StatusCode, err
}

// file is one that goes into a container.
type file struct {
	path    string
	content []byte
}

// put writes the files as the user, mode 0600, and makes the folder they are
// in. It works before the start too, and writes into the volumes.
func (e *engine) put(ctx context.Context, name, folder string, uid, gid int, files ...file) error {
	ctx, cancel := context.WithTimeout(ctx, engineLimit)
	defer cancel()
	var out bytes.Buffer
	pack := tar.NewWriter(&out)
	base := path.Base(folder)
	seen := map[string]bool{base: true}
	now := time.Now()
	_ = pack.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: base + "/", Mode: 0o700, Uid: uid, Gid: gid, ModTime: now})
	for _, one := range files {
		full := base + "/" + one.path
		for dir := path.Dir(full); dir != "." && dir != "/" && !seen[dir]; {
			var missing []string
			for cur := dir; cur != "." && cur != "/" && !seen[cur]; cur = path.Dir(cur) {
				missing = append(missing, cur)
			}
			for i := len(missing) - 1; i >= 0; i-- {
				seen[missing[i]] = true
				_ = pack.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: missing[i] + "/", Mode: 0o700, Uid: uid, Gid: gid, ModTime: now})
			}
			break
		}
		_ = pack.WriteHeader(&tar.Header{Name: full, Mode: 0o600, Size: int64(len(one.content)), Uid: uid, Gid: gid, ModTime: now})
		_, _ = pack.Write(one.content)
	}
	if err := pack.Close(); err != nil {
		return errors.New("cannot pack the files")
	}
	response, err := e.send(ctx, http.MethodPut, "/containers/"+name+"/archive?path="+url.QueryEscape(path.Dir(folder)), "application/x-tar", &out)
	if err == nil {
		response.Body.Close()
	}
	return err
}

// exists says whether the file is there.
func (e *engine) exists(ctx context.Context, name, path string) (bool, error) {
	err := e.call(ctx, http.MethodHead, "/containers/"+name+"/archive?path="+url.QueryEscape(path), nil, nil)
	if missing(err) {
		return false, nil
	}
	return err == nil, err
}

// get reads a small file; nil when there is none.
func (e *engine) get(ctx context.Context, name, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, engineLimit)
	defer cancel()
	response, err := e.send(ctx, http.MethodGet, "/containers/"+name+"/archive?path="+url.QueryEscape(path), "", nil)
	if missing(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	unpack := tar.NewReader(response.Body)
	header, err := unpack.Next()
	if err != nil || header.Typeflag != tar.TypeReg || header.Size > mostAnswer {
		return nil, fmt.Errorf("%s in the container is no file that qits can read", path)
	}
	raw, err := io.ReadAll(unpack)
	if err != nil {
		return nil, fmt.Errorf("%s in the container could not be read whole", path)
	}
	return raw, nil
}

// exec runs a command in the running container and waits for it. No argument
// may be a secret.
func (e *engine) exec(ctx context.Context, name, user string, command ...string) error {
	var made struct {
		ID string `json:"Id"`
	}
	if err := e.call(ctx, http.MethodPost, "/containers/"+name+"/exec",
		map[string]any{"User": user, "Cmd": command, "AttachStdout": true, "AttachStderr": true}, &made); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, engineLimit)
	defer cancel()
	response, err := e.send(ctx, http.MethodPost, "/exec/"+made.ID+"/start", "application/json", strings.NewReader(`{"Detach":false,"Tty":false}`))
	if err != nil {
		return err
	}
	said, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10)) // it ends with the command
	response.Body.Close()
	var state struct{ ExitCode int }
	if err := e.call(ctx, http.MethodGet, "/exec/"+made.ID+"/json", nil, &state); err != nil {
		return err
	}
	if state.ExitCode != 0 {
		return fmt.Errorf("exit code %d: %s", state.ExitCode, e.masked(strings.TrimSpace(safetext.Line(unframed(said)))))
	}
	return nil
}

// unframed is the output without the frames that Docker puts around each piece.
func unframed(raw []byte) string {
	var out strings.Builder
	for len(raw) >= 8 {
		n := min(int(binary.BigEndian.Uint32(raw[4:8])), len(raw)-8)
		out.Write(raw[8 : 8+n])
		raw = raw[8+n:]
	}
	return out.String()
}

// size reads a size as Docker writes it: 512m, 4g, 1073741824.
func size(text string) (int64, error) {
	digits := strings.TrimRight(strings.ToLower(strings.TrimSpace(text)), "bkmgti")
	unit, ok := map[string]int64{"": 1, "b": 1, "k": 1 << 10, "m": 1 << 20, "g": 1 << 30, "t": 1 << 40}[strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(text))[len(digits):], "b"), "i")]
	var number float64
	if n, err := fmt.Sscanf(digits, "%g", &number); err != nil || n != 1 || !ok || strings.TrimLeft(digits, "0123456789.") != "" || number <= 0 || number*float64(unit) > 1<<50 {
		return 0, fmt.Errorf("'%s' is no size such as 4g or 512m", safetext.Line(text))
	}
	return int64(number * float64(unit)), nil
}
