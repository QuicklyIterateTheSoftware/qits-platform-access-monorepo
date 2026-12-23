package platform

import (
	"fmt"
	"os"
	"slices"
	"testing"
)

func TestCacheFolders(t *testing.T) {
	home, open := t.TempDir(), t.TempDir()
	os.Chmod(home, 0o755)
	os.Chmod(open, 0o777)
	t.Setenv("TMPDIR", "/t")
	temporary, below := fmt.Sprintf("/t/qits-%d-x", os.Geteuid()), "/.cache/qits/x"
	for _, c := range []struct {
		env  Env
		want []string
	}{
		{Env{}, []string{temporary}},
		{Env{"HOME": home}, []string{home + below, temporary}},
		{Env{"HOME": home, "XDG_CACHE_HOME": "c"}, []string{home + below, temporary}},
		{Env{"HOME": home, "XDG_CACHE_HOME": "/c"}, []string{"/c/qits/x", temporary}},
		{Env{"HOME": home, "QITS_TOKEN": "t"}, []string{temporary}},
		{Env{"HOME": home, "QITS_PLATFORM": "true"}, []string{temporary}},
		{Env{"HOME": open}, []string{temporary}},
		{Env{"HOME": home, "XDG_CACHE_HOME": "/c", "QITS_TOKEN": "t"}, []string{temporary, "/c/qits/x"}},
	} {
		if got := c.env.CacheFolders("x"); !slices.Equal(got, c.want) {
			t.Errorf("%v: %q", c.env, got)
		}
	}
}
