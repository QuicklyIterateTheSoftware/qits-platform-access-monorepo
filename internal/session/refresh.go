package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

const (
	clientID = "qits-cli"
	// margin: a token this close to its end may expire on the way.
	margin      = 30 * time.Second
	idpTimeout  = 20 * time.Second
	notSignedIn = "Not signed in — run `qits login`."
	ended       = "Session ended — run `qits login`."
)

// Current is the session with an access token that is still good, refreshed
// first when it is about to expire. http must not follow redirects: the
// refresh token is in the request.
func (s Store) Current(ctx context.Context, http *http.Client, now func() time.Time) (*Session, error) {
	read, err := s.usable(now())
	if err != nil || now().Before(read.AccessExpiresAt.Add(-margin)) {
		return read, err
	}
	lock, err := s.lock()
	if err != nil {
		return nil, failure.Failedf("%v", err)
	}
	defer lock.Release()
	// Read again: the daemon or another command may have refreshed meanwhile.
	// A spent refresh token that is shown again ends the whole session.
	read, err = s.usable(now())
	if err != nil || now().Before(read.AccessExpiresAt.Add(-margin)) {
		return read, err
	}
	next, err := refresh(ctx, http, *read, now)
	if err != nil {
		return nil, err
	}
	// Write first: the idp has spent the old refresh token.
	if err := s.write(next); err != nil {
		return nil, failure.Usagef("%s (cannot write the new session: %v)", ended, err)
	}
	return &next, nil
}

// usable is the session as the file has it, when it has not ended.
func (s Store) usable(now time.Time) (*Session, error) {
	read, err := s.Read()
	switch {
	case err != nil:
		return nil, failure.Failedf("%v", err)
	case read == nil:
		return nil, failure.Usagef(notSignedIn)
	case !now.Before(read.RefreshExpiresAt):
		return nil, failure.Usagef(ended)
	}
	return read, nil
}

// refresh spends the refresh token at the idp. Its messages hold no token.
func refresh(ctx context.Context, client *http.Client, old Session, now func() time.Time) (Session, error) {
	// Never cut short: an answer nobody reads holds the only good refresh token.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), idpTimeout)
	defer cancel()
	address := strings.TrimRight(strings.TrimSpace(old.IdpURL), "/") + "/token"
	unreachable := func(why string) error { return failure.Failedf("Cannot refresh the session: %s", why) }
	over := func(why string) error { return failure.Usagef("%s (%s)", ended, why) }

	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {clientID}, "refresh_token": {old.RefreshToken}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(form.Encode()))
	if err != nil {
		return old, over("the idp address in the session is not usable")
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		var wrapped *url.Error
		if errors.As(err, &wrapped) {
			err = wrapped.Err
		}
		return old, unreachable(fmt.Sprintf("cannot reach %s: %v", address, err))
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return old, unreachable(fmt.Sprintf("cannot read the answer of %s", address))
	}
	if response.StatusCode >= 500 {
		return old, unreachable(fmt.Sprintf("%s answered HTTP %d", address, response.StatusCode))
	}
	var answer struct {
		AccessToken      string `json:"access_token"`
		ExpiresIn        *int64 `json:"expires_in"`
		RefreshToken     string `json:"refresh_token"`
		RefreshExpiresIn *int64 `json:"refresh_expires_in"`
		Error            string `json:"error"`
		Description      string `json:"error_description"`
	}
	valid := json.Unmarshal(body, &answer) == nil
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		why := fmt.Sprintf("the idp refused the request (HTTP %d", response.StatusCode)
		if answer.Error != "" {
			why += ", " + answer.Error
		}
		if answer.Description != "" {
			why += ": " + answer.Description
		}
		return old, over(why + ")")
	}
	if !valid {
		return old, over("the idp's token answer is not valid JSON")
	}
	if answer.AccessToken == "" || answer.RefreshToken == "" || answer.ExpiresIn == nil || answer.RefreshExpiresIn == nil {
		return old, over("the idp's token answer is missing a field")
	}
	// Rounded down, so the file never claims more time than the idp gave.
	at := now().UTC().Truncate(time.Second)
	return Session{
		IdpURL: old.IdpURL, ClientID: clientID,
		AccessToken: answer.AccessToken, AccessExpiresAt: at.Add(time.Duration(*answer.ExpiresIn) * time.Second),
		RefreshToken: answer.RefreshToken, RefreshExpiresAt: at.Add(time.Duration(*answer.RefreshExpiresIn) * time.Second),
	}, nil
}
