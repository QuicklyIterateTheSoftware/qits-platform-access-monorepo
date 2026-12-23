package maintenance

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// Commands are written by hand until the services have what docs/commands.md
// names.
var Commands = []handwritten.Command{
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
	"userflows": {
		Summary: "What a repository's UI sets off on the platform: trace shows, for each UI interaction, the calls it makes, the calls behind them and the domain event names they publish.",
		Notes:   []string{},
	},
}
