package main

import (
	"bytes"
	"debug/buildinfo"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type object = map[string]any

// sbom adds the modules in the Go binary to the Java CLI's CycloneDX
// document, as dependencies of the program it describes. Go writes the
// modules into each binary, so they are the ones it was built from.
func sbom(document, binary, out string) error {
	raw, err := os.ReadFile(document)
	if err != nil {
		return err
	}
	var bom object
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&bom); err != nil {
		return fmt.Errorf("%s: %w", document, err)
	}
	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		return err
	}
	metadata, _ := bom["metadata"].(object)
	program, _ := metadata["component"].(object)
	ref, _ := program["bom-ref"].(string)
	if ref == "" {
		return fmt.Errorf("%s names no program", document)
	}
	components, _ := bom["components"].([]any)
	var refs []any
	add := func(path, version, sum string) error {
		purl := "pkg:golang/" + path + "@" + version + "?type=module"
		component := object{"bom-ref": purl, "type": "library", "name": path, "version": version, "purl": purl}
		if sum != "" {
			hash, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sum, "h1:"))
			if err != nil {
				return fmt.Errorf("the sum of %s: %w", path, err)
			}
			component["hashes"] = []any{object{"alg": "SHA-256", "content": fmt.Sprintf("%x", hash)}}
		}
		components = append(components, component)
		refs = append(refs, purl)
		return nil
	}
	if err := add("std", strings.TrimPrefix(info.GoVersion, "go"), ""); err != nil {
		return err
	}
	for _, module := range info.Deps {
		if module.Replace != nil {
			module = module.Replace
		}
		if err := add(module.Path, module.Version, module.Sum); err != nil {
			return err
		}
	}
	dependencies, _ := bom["dependencies"].([]any)
	found := false
	for _, entry := range dependencies {
		if of, _ := entry.(object); of["ref"] == ref {
			on, _ := of["dependsOn"].([]any)
			of["dependsOn"] = append(on, refs...)
			found = true
		}
	}
	if !found {
		dependencies = append(dependencies, object{"ref": ref, "dependsOn": refs})
	}
	bom["components"], bom["dependencies"] = components, dependencies
	raw, err = json.MarshalIndent(bom, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(out, append(raw, '\n'), 0o644)
}
