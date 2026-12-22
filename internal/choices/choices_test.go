package choices

import (
	"strings"
	"testing"
)

func TestFromTable(t *testing.T) {
	for _, c := range []struct{ table, column, want string }{
		{"NAME\na\nb\na\n-\n", "", "a||a b||b"},
		{"LAST SEEN  ID\nx y        1\n           2\n", "ID", "1|x y|x y        1 2||           2"},
		{"NAME  A   B\na     -   x  y\n", "", "a|x  y|a     -   x  y"},
		{"NAME  ID\na     1\n", "GONE", ""},
		{"Two of two.\nNAME  ID\na     1\n", "ID", "1|a|a     1"},
		{"No projects.\n", "", ""},
		{"", "", ""},
		{"NAME    ID\n日本    1\nü       2\n", "ID", "1|日本|日本    1 2|ü|ü       2"}, // a wide character takes two cells
		{"NAME\na\\u001B[31m\na …\na\u202eb\n�\nok\n", "", "ok||ok"},             // not what the service has
	} {
		var got []string
		for _, choice := range FromTable(c.table, c.column) {
			got = append(got, choice.Value+"|"+choice.About+"|"+choice.Label)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%q: %q", c.table, got)
		}
	}
}
