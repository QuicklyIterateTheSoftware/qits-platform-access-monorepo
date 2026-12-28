package program

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// The terminal sends Ctrl-C to a group of processes.
func TestApart(t *testing.T) {
	for _, apart := range []bool{false, true} {
		ran, err := Run(t.Context(), Command{Args: []string{"sh", "-c", "read -r line < /proc/$$/stat; echo $line"}, Env: map[string]string{"PATH": os.Getenv("PATH")}, Apart: apart})
		_, rest, _ := strings.Cut(ran.Out, ") ")
		fields := strings.Fields(rest) // state, parent, group
		if err != nil || len(fields) < 3 {
			t.Fatal(err, ran)
		}
		if same := fields[2] == strconv.Itoa(syscall.Getpgrp()); same == apart {
			t.Errorf("apart %v: group %s", apart, fields[2])
		}
	}
}
