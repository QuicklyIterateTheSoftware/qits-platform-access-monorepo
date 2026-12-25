//go:build javacli

package main

import (
	"os"
	"testing"
)

// The scenes hold for the Java CLI too.
func TestTheReleaseCommandsInJava(t *testing.T) {
	play(t, os.Getenv("QITS_JAVA_CLI"), false)
}
