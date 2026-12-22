package platform

import (
	"errors"
	"maps"
	"testing"
)

func TestTheHomeIsAbsoluteOrNone(t *testing.T) {
	listed := func() (string, error) { return "/home/me", nil }
	for name, c := range map[string]struct {
		env, want Env
		listed    func() (string, error)
	}{
		"set":        {Env{"HOME": "/h", "XDG_CACHE_HOME": "/c", "A": "b"}, Env{"HOME": "/h", "XDG_CACHE_HOME": "/c", "A": "b"}, listed},
		"missing":    {Env{}, Env{"HOME": "/home/me"}, listed},
		"empty":      {Env{"HOME": ""}, Env{"HOME": "/home/me"}, listed},
		"relative":   {Env{"HOME": "h", "XDG_CONFIG_HOME": "x", "XDG_CACHE_HOME": ".", "XDG_RUNTIME_DIR": "", "XDG_SESSION_ID": "2"}, Env{"HOME": "/home/me", "XDG_SESSION_ID": "2"}, listed},
		"not listed": {Env{"HOME": "h"}, Env{}, func() (string, error) { return "", errors.New("no such user") }},
		"odd":        {Env{}, Env{}, func() (string, error) { return "relative", nil }},
	} {
		c.env.settle(c.listed)
		if !maps.Equal(c.env, c.want) {
			t.Error(name, c.env)
		}
	}
	t.Setenv("HOME", "")
	if home := ProcessEnv()["HOME"]; home != "" && home[0] != '/' {
		t.Error(home)
	}
}
