//go:build withjava

package java

import _ "embed"

// Both files are written by `go run ./cmd/onefile pack <the Java binary>`.

//go:embed java.gz
var packed string

//go:embed java.sum
var sum string
