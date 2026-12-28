package access

import (
	"fmt"
	"net"
	"testing"
)

func TestWhoListens(t *testing.T) {
	const head = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
	line := func(at, state string, uid int) string {
		return fmt.Sprintf("   0: %s 00000000:0000 %s 00000000:00000000 00:00000000 00000000  %d        0 1 1 0 100 0 0 10 0\n", at, state, uid)
	}
	const mine, any = "0100007F:BAC5", "00000000:BAC5"
	for name, c := range map[string]struct {
		table string
		want  bool
	}{
		"nobody":             {"", false},
		"root":               {line(mine, "0A", 0), true},
		"the person":         {line(any, "0A", 1000), true},
		"the agent":          {line(mine, "0A", 64000), true},
		"another person":     {line(mine, "0A", 1001), false},
		"beside another's":   {line(any, "0A", 1001) + line(mine, "0A", 0), false},
		"another port":       {line("0100007F:BAC6", "0A", 0), false},
		"only a connection":  {line(mine, "01", 0), false},
		"at another address": {line("0200007F:BAC5", "0A", 0), false},
	} {
		if got := ownedWell(head+c.table, net.IPv4(127, 0, 0, 1).To4(), 47813, 1000); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if !Trusted("http://"+ln.Addr().String()) || Trusted("http://127.0.0.1:1") || Trusted("http://192.0.2.1:47813") {
		t.Error("the kernel's own table is read wrongly")
	}
}
