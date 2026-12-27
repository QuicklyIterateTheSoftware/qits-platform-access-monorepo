// Package uibuilder is `qits ui-builder`: the published bundles of the docs
// store that the UI builder page shows.
package uibuilder

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Commands are all of this package.
func Commands() []handwritten.Command {
	return []handwritten.Command{
		{Command: routesText, Reads: true, Run: routes},
		{Command: freezeText, Reads: true, Run: freeze},
		{Command: goldenMastersText, Reads: true, Run: goldenMasters},
		{Command: entitiesText, Reads: true, Run: entities},
	}
}

const (
	app  = "registry"
	docs = "/artifacts/docs/docs"
)

// bundle is one published version of a site.
type bundle struct{ site, version string }

func (b bundle) path(file string) string {
	return docs + "/" + escape(b.site) + "/-/" + escape(b.version) + "/" + escape(file)
}

// escape keeps the slashes of a site or a file.
func escape(path string) string {
	parts := strings.Split(path, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

func (b bundle) print(call *handwritten.Call) {
	fmt.Fprintf(call.Out, "SITE     %s\nVERSION  %s\n", safetext.Line(b.site), safetext.Line(b.version))
}

// read reads a file of the bundle. what names it when it is not there.
func (b bundle) read(ctx context.Context, call *handwritten.Call, file, what string) (*answer.Value, error) {
	v, err := answer.Get(ctx, call.Platform, app, b.path(file))
	return v, b.missing(err, file, what)
}

func (b bundle) missing(err error, file, what string) error {
	var refused *failure.Error
	if errors.As(err, &refused) && refused.Status == http.StatusNotFound {
		return failure.Failedf("%s has no %s at version %s (%s, HTTP 404).", b.site, what, b.version, file)
	}
	return err
}

var published = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

// find is the site below the prefix with the wanted name, else the one whose
// newest version was released from the repository of that name. ""  is none.
func find(ctx context.Context, call *handwritten.Call, prefix, wanted string, byName bool) (bundle, error) {
	version := call.Text("bundle-version")
	if version != "" && !published.MatchString(version) {
		return bundle{}, failure.Usagef("--bundle-version is a published version, such as 2026.1113.154308, not %s. Nothing was sent.", version)
	}
	all, err := answer.Get(ctx, call.Platform, app, docs)
	if err != nil {
		return bundle{}, err
	}
	// newest is the version a site calls its latest, else the first it lists.
	newest := func(site *answer.Value) (*answer.Value, error) {
		versions, err := answer.Get(ctx, call.Platform, app, docs+"/"+escape(site.Text("name")))
		list := versions.Items("versions")
		i := slices.IndexFunc(list, func(v *answer.Value) bool { return v.Text("version") == site.Text("latestVersion") })
		if len(list) == 0 {
			return nil, err
		}
		return list[max(i, 0)], err
	}
	var sites []*answer.Value
	for _, site := range all.Items("sites") {
		if strings.HasPrefix(site.Text("name"), prefix) {
			sites = append(sites, site)
		}
	}
	for _, site := range sites {
		if !byName || site.Text("name") != prefix+wanted {
			continue
		}
		if version == "" {
			version = site.Text("latestVersion")
		}
		if version == "" {
			first, err := newest(site)
			if err != nil {
				return bundle{}, err
			}
			version = first.Text("version")
		}
		if version != "" {
			return bundle{prefix + wanted, version}, nil
		}
	}
	for _, site := range sites {
		first, err := newest(site)
		if err != nil {
			return bundle{}, err
		}
		if metadata := first.At("metadata"); metadata.Object() && metadata.Field("git.repository.name").String() == wanted {
			if version == "" {
				version = first.Text("version")
			}
			return bundle{site.Text("name"), version}, nil
		}
	}
	return bundle{}, nil
}

func routesOf(ctx context.Context, call *handwritten.Call) (bundle, *answer.Value, error) {
	repository := call.Text("repository")
	b, err := find(ctx, call, "@routes/", repository, false)
	if err != nil {
		return b, nil, err
	}
	if b.site == "" {
		return b, nil, failure.Failedf("No routes bundle names the repository %s: no @routes/ site's newest version was released from it.", repository)
	}
	manifest, err := b.read(ctx, call, "manifest.json", "manifest.json")
	if err != nil {
		return b, nil, err
	}
	return b, manifest, b.expand(manifest)
}

// expand puts the shared lists back into the freezes. A manifest may store a
// list once, in shared, and name it in a freeze by its number there. The
// freezes then hold the same value, not copies of it.
func (b bundle) expand(manifest *answer.Value) error {
	shared := manifest.At("shared")
	for _, freeze := range manifest.Items("freezes") {
		for _, name := range []string{"records", "triggers", "dataMarks"} {
			number := freeze.Field(name)
			if !number.IsNumber() {
				continue
			}
			lists := shared.Items(name)
			i, err := strconv.Atoi(number.String())
			if err != nil || i < 0 || i >= len(lists) || !lists[i].IsList() {
				return failure.Failedf("The manifest of %s at %s names shared %s list %s, which it does not hold.", b.site, b.version, name, number.String())
			}
			freeze.Set(name, lists[i])
		}
	}
	manifest.Drop("shared")
	return nil
}

func contractsOf(ctx context.Context, call *handwritten.Call) (bundle, error) {
	provider := call.Text("provider")
	b, err := find(ctx, call, "@contracts/", provider, true)
	if err == nil && b.site == "" {
		err = failure.Failedf("No contracts bundle for the provider %[1]s: no @contracts/%[1]s site, and no @contracts/ site's newest version"+
			" was released from a repository of that name.", provider)
	}
	return b, err
}

func column(heading, path string) operation.Column {
	return operation.Column{Heading: heading, Path: path}
}

// count puts the length of a list in its place.
func count(items []*answer.Value, lists ...string) []*answer.Value {
	for _, item := range items {
		for _, list := range lists {
			item.Set(list, len(item.Items(list)))
		}
	}
	return items
}

func routes(ctx context.Context, call *handwritten.Call) error {
	b, manifest, err := routesOf(ctx, call)
	if err != nil {
		return err
	}
	all := answer.Of(map[string]any{})
	all.Set("site", b.site)
	all.Set("version", b.version)
	all.Set("manifest", manifest)
	return call.Print(all, func() {
		b.print(call)
		fmt.Fprintf(call.Out, "ROUTES   %d with freezes\n\n", len(manifest.At("byRoute").Names())+len(manifest.Items("byRoute")))
		operation.Table(call, count(manifest.Items("freezes"), "records"), column("SCREENSHOT", "file"), column("ROUTE", "route"),
			column("KIND", "kind"), column("VIEWPORT", "viewport"), column("SCHEME", "colorScheme"), column("RECORDS", "records"))
	})
}

// inside says whether the file is one of the bundle's own.
func inside(file string) bool {
	return !strings.Contains(file, `\`) && !slices.ContainsFunc(strings.Split(file, "/"), func(part string) bool {
		return part == "" || part == "." || part == ".."
	})
}

func freeze(ctx context.Context, call *handwritten.Call) error {
	b, manifest, err := routesOf(ctx, call)
	if err != nil {
		return err
	}
	file := call.Text("screenshot")
	one := first(manifest.Items("freezes"), file, "file")
	if one == nil {
		return failure.Failedf("The manifest of %s at %s has no screenshot %s.", b.site, b.version, file)
	}
	if call.On("html") {
		if !inside(file) {
			return failure.Failedf("The screenshot %s names a path outside the bundle; it is not read.", file)
		}
		page, _, err := operation.Text(ctx, call, app, b.path(file))
		if err != nil {
			return b.missing(err, file, "frozen HTML for the screenshot")
		}
		return call.WriteText(page)
	}
	return call.Print(one, func() {
		b.print(call)
		fmt.Fprintln(call.Out)
		for _, field := range []string{"file", "name", "route", "kind", "viewport", "colorScheme", "connectivity", "spec", "test", "triggers", "dataMarks"} {
			fmt.Fprintf(call.Out, "%-12s  %s\n", field, operation.Cell(one.At(field)))
		}
		fmt.Fprintln(call.Out)
		operation.Table(call, one.Items("records"), column("PROVIDER", "provider"), column("STATE", "state"), column("OPERATION", "operationId"))
	})
}

// first is the item that has the text in one of the fields.
func first(items []*answer.Value, wanted string, fields ...string) *answer.Value {
	for _, item := range items {
		for _, field := range fields {
			if item.Text(field) == wanted {
				return item
			}
		}
	}
	return nil
}

func goldenMasters(ctx context.Context, call *handwritten.Call) error {
	name, operationID := call.Text("state"), call.Text("operation")
	if operationID != "" && name == "" {
		return failure.Usagef("--operation needs --state: an operation is recorded per provider state.")
	}
	b, err := contractsOf(ctx, call)
	if err != nil {
		return err
	}
	index, err := b.read(ctx, call, "golden-masters/index.json", "golden-masters/index.json")
	if err != nil {
		return err
	}
	if name == "" {
		return call.Print(index, func() {
			b.print(call)
			fmt.Fprintf(call.Out, "PROVIDER %s\n\n", index.Cell("provider"))
			operation.Table(call, count(index.Items("states"), "operations"), column("STATE", "slug"), column("OPERATIONS", "operations"), column("NAME", "name"))
		})
	}
	state := first(index.Items("states"), name, "slug", "name")
	if state == nil {
		return failure.Failedf("The golden masters of %s at %s have no state %s.", b.site, b.version, name)
	}
	if operationID == "" {
		return call.Print(state, func() {
			b.print(call)
			fmt.Fprintf(call.Out, "STATE    %s (%s)\nPARAMS   %s\n\n", state.Cell("slug"), state.Cell("name"), operation.Cell(state.At("params")))
			operation.Table(call, state.Items("operations"), column("OPERATION", "operationId"), column("METHOD", "method"), column("PATH", "path"),
				column("STATUS", "status"), column("FILE", "file"))
		})
	}
	one := first(state.Items("operations"), operationID, "operationId")
	if one == nil {
		return failure.Failedf("The state %s of %s recorded no operation %s.", state.Text("slug"), b.site, operationID)
	}
	file := one.Text("file")
	switch {
	case file == "":
		return failure.Failedf("The state %s recorded no response file for %s: the answer had no body, or bytes the index keeps no file for.",
			state.Text("slug"), operationID)
	case !inside(file):
		return failure.Failedf("The index names the recorded file %s, a path outside its own tree; it is not read.", file)
	}
	recorded, err := b.read(ctx, call, "golden-masters/"+file, "recorded response")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(call.Out, recorded.JSON())
	return err
}

func entities(ctx context.Context, call *handwritten.Call) error {
	b, err := contractsOf(ctx, call)
	if err != nil {
		return err
	}
	all, err := b.read(ctx, call, "entities.json", "entity map (entities.json)")
	if err != nil {
		return err
	}
	return call.Print(all, func() {
		b.print(call)
		fmt.Fprintf(call.Out, "APPLICATION %s\n\n", all.Cell("application"))
		operation.Table(call, count(all.Items("entities"), "dtos", "operations"), column("ENTITY", "entity"), column("TABLE", "table"),
			column("MARKING", "marking"), column("DTOS", "dtos"), column("OPERATIONS", "operations"))
	})
}
