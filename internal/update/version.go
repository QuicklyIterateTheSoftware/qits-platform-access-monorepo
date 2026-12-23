package update

import (
	"cmp"
	"regexp"
	"strings"
)

var release = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)

// isRelease: 2026.919.40352. A build that has no such version never updates.
func isRelease(version string) bool { return len(version) <= 64 && release.MatchString(version) }

// newer compares part by part as numbers; a missing part is 0. It is false
// when one of the two is no release.
func newer(a, b string) bool {
	if !isRelease(a) || !isRelease(b) {
		return false
	}
	for a != "" || b != "" {
		var x, y string
		x, a, _ = strings.Cut(a, ".")
		y, b, _ = strings.Cut(b, ".")
		x, y = strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
		if order := cmp.Or(cmp.Compare(len(x), len(y)), strings.Compare(x, y)); order != 0 {
			return order > 0
		}
	}
	return false
}
