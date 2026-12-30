// Command commandindex writes internal/index/commands.json from the live
// services' specs, with the session of `qits login`. Run it in the root:
//
//	go run ./cmd/commandindex
//
// The build and the tests only read the file.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

func main() {
	services := &platform.Platform{Env: platform.ProcessEnv()}
	if err := run(context.Background(), services, "internal/index/commands.json", "docs/commands.md"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run writes nothing unless each service answered.
func run(ctx context.Context, services *platform.Platform, file, list string) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	earlier, err := index.Parse(raw)
	if err != nil {
		fmt.Println("The earlier index is not used:", err)
	}
	documented, err := os.ReadFile(list)
	if err != nil {
		return err
	}
	apps, err := index.Services(ctx, services)
	if err != nil {
		return err
	}
	slices.Sort(apps)
	next := index.Index{Format: index.Format}
	for _, app := range slices.Compact(apps) {
		part, problems, err := index.Fetch(ctx, services, app, "")
		var refused *failure.Error
		if errors.As(err, &refused) && refused.Status == 404 {
			fmt.Printf("%s has no spec\n", app)
			continue
		}
		// Such as the database, which has a name but speaks no HTTP. One that has commands stops the run, else they would be lost.
		if refused != nil && refused.Status == 0 && !slices.ContainsFunc(earlier.Services, func(p index.Part) bool { return p.Service == app }) {
			fmt.Printf("%s had no commands and is left out: %v\n", app, err)
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %w", app, err)
		}
		for _, problem := range problems {
			fmt.Println(problem)
		}
		next.Services = append(next.Services, *part)
	}
	for _, wrong := range index.CheckCompletes(next.Services, commandNames(documented)) {
		fmt.Println(wrong)
	}
	commands, clashes := index.Commands(next.Services, earlier)
	for _, clash := range clashes {
		fmt.Println(clash)
		drop(next.Services, clash)
	}
	// Every part was read now, also one that did not change.
	next.MadeAt = time.Now().UTC().Truncate(time.Second)
	for i := range next.Services {
		next.Services[i].MadeAt = next.MadeAt
	}
	if wrong := index.Check(next); len(wrong) > 0 {
		return errors.New("nothing was written:\n" + strings.Join(wrong, "\n"))
	}
	if canonical(next) != canonical(earlier) {
		if err := os.WriteFile(file, []byte(encode(next)), 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("%d commands of %d services\n", len(commands), len(next.Services))
	return nil
}

func drop(parts []index.Part, clash index.Clash) {
	for i := range parts {
		if parts[i].Service == clash.Refused {
			parts[i].Commands = slices.DeleteFunc(parts[i].Commands, func(c index.Command) bool { return c.Command == clash.Command })
		}
	}
}

// canonical is the index as its file holds it, without the dates.
func canonical(idx index.Index) string {
	idx.MadeAt = time.Time{}
	idx.Services = slices.Clone(idx.Services)
	for i := range idx.Services {
		idx.Services[i].MadeAt = time.Time{}
	}
	return encode(idx)
}

func encode(idx index.Index) string {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", " ")
	if err := encoder.Encode(idx); err != nil {
		panic(err) // the types hold nothing JSON has not
	}
	return out.String()
}

var documentedCommand = regexp.MustCompile("(?m)^\\| `([a-z][a-z0-9 -]*)` \\|")

// commandNames are the commands docs/commands.md lists, the Java CLI's too.
func commandNames(list []byte) []string {
	var names []string
	for _, match := range documentedCommand.FindAllSubmatch(list, -1) {
		names = append(names, string(match[1]))
	}
	return names
}
