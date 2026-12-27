package uibuilder

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

var routesText = index.Command{
	Command: "ui-builder routes",
	Summary: "A frontend repository's frozen routes: the manifest.json of the @routes/<application> site whose newest version was released from the repository. It holds the routes, every freeze (a screenshot's frozen HTML, its route, kind, viewport, color scheme and the provider states it recorded), the freezes by route, and the color schemes and outcomes.",
	Notes: []string{
		"The table shows the site, the version, and one line per freeze; -o json prints the site, the version and the manifest as it was published, but a list that the manifest stores once and names by number is printed in full.",
	},
	Examples: []string{
		"qits ui-builder routes --repository qits-landing-app",
		"qits ui-builder routes --repository qits-landing-app --bundle-version 2026.1113.154308 -o json",
	},
	ExitCodes: []string{
		"Done.",
		"No routes bundle names the repository, the version holds no manifest, or the platform refused or cannot be reached.",
		"Used wrongly (for example no --repository), not signed in, or the session ended.",
	},
	Args: []index.Arg{
		{Key: "repository", Name: "repository", Options: []string{"--repository"}, Type: "string", Required: true, Description: "The frontend repository, by name, such as qits-landing-app."},
		{Key: "bundle-version", Name: "bundle-version", Options: []string{"--bundle-version"}, Type: "string", Label: "version", Description: "Read this version of the bundle instead of its newest: a version the site published, such as 2026.1113.154308."},
	},
}

var freezeText = index.Command{
	Command: "ui-builder freeze",
	Summary: "One screenshot of a frontend's frozen routes: its entry in the manifest.json of the repository's @routes/<application> site (file, name, route, the provider states it recorded, triggers, kind, viewport, color scheme, data marks, connectivity), or with --html its frozen HTML.",
	Notes: []string{
		"Finds the site and reads the manifest as routes does, then, with --html, GET /artifacts/docs/docs/{site}/-/{version}/{file}. The HTML is printed as it was published, so it can go straight to a file; -o has no effect on it.",
		"--screenshot is a freeze's file as routes lists it.",
	},
	Examples: []string{
		"qits ui-builder freeze --repository qits-landing-app --screenshot src/app/routes/work/work.page.browser.spec.ts/board-desktop.html",
		"qits ui-builder freeze --repository qits-landing-app --screenshot src/app/routes/work/work.page.browser.spec.ts/board-desktop.html --html > board.html",
	},
	ExitCodes: []string{
		"Done.",
		"No routes bundle names the repository, its manifest has no such screenshot, or the platform refused or cannot be reached.",
		"Used wrongly (for example no --screenshot), not signed in, or the session ended.",
	},
	Args: []index.Arg{
		{Key: "repository", Name: "repository", Options: []string{"--repository"}, Type: "string", Required: true, Description: "The frontend repository, by name, such as qits-landing-app."},
		{Key: "screenshot", Name: "screenshot", Options: []string{"--screenshot"}, Type: "string", Label: "file", Required: true, Description: "The screenshot: the freeze's file in the manifest."},
		{Key: "html", Name: "html", Options: []string{"--html"}, Type: "boolean", Description: "Print the freeze's frozen HTML instead of its entry."},
		{Key: "bundle-version", Name: "bundle-version", Options: []string{"--bundle-version"}, Type: "string", Label: "version", Description: "Read this version of the bundle instead of its newest: a version the site published, such as 2026.1113.154308."},
	},
}

var goldenMastersText = index.Command{
	Command: "ui-builder golden-masters",
	Summary: "A service's golden masters: the golden-masters/index.json of its @contracts/<application> site (formatVersion, provider, and each provider state with its slug, params and recorded operations). With --state, that state alone; with --state and --operation, the response the state recorded for that operation.",
	Notes: []string{
		"A recorded response is JSON in both forms.",
		"--provider is the application (qits-projects) or the repository (qits-projects-service), as a freeze's records name it.",
		"--state is a state's slug or its name.",
	},
	Examples: []string{
		"qits ui-builder golden-masters --provider qits-projects",
		"qits ui-builder golden-masters --provider qits-projects-service --state a-project-exists",
		"qits ui-builder golden-masters --provider qits-projects --state a-project-exists --operation listProjects",
	},
	ExitCodes: []string{
		"Done.",
		"No contracts bundle for the provider, the index has no such state or the state no such operation, it recorded no response file, or the platform refused or cannot be reached.",
		"Used wrongly (for example --operation without --state), not signed in, or the session ended.",
	},
	Args: []index.Arg{
		{Key: "provider", Name: "provider", Options: []string{"--provider"}, Type: "string", Label: "application", Required: true, Description: "The service: its application, such as qits-projects, or its repository, such as qits-projects-service."},
		{Key: "state", Name: "state", Options: []string{"--state"}, Type: "string", Label: "slug", Description: "Only this provider state: its slug, or its name."},
		{Key: "operation", Name: "operation", Options: []string{"--operation"}, Type: "string", Label: "operationId", Description: "With --state: print the response the state recorded for this operation."},
		{Key: "bundle-version", Name: "bundle-version", Options: []string{"--bundle-version"}, Type: "string", Label: "version", Description: "Read this version of the bundle instead of its newest: a version the site published, such as 2026.1113.154308."},
	},
}

var entitiesText = index.Command{
	Command: "ui-builder entities",
	Summary: "A service's entity map: the entities.json of its @contracts/<application> site (formatVersion, application, and each persisted entity with its table, its marking (domain, technical or projection), the DTOs it is exposed through and the operations that return or take them).",
	Notes: []string{
		"Finds the site as golden-masters does, then reads GET /artifacts/docs/docs/{site}/-/{version}/entities.json. The table shows one line per entity; -o json prints the map as it was published.",
	},
	Examples: []string{
		"qits ui-builder entities --provider qits-projects",
		"qits ui-builder entities --provider qits-projects-service -o json",
	},
	ExitCodes: []string{
		"Done.",
		"No contracts bundle for the provider, its version publishes no entity map, or the platform refused or cannot be reached.",
		"Used wrongly (for example no --provider), not signed in, or the session ended.",
	},
	Args: []index.Arg{
		{Key: "provider", Name: "provider", Options: []string{"--provider"}, Type: "string", Label: "application", Required: true, Description: "The service: its application, such as qits-projects, or its repository, such as qits-projects-service."},
		{Key: "bundle-version", Name: "bundle-version", Options: []string{"--bundle-version"}, Type: "string", Label: "version", Description: "Read this version of the bundle instead of its newest: a version the site published, such as 2026.1113.154308."},
	},
}

// Groups describe the words above the commands.
var Groups = map[string]index.Group{
	"ui-builder": {Summary: "The reads for the project's ui-builder named agent: what the UI builder page shows, read from the same place. routes prints a frontend's frozen routes (its manifest.json), freeze one screenshot's entry in it or its frozen HTML, golden-masters a service's recorded provider states or one recorded response, and entities a service's entity map.", Notes: []string{
		"Everything comes from qits-artifacts' docs store, repository docs, under /artifacts/docs/docs: a frontend's release publishes @routes/<application> and a service's @contracts/<application>. Which site belongs to a repository is read from the git.repository.name its newest version records, as the page does. Without --bundle-version each command reads that newest version.",
		"Reads only. The command sends the caller's own credential, as the UI builder page sends the person's.",
		"A repository, screenshot, provider, state or operation the bundle does not have is exit 1, with one line naming it.",
	}},
}
