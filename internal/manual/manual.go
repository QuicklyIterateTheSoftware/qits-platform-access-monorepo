// Package manual is `qits help skill` and `qits help guide`.
package manual

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Skill is `qits help skill`. commands is read when it runs.
func Skill(commands func() (*catalog.Command, error)) handwritten.Command {
	return handwritten.Command{
		Command: index.Command{
			Command:   "help skill",
			Summary:   "Print the help of every command as a SKILL.md for an agent: the platform rules, and each command with its options, examples and exit codes.",
			Examples:  []string{"mkdir -p ~/.claude/skills/qits && qits help skill > ~/.claude/skills/qits/SKILL.md"},
			ExitCodes: []string{"Printed."},
			NoOutput:  true,
			Hidden:    true,
		},
		NoMCP: "it repeats the help of the tools",
		Reads: true,
		Run: func(_ context.Context, call *handwritten.Call) error {
			root, err := commands()
			if err != nil {
				return failure.Failedf("%v", err)
			}
			_, err = io.WriteString(call.Out, catalog.Skill(root))
			return err
		},
	}
}

const (
	workstation = "workstation"
	adhoc       = "adhoc"
)

// variantEnv names the variant where the token does not tell it: the platform sets it for an ad-hoc agent.
const variantEnv = "QITS_GUIDE_VARIANT"

var variants = []string{workstation, "agent", "project-agent", "desk", "refinement", adhoc}

// shipped is what `qits help guide --for workstation` printed when this
// version was made. Somebody who is not signed in yet reads it to sign in.
//
//go:embed workstation.md
var shipped string

// Guide is `qits help guide`.
var Guide = handwritten.Command{
	Command: index.Command{
		Command: "help guide",
		Summary: "Print the platform's development guide: how to develop on the qits platform, as markdown.",
		Notes: []string{
			"The platform serves it, so it is always the current text. Without --for it prints the variant for where it runs: on a workstation signed in with `qits login`, the workstation guide (sign-in, Git, registries, builds, releases); inside the platform (QITS_TOKEN, or in-platform mode), the brief of the agent, project agent, desk or refinement room the token belongs to, with the development flow.",
			"Not signed in, or without a network, it prints the workstation guide that this qits was built with, and says so on stderr.",
			"When the service sends a guide-hash, the output leads with a `guide-hash: <hash>` line before the markdown; an older service that sends none prints the markdown alone. --hash-only prints just that line, to check cheaply whether the guide changed.",
			"Variants: workstation, agent, project-agent, desk, refinement, adhoc. --for picks one, to read what another holder reads. project-agent is a project's long-running agent (qits-2520). adhoc is an agent of `qits agents adhoc`; QITS_GUIDE_VARIANT, which the platform sets for it, picks it there.",
			"Reads GET /projects/api/guide (with ?for=<variant>), and GET /projects/api/guide/variants for --list.",
			"--hash-only prints `guide-hash: <hash>` alone and nothing else; it fails when the service sends no hash. --list and --hash-only do not mix.",
		},
		Examples: []string{"qits help guide", "qits help guide --list", "qits help guide --for agent", "qits help guide --for project-agent", "qits help guide --hash-only"},
		ExitCodes: []string{
			"Done.",
			"The platform refused, or (with --hash-only) the service sends no guide-hash.",
			"Used wrongly (for example an unknown --for, or --list with --hash-only), or not signed in and there is no copy of what was asked for.",
		},
		NoOutput: true,
		Hidden:   true,
		Args: []index.Arg{
			{Key: "for", Options: []string{"--for"}, Type: "string", Label: "variant",
				Description: "The variant to print: workstation, agent, project-agent, desk, refinement or adhoc. Default: the one for where this runs."},
			{Key: "list", Options: []string{"--list"}, Type: "boolean", Description: "List the variants instead."},
			{Key: "hash-only", Options: []string{"--hash-only"}, Type: "boolean",
				Description: "Print only the guide-hash line (`guide-hash: <hash>`), not the guide: compare it with the hash you last read and re-read the guide only when it differs."},
		},
	},
	Reads: true,
	Run:   guide,
}

func guide(ctx context.Context, call *handwritten.Call) error {
	variant, named := call.Line.Values["for"].(string)
	hashOnly := call.On("hash-only")
	if call.On("list") {
		switch {
		case named:
			return failure.Usagef("Give --list or --for, not both.")
		case hashOnly:
			return failure.Usagef("Give --list or --hash-only, not both.")
		}
		return list(ctx, call)
	}
	path := "/projects/api/guide"
	if named {
		given := variant
		if variant = strings.ToLower(strings.TrimSpace(variant)); !slices.Contains(variants, variant) {
			return failure.Usagef("--for must be one of %s, not '%s'.", strings.Join(variants, ", "), given)
		}
	} else if set := call.Platform.Env[variantEnv]; slices.Contains(variants, set) {
		variant = set
	} else if call.Platform.Env.Mode() == platform.Workstation {
		variant = workstation
	}
	if variant != "" { // else the service knows it from the token
		path += "?for=" + variant
	}
	var answer struct{ Hash, Markdown string }
	err := read(ctx, call, path, &answer)
	var refused *failure.Error
	switch {
	case err != nil && variant == workstation && !hashOnly && errors.As(err, &refused) && refused.Status == 0:
		fmt.Fprintf(call.Err, "%s\nThis is the guide that this qits was built with. The platform may have a newer one.\n", refused.Message)
		_, err = io.WriteString(call.Out, shipped)
		return err
	case err != nil:
		return err
	case hashOnly && strings.TrimSpace(answer.Hash) == "":
		return failure.Failedf("The service sends no guide-hash: it predates qits-1734.")
	}
	text := ""
	if strings.TrimSpace(answer.Hash) != "" {
		text = "guide-hash: " + answer.Hash + "\n"
	}
	if !hashOnly {
		text += strings.TrimSuffix(answer.Markdown, "\n") + "\n"
	}
	return call.WriteText(text)
}

func list(ctx context.Context, call *handwritten.Call) error {
	var answer struct {
		Variants []struct{ Name, Description string }
	}
	if err := read(ctx, call, "/projects/api/guide/variants", &answer); err != nil {
		return err
	}
	width := len("VARIANT")
	for _, v := range answer.Variants {
		width = max(width, len(v.Name))
	}
	fmt.Fprintf(call.Out, "%-*s  %s\n", width, "VARIANT", "WHAT IT IS FOR")
	for _, v := range answer.Variants {
		fmt.Fprintf(call.Out, "%-*s  %s\n", width, safetext.Line(v.Name), safetext.Line(v.Description))
	}
	return nil
}

func read(ctx context.Context, call *handwritten.Call, path string, answer any) error {
	response, err := call.Platform.Do(ctx, platform.Request{App: "projects", Method: http.MethodGet, Path: path})
	if err != nil {
		return err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return failure.Failedf("The answer of %s ended early: %v", response.Request.URL, err)
	}
	if json.Unmarshal(raw, answer) != nil {
		return failure.Failedf("GET %s answered with a body that is not JSON.", response.Request.URL)
	}
	return nil
}
