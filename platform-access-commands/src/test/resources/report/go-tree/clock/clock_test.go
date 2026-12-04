package clock

import "testing"

func TestTick(t *testing.T) {
	var m map[string]int
	m["x"] = Tick(1)
}
