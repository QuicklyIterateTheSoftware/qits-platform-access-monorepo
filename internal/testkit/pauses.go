package testkit

import (
	"fmt"
	"net/http"
	"time"
)

// Pauses answers with the pieces, and says nothing for the time after each.
func Pauses(wait time.Duration, kind string, pieces ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", kind)
		for _, piece := range pieces {
			fmt.Fprint(w, piece)
			w.(http.Flusher).Flush()
			time.Sleep(wait)
		}
	}
}
