package tricky

import "testing"

// func TestInComment(t *testing.T) { is not a test }

/* func TestInBlock(t *testing.T) {
} */

type suite struct{}

func (s suite) TestMethod(t *testing.T) {
}

func TestBraces(t *testing.T) {
	raw := `{ } ( ) func TestInRaw(t *testing.T) {`
	r := '{'
	s := "}\"{"
	_, _, _ = raw, r, s
}

func TestTable(t *testing.T) {
	cases := []struct{ name string }{{"one"}, {"two"}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Fatal("no")
		})
	}
}

func TestNested(t *testing.T) {
	t.Run("outer case", func(t *testing.T) {
		t.Run("inner", func(t *testing.T) {
			t.Fail()
		})
	})
	t.Run("twice", func(t *testing.T) {})
	t.Run("twice", func(t *testing.T) {})
}
