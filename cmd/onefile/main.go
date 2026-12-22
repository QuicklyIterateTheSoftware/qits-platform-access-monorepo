// Command onefile prepares the release's one file (docker/Dockerfile):
//
//	onefile pack <java binary>                       writes internal/java/java.gz and java.sum
//	onefile sbom <java sbom> <go binary> <out>       adds the Go modules to the SBOM
package main

import (
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/java"
)

func main() {
	err := fmt.Errorf("usage: onefile pack <java binary> | onefile sbom <java sbom> <go binary> <out>")
	switch args := os.Args[1:]; {
	case len(args) == 2 && args[0] == "pack":
		err = pack(args[1], "internal/java")
	case len(args) == 4 && args[0] == "sbom":
		err = sbom(args[1], args[2], args[3])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func pack(binary, dir string) error {
	from, err := os.Open(binary)
	if err != nil {
		return err
	}
	defer from.Close()
	info, err := from.Stat()
	if err != nil {
		return err
	}
	sum, err := java.Sum(from, info.Size())
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "java.sum"), []byte(sum), 0o644); err != nil {
		return err
	}
	to, err := os.Create(filepath.Join(dir, "java.gz"))
	if err != nil {
		return err
	}
	defer to.Close()
	packed, err := gzip.NewWriterLevel(to, gzip.BestCompression)
	if err != nil {
		return err
	}
	if _, err := io.Copy(packed, from); err != nil {
		return err
	}
	if err := packed.Close(); err != nil {
		return err
	}
	return to.Close()
}
