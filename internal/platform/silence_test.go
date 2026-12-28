package platform

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// read is what Do and its answer give, and how long that took.
func read(p *Platform, r Request) (string, error, time.Duration) {
	begun := time.Now()
	r.App, r.Path = "parts", "/p"
	response, err := p.Do(context.Background(), r)
	if err != nil {
		return "", err, time.Since(begun)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	return string(body), err, time.Since(begun)
}

func send(w http.ResponseWriter, text string) {
	fmt.Fprint(w, text)
	w.(http.Flusher).Flush()
}

// stops sends half an answer and nothing more, and keeps the connection open.
func stops(status int, left *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // else the server does not notice the end of the connection
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(status)
		send(w, `{"message":"half`)
		select {
		case <-r.Context().Done():
			left.Add(1)
		case <-time.After(10 * time.Second): // without the limit the test fails, and ends
		}
	}
}

func TestASilentAnswerIsCutShort(t *testing.T) {
	const post = ". The service had begun to answer with HTTP 201, so the POST may have worked: check before you send it again"
	for name, c := range map[string]struct {
		request Request
		status  int
		body    string
		err     string // the end of it
	}{
		"a read":              {Request{Method: "GET"}, 200, `{"message":"half`, "nothing more came for 100ms"},
		"a write":             {Request{Method: "POST", Body: []byte("{}")}, 201, `{"message":"half`, "nothing more came for 100ms" + post},
		"a longer time":       {Request{Method: "GET", Timeout: 300 * time.Millisecond}, 200, `{"message":"half`, "nothing more came for 300ms"},
		"a refusal":           {Request{Method: "GET"}, 503, "", "/p answered HTTP 503"},
		"a stream is refused": {Request{Method: "GET", Stream: true}, 503, "", "/p answered HTTP 503"},
	} {
		var asked, left atomic.Int32
		answer := stops(c.status, &left)
		env := service(t, "parts", func(w http.ResponseWriter, r *http.Request) { asked.Add(1); answer(w, r) })
		before := runtime.NumGoroutine()
		body, err, took := read(&Platform{Env: env, Silence: 100 * time.Millisecond}, c.request)
		if body != c.body || err == nil || !strings.HasSuffix(err.Error(), c.err) || took > 5*time.Second {
			t.Errorf("%s: %q %v after %s", name, body, err, took)
		}
		// The connection is closed, nothing waits, and nothing is sent again.
		for wait := time.Now(); (left.Load() == 0 || runtime.NumGoroutine() > before) && time.Since(wait) < 5*time.Second; {
			time.Sleep(time.Millisecond)
		}
		if left.Load() != 1 || asked.Load() != 1 || runtime.NumGoroutine() > before {
			t.Errorf("%s: %d requests, %d connections closed, %d goroutines more", name, asked.Load(), left.Load(), runtime.NumGoroutine()-before)
		}
	}
}

func TestAWriteWhoseAnswerIsCutShort(t *testing.T) {
	env := service(t, "parts", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		send(w, "half")
		panic(http.ErrAbortHandler)
	})
	for method, want := range map[string]string{
		"GET": "unexpected EOF",
		"PUT": "unexpected EOF. The service had begun to answer with HTTP 200, so the PUT may have worked: check before you send it again",
	} {
		if _, err, _ := read(&Platform{Env: env}, Request{Method: method}); err == nil || err.Error() != want {
			t.Errorf("%s: %v", method, err)
		}
	}
}

// Each pause is shorter than the limit, and all of them together are longer.
func TestASlowAnswerIsNotCut(t *testing.T) {
	const pieces = 12
	noise := make([]byte, 3000) // cannot be made smaller, so that it arrives in pieces
	random := rand.New(rand.NewSource(1))
	for i := range noise {
		noise[i] = 'a' + byte(random.Intn(26))
	}
	slowly := func(w http.ResponseWriter, raw string) {
		for i := range pieces {
			send(w, raw[len(raw)*i/pieces:len(raw)*(i+1)/pieces])
			time.Sleep(50 * time.Millisecond)
		}
	}
	for name, answer := range map[string]http.HandlerFunc{
		"plain": func(w http.ResponseWriter, _ *http.Request) { slowly(w, string(noise)) },
		// Nothing can be unpacked before all of it is there.
		"compressed": func(w http.ResponseWriter, r *http.Request) {
			if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
				t.Error("it was not asked for compressed")
			}
			var packed strings.Builder
			z := gzip.NewWriter(&packed)
			_, _ = z.Write(noise)
			_ = z.Close()
			w.Header().Set("Content-Encoding", "gzip")
			slowly(w, packed.String())
		},
	} {
		body, err, took := read(&Platform{Env: service(t, "parts", answer), Silence: 300 * time.Millisecond}, Request{Method: "GET"})
		if body != string(noise) || err != nil || took < 500*time.Millisecond {
			t.Errorf("%s: %d bytes, %v after %s", name, len(body), err, took)
		}
	}
}

// What the caller does between two reads is not the service's silence, and a
// long wait for the first byte has the limit it always had.
func TestOnlyTheAnswersSilenceCounts(t *testing.T) {
	const silence = 100 * time.Millisecond
	env := service(t, "parts", func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(3 * silence)
		send(w, "one")
		send(w, "two")
	})
	response, err := (&Platform{Env: env, Silence: silence}).Do(context.Background(), Request{App: "parts", Method: "GET", Path: "/p"})
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	first := make([]byte, 1)
	_, _ = io.ReadFull(response.Body, first)
	time.Sleep(3 * silence)
	if rest, err := io.ReadAll(response.Body); string(first)+string(rest) != "onetwo" || err != nil {
		t.Errorf("%q %v", rest, err)
	}
}

func TestAStreamMayBeSilent(t *testing.T) {
	const silence = 50 * time.Millisecond
	env := service(t, "parts", func(w http.ResponseWriter, _ *http.Request) {
		send(w, "one")
		time.Sleep(6 * silence)
		send(w, "two")
	})
	if body, err, _ := read(&Platform{Env: env, Silence: silence}, Request{Method: "GET", Stream: true}); body != "onetwo" || err != nil {
		t.Errorf("%q %v", body, err)
	}
	if body, err, _ := read(&Platform{Env: env, Silence: silence}, Request{Method: "GET"}); body != "one" || err == nil {
		t.Errorf("no stream: %q %v", body, err)
	}
}

// The limit holds below TLS too.
func TestASilentAnswerOverTLS(t *testing.T) {
	var left atomic.Int32
	server := httptest.NewUnstartedServer(stops(200, &left))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	w := &watch{}
	transport := (&Platform{}).transport(time.Second)
	transport.DialContext = w.dial
	transport.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	response, err := clientOf(transport).Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.ProtoMajor != 1 { // one call each, so nothing is shared
		t.Error(response.Proto)
	}
	w.limit.Store(int64(100 * time.Millisecond))
	body, err := io.ReadAll(&answered{response.Body, w, "GET", 200})
	if string(body) != `{"message":"half` || err == nil || err.Error() != "nothing more came for 100ms" {
		t.Errorf("%q %v", body, err)
	}
}

// Each event stream in this program says that it is one.
func TestEveryStreamSaysSo(t *testing.T) {
	found := 0
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		raw, err := os.ReadFile(path)
		for line := range strings.Lines(string(raw)) {
			if strings.Contains(line, `"Accept": {"text/event-stream"}`) {
				found++
				if !strings.Contains(line, "Stream: true") {
					t.Errorf("%s: %s", path, line)
				}
			}
		}
		return err
	})
	if err != nil || found < 4 {
		t.Error(found, err)
	}
}
