package session

import (
	"context"
	"net/http"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/idp"
)

const (
	// Margin: a token this close to its end may expire on the way.
	Margin      = 30 * time.Second
	notSignedIn = "Not signed in — run `qits login`."
	ended       = "Session ended — run `qits login`."
)

// State is what an attempt to refresh came to.
type State int

const (
	// Refreshed: the idp answered and the new pair is written.
	Refreshed State = iota
	// NotDue: the access token is good, perhaps because somebody else refreshed.
	NotDue
	// None: there is no session file.
	None
	// Unreadable: the file or its lock cannot be read.
	Unreadable
	// Ended: the idp says that the grant is not valid, the session expired, or
	// the new pair could not be written.
	Ended
	// Retry: every other failure. Worth another try until the session ends.
	Retry
)

// Outcome of an attempt. Session is set for Refreshed, NotDue and Retry; Why
// holds no token.
type Outcome struct {
	State   State
	Session *Session
	Why     string
	Seen    Print // of the file, when Ended
	Over    bool  // Ended by its time, which needs no reason
}

// Current is the session with an access token that is still good, refreshed
// first when it is about to expire. http must not follow redirects: the
// refresh token is in the request.
func (s Store) Current(ctx context.Context, http *http.Client, now func() time.Time) (*Session, error) {
	outcome := s.RefreshIfDue(ctx, http, now, Margin)
	switch outcome.State {
	case None:
		return nil, failure.Usagef(notSignedIn)
	case Unreadable:
		return nil, failure.Failedf("%s", outcome.Why)
	case Ended:
		if outcome.Over {
			return nil, failure.Usagef(ended)
		}
		return nil, failure.Usagef("%s (%s)", ended, outcome.Why)
	case Retry:
		return nil, failure.Failedf("Cannot refresh the session: %s", outcome.Why)
	}
	return outcome.Session, nil
}

// look reads the file. Refreshed says that a refresh is due.
func (s Store) look(now time.Time, margin time.Duration) Outcome {
	seen := s.Print()
	read, err := s.Read()
	switch {
	case err != nil:
		return Outcome{State: Unreadable, Why: err.Error()}
	case read == nil:
		return Outcome{State: None}
	case !now.Before(read.RefreshExpiresAt):
		return Outcome{State: Ended, Why: "the session end " + Local(read.RefreshExpiresAt) + " has passed", Seen: seen, Over: true}
	case now.Before(read.AccessExpiresAt.Add(-margin)):
		return Outcome{State: NotDue, Session: read}
	}
	return Outcome{State: Refreshed, Session: read, Seen: seen}
}

// RefreshIfDue refreshes when the access token has less than margin left. It
// is the only place that spends a refresh token: under the lock, after a second
// look at the file, for a spent token that is shown again ends the session.
func (s Store) RefreshIfDue(ctx context.Context, http *http.Client, now func() time.Time, margin time.Duration) Outcome {
	if found := s.look(now(), margin); found.State != Refreshed {
		return found
	}
	lock, err := s.lock()
	if err != nil {
		return Outcome{State: Unreadable, Why: err.Error()}
	}
	defer lock.Release()
	// Again: the daemon or another command may have refreshed meanwhile.
	found := s.look(now(), margin)
	if found.State != Refreshed {
		return found
	}
	finish(func() {
		found = s.refresh(ctx, idp.Client{URL: found.Session.IdpURL, ID: idp.CLI, HTTP: http, Now: now}, found)
	})
	return found
}

func (s Store) refresh(ctx context.Context, client idp.Client, found Outcome) Outcome {
	token, err := client.Refresh(ctx, found.Session.RefreshToken, "")
	switch {
	case idp.Is(err, idp.InvalidGrant):
		return Outcome{State: Ended, Why: err.Error(), Seen: found.Seen}
	case err != nil:
		return Outcome{State: Retry, Session: found.Session, Why: err.Error()}
	}
	next := From(found.Session.IdpURL, token)
	// Write first: the idp has spent the old refresh token.
	if err := s.write(next); err != nil {
		return Outcome{State: Ended, Why: "cannot write the new session: " + err.Error(), Seen: found.Seen}
	}
	return Outcome{State: Refreshed, Session: &next}
}

// From is the session a token of qits-cli makes.
func From(idpURL string, token idp.Token) Session {
	return Session{IdpURL: idpURL, ClientID: idp.CLI, AccessToken: token.Access, AccessExpiresAt: token.AccessExpires,
		RefreshToken: token.Refresh, RefreshExpiresAt: token.RefreshExpires}
}

// Local is how a time is shown in a sentence.
func Local(at time.Time) string { return at.Local().Format("2006-01-02 15:04:05 MST") }
