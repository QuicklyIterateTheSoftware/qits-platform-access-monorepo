package session

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/idp"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

const (
	// GitAudience is the audience every service takes.
	GitAudience = "qits-platform"
	gitMargin   = 60 * time.Second // a push can take a while
	gitEnded    = "Git sign-in ended — run `qits git-login`."
)

// GitSignIn is one sign-in of `qits git-login`, for one git host.
type GitSignIn struct {
	IdpURL    string `json:"idpUrl"`
	ClientID  string `json:"clientId"`
	GitOrigin string `json:"gitOrigin"`
	// Git's erase takes the access token away.
	AccessToken      string    `json:"accessToken,omitempty"`
	AccessExpiresAt  time.Time `json:"accessExpiresAt,omitzero"`
	RefreshToken     string    `json:"refreshToken"`
	RefreshExpiresAt time.Time `json:"refreshExpiresAt"`
}

// Format leaves the tokens out.
func (g GitSignIn) Format(f fmt.State, _ rune) {
	fmt.Fprintf(f, "GitSignIn[%s until %s]", g.GitOrigin, g.RefreshExpiresAt)
}

func (g GitSignIn) usable(now time.Time) bool {
	return strings.TrimSpace(g.AccessToken) != "" && now.Before(g.AccessExpiresAt.Add(-gitMargin))
}

// GitPath is git.json beside t.json: the sign-ins by git host. Its lock is held
// around every read, refresh and write, for Git may run many helpers at once.
func (s Store) GitPath() string { return filepath.Join(s.Dir, "git.json") }

func (s Store) gitLocked(do func() error) error {
	if err := private.Folder(s.Dir); err != nil {
		return err
	}
	lock, err := private.Acquire(s.GitPath() + ".lock")
	if err != nil {
		return err
	}
	defer lock.Release()
	return do()
}

func (s Store) readGit() (map[string]GitSignIn, error) {
	raw, err := os.ReadFile(s.GitPath())
	if missing(err) {
		return map[string]GitSignIn{}, nil
	}
	if err != nil {
		return nil, err
	}
	var file struct {
		Credentials map[string]*GitSignIn `json:"credentials"`
	}
	if json.Unmarshal(raw, &file) != nil { // its message may quote a token
		return nil, fmt.Errorf("%s is not a valid git sign-in file", s.GitPath())
	}
	all := map[string]GitSignIn{}
	for origin, one := range file.Credentials {
		if one == nil || strings.TrimSpace(one.IdpURL) == "" || strings.TrimSpace(one.RefreshToken) == "" ||
			strings.TrimSpace(one.GitOrigin) == "" || one.RefreshExpiresAt.IsZero() {
			return nil, fmt.Errorf("%s is missing a field", s.GitPath())
		}
		all[origin] = *one
	}
	return all, nil
}

func (s Store) putGit(all map[string]GitSignIn, one GitSignIn) error {
	all[one.GitOrigin] = one
	raw, err := json.MarshalIndent(map[string]any{"credentials": all}, "", "  ")
	if err != nil {
		return err
	}
	return private.Write(s.GitPath(), raw)
}

// SaveGit stores the sign-in and keeps those for other hosts.
func (s Store) SaveGit(one GitSignIn) error {
	return s.gitLocked(func() error {
		all, err := s.readGit()
		if err != nil {
			return err
		}
		return s.putGit(all, one)
	})
}

// DeleteGit removes all Git sign-ins.
func (s Store) DeleteGit() error {
	return s.gitLocked(func() error { return remove(s.GitPath()) })
}

// GitFrom is the sign-in a token of the Git client makes.
func GitFrom(idpURL, client, origin string, token idp.Token) GitSignIn {
	return GitSignIn{IdpURL: idpURL, ClientID: client, GitOrigin: origin, AccessToken: token.Access,
		AccessExpiresAt: token.AccessExpires, RefreshToken: token.Refresh, RefreshExpiresAt: token.RefreshExpires}
}

// GitToken is an access token for the git host, refreshed when it is about to
// expire. Without one it is "": why says the reason, and is "" when nobody
// signed in there. An error is a file that cannot be read or written.
func (s Store) GitToken(ctx context.Context, http *http.Client, now func() time.Time, origin string) (token, why string, err error) {
	all, err := s.readGit()
	if err != nil {
		return "", "", err
	}
	if one, there := all[origin]; !there || one.usable(now()) {
		return one.AccessToken, "", nil
	}
	err = s.gitLocked(func() error {
		// Again: another helper may have refreshed while this one waited.
		all, err := s.readGit()
		one, there := all[origin]
		switch {
		case err != nil || !there:
			return err
		case one.usable(now()):
			token = one.AccessToken
			return nil
		case !now().Before(one.RefreshExpiresAt):
			why = gitEnded + " (it ended " + Local(one.RefreshExpiresAt) + ")"
			return nil
		}
		client := idp.Client{URL: one.IdpURL, ID: one.ClientID, HTTP: http, Now: now}
		if client.ID == "" {
			client.ID = idp.Git
		}
		finish(func() {
			var fresh idp.Token
			fresh, err = client.Refresh(ctx, one.RefreshToken, GitAudience)
			switch {
			case idp.Is(err, idp.InvalidGrant):
				why, err = gitEnded+" ("+err.Error()+")", nil
			case err != nil:
				why, err = "Cannot refresh the Git sign-in: "+err.Error(), nil
			default:
				// Write first: the idp has spent the old refresh token.
				if err = s.putGit(all, GitFrom(one.IdpURL, idp.Git, origin, fresh)); err == nil {
					token = fresh.Access
				}
			}
		})
		return err
	})
	return token, why, err
}

// ForgetGit drops the access token that Git says was refused, and keeps the
// sign-in. A token that is no longer the stored one changes nothing; rejected
// "" is any.
func (s Store) ForgetGit(origin, rejected string) error {
	return s.gitLocked(func() error {
		all, err := s.readGit()
		one, there := all[origin]
		if err != nil || !there || one.AccessToken == "" || rejected != "" && rejected != one.AccessToken {
			return err
		}
		one.AccessToken, one.AccessExpiresAt = "", time.Time{}
		return s.putGit(all, one)
	})
}
