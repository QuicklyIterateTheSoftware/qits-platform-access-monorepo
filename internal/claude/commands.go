package claude

import (
	"encoding/json"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// landingURL still works, because it stands in people's Claude settings: a
// hook that is used wrongly would break their sessions.
var landingURL = index.Arg{Key: "landing-url", Options: []string{"--landing-url"}, Type: "string", Hidden: true}

// Commands are those of this package.
var Commands = []handwritten.Command{
	{
		Command: index.Command{
			Command: "agents claude hook work-links",
			Summary: "Claude Code's MessageDisplay hook: shows work ids such as qits-111 in Claude's messages as links to the landing app's work item page. Claude runs it; a person does not.",
			Notes: []string{
				"It reads one batch of the message on stdin and prints the text to show, or nothing when no id was linked. Only the screen changes: the transcript and the model keep the plain id. An id inside a word, a branch (ticket/qits-1152), a longer name (qits-1152-x), a link, inline code or a code block stays as it is. Any error prints nothing and exits 0, so Claude shows the original text.",
				"The project slugs are cached for an hour in $XDG_CACHE_HOME/qits/work-links.json (default ~/.cache/qits/). A stale cache is used as it is while a refresh runs in the background, with this home's credential; until the first one is done only `qits` ids are linked.",
				"The example is the entry in Claude's settings.json (~/.claude/settings.json).",
				"The landing app is the platform's bare domain: on a workstation the session's idp address without `idp.`, elsewhere https://qits.<QITS_DOMAIN>. QITS_LANDING_URL sets it.",
				"QITS_LINK_STYLE=osc8 is the same as --style osc8. QITS_LINK_PROJECTS (comma-separated slugs) replaces the cache.",
			},
			Examples: []string{"{\"hooks\": {\"MessageDisplay\": [{\"hooks\": [{\"type\": \"command\", \"command\": \"qits agents claude hook work-links\", \"timeout\": 5}]}]}}"},
			ExitCodes: []string{
				"Always, also when nothing was printed.",
			},
			Args: []index.Arg{
				{Key: "style", Options: []string{"--style"}, Type: "string", Label: "style", Description: "markdown ([qits-111](url)) or osc8 (a terminal hyperlink). Default: QITS_LINK_STYLE, else markdown."},
				landingURL,
				{Key: "refresh", Options: []string{"--refresh"}, Type: "boolean", Hidden: true},
			},
			NoOutput: true,
		},
		Reads:   true,
		Behaves: "local",
		NoMCP:   "Claude Code runs it on the caller's machine",
		Run:     workLinks,
	},
	{
		Command: index.Command{
			Command: "agents claude statusline work-items",
			Summary: "Claude Code's status line: the work items this session spoke of most recently, newest first, each with its status square and block glyph and linked to the landing app (OSC 8). Claude runs it; a person does not.",
			Notes: []string{
				"It reads Claude's status line JSON on stdin and the end of the transcript it names, where ids count from Claude's text and from tool results, by the same rules as `qits agents claude hook work-links`. Antigravity's status line JSON and transcript work too: a workspace's `agy` runs this command. It prints one line, or nothing when there is no id. The squares are the session names' palette; a red mark in front means blocked, and an interrobang that the item's agent is waiting on a person.",
				"Each id's status is cached for 60 seconds in $XDG_CACHE_HOME/qits/work-states.json (default ~/.cache/qits/). What is cached shows at once, an id with nothing cached shows without a mark, and one background refresh asks the projects service for the stale ids with this home's credential. Any error prints the ids without marks, or nothing; the exit is 0.",
				"In an agent's container of the platform (QITS_TOKEN) it also reports to qits-workspaces, in the background and at most once a minute for each session (a limit of Antigravity that is used up at once), how much of the usage limits of the harness's provider is used and when they reset. Of the JSON it sends only these, the session id and the model. On a person's machine it sends nothing.",
				"The example is the entry in Claude's settings.json (~/.claude/settings.json).",
				"Your own status line script can run it too: pass the JSON it was given on stdin and print the line it prints.",
				"The landing app and the project slugs are found as `qits agents claude hook work-links` finds them, with the same QITS_LANDING_URL and QITS_LINK_PROJECTS.",
			},
			Examples: []string{"\"statusLine\": {\"type\": \"command\", \"command\": \"qits agents claude statusline work-items\", \"refreshInterval\": 30}"},
			ExitCodes: []string{
				"Always, also when nothing was printed.",
			},
			Args: []index.Arg{
				{Key: "limit", Options: []string{"--limit"}, Type: "integer", Label: "n", Default: json.Number("5"), Description: "How many ids to show."},
				landingURL,
				{Key: "refresh", Options: []string{"--refresh"}, Type: "array", Items: "string", Hidden: true},
				{Key: "report-quota", Options: []string{"--report-quota"}, Type: "string", Hidden: true},
			},
			NoOutput: true,
		},
		Reads:   true,
		Behaves: "local",
		NoMCP:   "Claude Code runs it on the caller's machine",
		Run:     workItems,
	},
}

// Groups are the texts of the words above the commands.
var Groups = map[string]index.Group{
	"agents claude":            {Summary: "What Claude Code runs on this machine. A person does not run these."},
	"agents claude hook":       {Summary: "Claude Code's hooks. Each is registered in Claude's settings.json; the help of each shows how."},
	"agents claude statusline": {Summary: "Claude Code's status lines. Each is registered in Claude's settings.json; the help of each shows how."},
}
