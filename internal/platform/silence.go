package platform

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"
)

// watch is the limit for the silence of one call's connection. It begins
// without one: until the answer begins, the transport has its own limit, and a
// long upload is no silence.
type watch struct{ limit atomic.Int64 }

func (w *watch) dial(ctx context.Context, network, address string) (net.Conn, error) {
	conn, err := dialer.DialContext(ctx, network, address)
	if err != nil {
		return nil, err
	}
	return &watched{conn, w}, nil
}

// watched looks at the bytes of the connection, not at what a reader of the
// answer gets: a compressed answer may arrive for long before it says anything.
// It is only read while somebody waits for the answer, so a reader who takes
// long is no silence either.
type watched struct {
	net.Conn
	*watch
}

func (w *watched) Read(into []byte) (int, error) {
	if limit := w.limit.Load(); limit > 0 {
		if err := w.SetReadDeadline(time.Now().Add(time.Duration(limit))); err != nil {
			return 0, err
		}
	}
	return w.Conn.Read(into)
}

// answered is the body of an answer. It says why the answer stopped.
type answered struct {
	io.ReadCloser
	watch  *watch
	method string
	status int
}

func (a *answered) Read(into []byte) (int, error) {
	n, err := a.ReadCloser.Read(into)
	if err == nil || err == io.EOF {
		return n, err
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		err = fmt.Errorf("nothing more came for %s", time.Duration(a.watch.limit.Load()))
	}
	if a.method != http.MethodGet && a.method != http.MethodHead {
		err = fmt.Errorf("%w. The service had begun to answer with HTTP %d, so the %s may have worked: check before you send it again",
			err, a.status, a.method)
	}
	return n, err
}
