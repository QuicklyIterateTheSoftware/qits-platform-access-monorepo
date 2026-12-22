package maintenance

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
)

// Commands are written by hand until the services have what docs/commands.md
// names.
var Commands = []handwritten.Command{
	{
		Command: index.Command{
			Command: "maintenance sbom reread",
			Summary: "Queue a fresh read of one released version's SBOM.",
			Notes: []string{
				"The read happens asynchronously: this only queues it and prints the job's id. Run `qits maintenance sbom versions` again, once it has had time to run, to see the result.",
			},
			Examples: []string{
				"qits maintenance sbom reread --ecosystem maven --name eu.wohlben.qits:qits-eventstream --version 2026.811.1",
			},
			Args: []index.Arg{
				{Key: "ecosystem", Options: []string{"--ecosystem"}, Type: "string", Label: "maven|npm|docker|daemon", Required: true, Offers: []string{"maven", "npm", "docker", "daemon"},
					Description: "The package ecosystem."},
				{Key: "name", Options: []string{"--name"}, Type: "string", Label: "name", Required: true,
					Description: "The artifact's name, as the ecosystem spells it (eu.wohlben.qits:qits-eventstream)."},
				{Key: "version", Options: []string{"--version"}, Type: "string", Label: "version", Required: true,
					Description: "The released version to read again."},
				resolve.Optional(resolve.ProjectArg),
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Run: sbomReread,
	},
	{
		Command: index.Command{
			Command: "maintenance artifacts",
			Summary: "List the released artifacts: every package, image and daemon the platform's repositories publish, at its newest released version, with the repository that releases it, when, how far its SBOM got, how many repositories pin it and how many of those are behind.",
			Notes: []string{
				"GET /maintenance/api/artifacts (HTTP 200, a list of {ecosystem, name, repository, version, latest, occurredAt, sbomStatus, dependentCount, behindCount}). With --repository the table keeps that repository's artifacts only; -o json is the whole answer. `qits maintenance sbom versions` lists one artifact's older versions.",
				"SBOM is PENDING, INGESTED, MISSING or FAILED.",
				"Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk, qits:system or qits:agent.",
			},
			Examples: []string{
				"qits maintenance artifacts",
				"qits maintenance artifacts --repository qits-eventstream-javalib",
				"qits maintenance artifacts -o json",
			},
			Args: []index.Arg{
				resolve.Optional(resolve.ProjectArg),
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Reads: true,
		Run:   artifacts,
	},
	{
		Command: index.Command{
			Command: "maintenance adoption latest",
			Summary: "List each library's newest release and how far it got: how many of the repositories downstream of it adopted it, of how many there are.",
			Notes: []string{
				"GET /maintenance/api/adoption/latest (HTTP 200, {repositories:[{repository, catalogId, version, adopted, adopters}]}). --project narrows it to that project's libraries; -o json is the whole answer.",
				"A library no repository consumes is not listed.",
				"`qits maintenance adoption release <repository> <version>` shows who has not adopted it yet.",
				"Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk, qits:system or qits:agent.",
			},
			Examples: []string{
				"qits maintenance adoption latest",
				"qits maintenance adoption latest --project qits",
				"qits maintenance adoption latest -o json",
			},
			Args: []index.Arg{
				resolve.Optional(resolve.ProjectArg),
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Reads: true,
		Run:   adoptionLatest,
	},
	{
		Command: index.Command{
			Command: "userflows trace",
			Summary: "A trace is what one UI interaction of a repository sets off on the platform, as an indented tree: each call the interaction makes, the calls the provider makes in turn to answer it, and each domain event the provider publishes, with the calls that react to it. The calls and the reactions come from the consumer pacts deployed now, where each interaction names what triggered it (a UI interaction, a door being answered, an event); the event names come from each provider's golden masters, which record what every door publishes while it answers.",
			Notes: []string{
				"A line is METHOD PROVIDER OPERATION. `calls` marks a call the provider above makes, `publishes` an event it publishes, and `->` a call that reacts to that event, with the reacting repository in brackets.",
				"`events not recorded`: the provider's golden masters do not record what it publishes, so the trace cannot say whether it publishes anything.",
				"`(cycle)`: the call or event is already on the path above and is not followed again.",
				"`via <repository>`: a library makes the call on the service's behalf.",
				"`unresolved: <reason>`: a pact or golden master could not be read and the trace stops there. Reasons that belong to no single call are listed after the trees.",
				"Without --interaction every UI interaction of the repository is traced. A repository the platform does not know has none.",
			},
			Examples: []string{
				"qits userflows trace --consumer qits-landing-app --interaction transition-work-status",
				"qits userflows trace --consumer qits-landing-app -o json",
			},
			Args: []index.Arg{
				{Key: "consumer", Options: []string{"--consumer"}, Type: "string", Label: "repository", Required: true,
					Description: "The repository whose UI interactions are traced, by name: qits-landing-app."},
				{Key: "interaction", Options: []string{"--interaction"}, Type: "string", Label: "slug",
					Description: "One UI interaction, by its slug: transition-work-status. Without it, all of them."},
			},
		},
		Reads: true,
		Run:   trace,
	},
}

// Groups are the texts of the words above the commands.
var Groups = map[string]index.Group{
	"maintenance": {
		Summary: "Jobs of qits-maintenance: bumps lists every owed version bump and where it stands, sbom lists an artifact's released versions and their SBOM ingestion, artifacts lists every released artifact at its newest version, and adoption shows how far the libraries' releases got adopted.",
		Notes: []string{
			"--project, --repository and --output may come before or after the command.",
		},
	},
	"maintenance sbom": {
		Summary: "One artifact's released versions and whether qits-maintenance has read each one's SBOM. `versions` lists them; `reread` queues a fresh read of one.",
	},
	"maintenance adoption": {
		Summary: "How far the libraries' releases got adopted. `latest` lists each library's newest release and how many downstream repositories adopted it; `release` follows one release through every downstream repository.",
	},
	"userflows": {
		Summary: "What a repository's UI sets off on the platform: trace shows, for each UI interaction, the calls it makes, the calls behind them and the domain event names they publish.",
		Notes:   []string{},
	},
}
