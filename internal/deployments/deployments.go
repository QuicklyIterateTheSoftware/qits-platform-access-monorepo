// Package deployments has the commands of `qits deployments` that
// qits-deployments' spec cannot state yet, and `qits egress grants`, which it
// answers too.
package deployments

import (
	"context"
	"fmt"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const app = "deployments"

// Commands are all of this package.
func Commands() []handwritten.Command {
	set := command(settingsSetText, nil, nil)
	set.Run = setSetting
	return []handwritten.Command{
		set,
		command(settingsPreviewText, func(_ context.Context, call *handwritten.Call) error {
			if call.On("include-extras") {
				call.Line.Values["include-extras"] = "include"
			} else {
				delete(call.Line.Values, "include-extras")
			}
			return nil
		}, preview),
		command(rollbackText, nil, func(call *handwritten.Call, v *answer.Value) {
			fmt.Fprintf(call.Out, "Rolling %s in %s back from %s to %s (queued; replaces deployment %s)\n", v.Cell("applicationName"),
				v.Cell("environmentId"), v.Cell("fromVersion"), v.Cell("toVersion"), v.Cell("deploymentId"))
		}),
		command(redeployText, byName, func(call *handwritten.Call, v *answer.Value) {
			fmt.Fprintf(call.Out, "Redeploying %s@%s in %s (queued as deployment %s)\n", v.Cell("applicationName"), v.Cell("version"),
				where(call, v), v.Cell("deploymentId"))
		}),
		command(retireText, byName, func(call *handwritten.Call, v *answer.Value) {
			fmt.Fprintf(call.Out, "Retiring %s in %s (queued; removes service %s, was %s)\n", v.Cell("applicationName"), where(call, v),
				v.Cell("serviceName"), v.Cell("previousStatus"))
		}),
		command(decommissionText, byName, func(call *handwritten.Call, v *answer.Value) {
			fmt.Fprintf(call.Out, "Decommissioned %s in %s (was %s)\n", v.Cell("applicationName"), where(call, v), v.Cell("previousStatus"))
			if len(v.Items("removedArtifacts")) == 0 {
				fmt.Fprintln(call.Out, "No published artifact was left to delete.")
				return
			}
			fmt.Fprintln(call.Out, "Deleted for good:")
			operation.Table(call, v.Items("removedArtifacts"), operation.Column{Heading: "TYPE", Path: "type"},
				operation.Column{Heading: "REPOSITORY", Path: "repository"}, operation.Column{Heading: "NAME", Path: "name"},
				operation.Column{Heading: "VERSIONS", Path: "versions"})
		}),
		command(decommissionsText, byName, decommissions),
		command(grantsListText, principal, grants),
	}
}

func command(text index.Command, before operation.Before, show operation.Show) handwritten.Command {
	return operation.Command(app, text, before, show)
}

// setSetting stores a value from stdin. Neither the value nor what the
// service says of it is printed: the output lands in transcripts.
func setSetting(ctx context.Context, call *handwritten.Call) error {
	v, err := operation.Ask(ctx, call, app)
	if err != nil {
		return err
	}
	if v.At("value") != nil {
		v.Set("value", nil)
	}
	return call.Print(v, func() {
		call.Table([]string{"APPLICATION", "ENVIRONMENT", "KEY", "VALUE", "UPDATED BY"},
			[][]string{{v.Cell("application"), v.Cell("environment"), v.Cell("key"), mask, v.Cell("updatedBy")}})
	})
}

const mask = "********"

// shown is a value of the preview, never a secret one.
func shown(of *answer.Value, path string) string {
	if of.True("secret") || of.At(path).Null() {
		return mask
	}
	return safetext.Line(of.Text(path))
}

func preview(call *handwritten.Call, v *answer.Value) {
	for _, part := range []struct{ sign, name string }{{"+", "added"}, {"-", "removed"}} {
		for _, one := range v.Items(part.name) {
			fmt.Fprintf(call.Out, "%s %s=%s\n", part.sign, one.Cell("key"), shown(one, "value"))
		}
	}
	for _, one := range v.Items("changed") {
		fmt.Fprintf(call.Out, "~ %s %s -> %s\n", one.Cell("key"), shown(one, "from"), shown(one, "to"))
	}
	for _, one := range v.Items("kept") {
		fmt.Fprintf(call.Out, "= %s=%s\n", one.Cell("key"), shown(one, "value"))
	}
	fmt.Fprintf(call.Out, "%d unchanged.\n", v.Int("unchanged"))
	if len(v.Items("added"))+len(v.Items("removed"))+len(v.Items("changed")) > 0 {
		fmt.Fprintf(call.Out, "Apply it now with: qits deployments redeploy --application %s --environment %s\n", v.Cell("application"), v.Cell("environment"))
	}
}

// byName puts the id <environmentId>:<name> in the place of the name.
func byName(ctx context.Context, call *handwritten.Call) error {
	name, environment := call.Text("application"), call.Text("environment")
	if environment == "" {
		if strings.Contains(name, ":") {
			return nil
		}
		return failure.Usagef("Name the environment: --environment <environment>, or give the id <environmentId>:<name> as --application.")
	}
	all, err := answer.Get(ctx, call.Platform, app, "/deployments/api/applications")
	if err != nil {
		return err
	}
	for _, one := range all.Items("applications") {
		if one.Text("name") == name && one.Text("environmentName") == environment && one.Text("id") != "" {
			call.Line.Values["application"] = one.Text("id")
			return nil
		}
	}
	return failure.Failedf("qits-deployments lists no application %s in %s.", name, environment)
}

// where is the environment by the name that was given, else its id.
func where(call *handwritten.Call, v *answer.Value) string {
	if name := call.Text("environment"); name != "" {
		return safetext.Line(name)
	}
	return v.Cell("environmentId")
}

func decommissions(call *handwritten.Call, v *answer.Value) {
	var rows [][]string
	for _, run := range v.Items("decommissions") {
		actor, removed := run.Cell("actor"), "nothing left"
		if actor == "-" {
			actor = "an operator"
		}
		var all []string
		for _, one := range run.Items("removed") {
			all = append(all, one.Cell("type")+" "+one.Cell("name")+" "+operation.Cell(one.At("versions")))
		}
		switch {
		case !run.At("removed").IsList():
			removed = "failed: " + run.Cell("failureDetail")
		case len(all) > 0:
			removed = strings.Join(all, "; ")
		}
		rows = append(rows, []string{run.Cell("decommissionedAt"), actor, run.Cell("purgeOutcome"), operation.Cell(run.At("repositories")), removed})
	}
	call.Table([]string{"WHEN", "ACTOR", "OUTCOME", "REPOSITORIES", "REMOVED"}, rows)
}

// principal makes one filter of the two options.
func principal(_ context.Context, call *handwritten.Call) error {
	name := call.Text("application")
	if name == "" {
		return nil
	}
	if call.Text("principal") != "" {
		return failure.Usagef("--principal and --application cannot both be given.")
	}
	call.Line.Values["principal"] = "application:" + name
	return nil
}

func grants(call *handwritten.Call, v *answer.Value) {
	of := func(one *answer.Value) string {
		if one.Text("principal") == "" {
			return "application:" + one.Text("application")
		}
		return one.Text("principal")
	}
	var routes, refused [][]string
	for _, r := range v.Items("routes") {
		if wanted := call.Text("principal"); wanted == "" || of(r) == wanted {
			routes = append(routes, []string{answer.Line(of(r)), r.Cell("name"), r.Cell("target"), r.Cell("secret"), r.Cell("inject"),
				operation.Cell(r.At("methods")), r.Cell("deployedVersion")})
		}
	}
	for _, r := range v.Items("refused") {
		refused = append(refused, []string{answer.Line(of(r)), r.Cell("deployedVersion"), r.Cell("reason")})
	}
	call.Table([]string{"PRINCIPAL", "ROUTE", "TARGET", "SECRET", "INJECT", "METHODS", "VERSION"}, routes)
	if len(refused) > 0 {
		fmt.Fprintln(call.Out, "\nRefused:")
		call.Table([]string{"PRINCIPAL", "VERSION", "REASON"}, refused)
	}
}
