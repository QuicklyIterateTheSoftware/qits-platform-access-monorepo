package work

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

var entity = index.Arg{Key: "entity", Options: []string{"--entity"}, Type: "string", Label: "entity", Required: true, Completes: "work list", Within: "--project",
	Description: "The work entity: its id or its qualified id (qits-100), passed to the service as it is."}

// Commands are those of this package.
var Commands = []handwritten.Command{
	{
		Command: index.Command{
			Command: "work list",
			Summary: "A project's work items, every archetype, in the service's order: id (qualified), archetype, status, title and when it last changed. BLOCKED appears when a ticket is: yes for an explicit block, waiting when the only reason is an agent session sitting idle, and - when it is not blocked. NEEDS appears when some item needs another item that is not at its status yet, naming each as <id>@<status> (qits-1897@VERIFIED), and - for an item whose needs are all met. TAGS appears when some item carries one, as its display text (RESERVED_FOR_HUMAN shows as reserved for human), and - for an item with none. ASSIGNEE appears when some item has one, and - for an item with none. A DROPPED item shows its outcome beside the status: DROPPED (DUPLICATE).",
			Notes: []string{
				"Each filter narrows the list; without one it shows everything.",
				"A project's long-running agent finds its work with --unassigned --by-priority (what it could take next, in the backlog order) and --assigned-to-me (what it holds). Both may leave out --project: --assigned-to-me always, --unassigned when GET /workspaces/api/agents/me knows the caller; the project is then the agent's own.",
				"--archetype, --status and --outcome are case-insensitive. --parent lists the children of one item. --tag takes the tag's display form (reserved-for-human) or its enum name (RESERVED_FOR_HUMAN), either case.",
				"--assigned-to-me asks GET /workspaces/api/agents/me for the agent's name and project, then lists the items assigned to that name that are not at an end. It is for a project's long-running agent; any other caller gets exit 2.",
				"--assigned-to-me, --assignee and --unassigned exclude each other.",
			},
			Examples: []string{"qits work list --project qits", "qits work list --project qits --archetype epic --status REFINED", "qits work list --project qits --parent qits-120 -o json", "qits work list --project qits --status DROPPED --outcome duplicate", "qits work list --project qits --tag reserved-for-human", "qits work list --project qits --assignee developer", "qits work list --unassigned --by-priority --limit 10", "qits work list --assigned-to-me"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (for example an unknown archetype or status, HTTP 400, or a project it does not know, HTTP 404), or cannot be reached.",
				"Used wrongly (for example no --project, two filters that exclude each other, a --limit outside 1..200, or --assigned-to-me for a caller that is no project's long-running agent), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Completes: "projects list", Needed: true, Description: "The project: its id or its slug. Required, except with --assigned-to-me, and with --unassigned for a project's long-running agent: then the agent's own project."},
				{Key: "archetype", Options: []string{"--archetype"}, Type: "string", Label: "archetype", Offers: []string{"EPIC", "TICKET", "FEATURE", "TASK", "ISSUE"}, Description: "Only items of this archetype: EPIC, TICKET, FEATURE, TASK or ISSUE."},
				{Key: "status", Options: []string{"--status"}, Type: "string", Label: "status", Offers: []string{"REPORTED", "REFINED", "READY_FOR_DEV", "IMPLEMENTING", "IMPLEMENTED", "VERIFYING", "VERIFIED", "DONE", "DROPPED", "OPEN", "RESOLVED", "OBSOLETE"}, Description: "Only items in this status, such as REFINED or OPEN."},
				{Key: "parent", Options: []string{"--parent"}, Type: "string", Label: "entity", Completes: "work list", Within: "--project", Description: "Only the children of this item: its id or its qualified id."},
				{Key: "outcome", Options: []string{"--outcome"}, Type: "string", Label: "outcome", Enum: outcomes, Description: "Only DROPPED items dropped with this outcome: DUPLICATE, RESOLVED_ELSEWHERE, SUPERSEDED, OBSOLETE, INVALID or WONT_DO."},
				{Key: "tag", Options: []string{"--tag"}, Type: "string", Label: "tag", Offers: []string{"reserved-for-human"}, Description: "Only items carrying this tag: reserved-for-human (RESERVED_FOR_HUMAN)."},
				{Key: "assignee", Options: []string{"--assignee"}, Type: "string", Label: "text", Description: "Only items assigned to this name, such as a project's long-running agent's (developer). Not with --unassigned or --assigned-to-me."},
				{Key: "unassigned", Options: []string{"--unassigned"}, Type: "boolean", Description: "Only work you could take: an unassigned epic or ticket in a status an agent can move, not blocked, not reserved for a human, every need met."},
				{Key: "by-priority", Options: []string{"--by-priority"}, Type: "boolean", Description: "The backlog order: bugs first, then priority (highest first), then oldest."},
				{Key: "limit", Options: []string{"--limit"}, Type: "integer", Label: "n", Minimum: number(1), Maximum: number(200), Description: "At most this many items, 1 to 200."},
				{Key: "assigned-to-me", Options: []string{"--assigned-to-me"}, Type: "boolean", Description: "Only the items you hold: assigned to your name and not yet at an end. For a project's long-running agent: the name and the default project come from GET /workspaces/api/agents/me. Not with --assignee or --unassigned."},
			},
		},
		Reads: true,
		Run:   list,
	},
	{
		Command: index.Command{
			Command: "work details",
			Summary: "One work item: its fields, its description, its comment thread, its children, and what it closes: the items naming it as their supersededBy (dropped as its duplicate, resolved by it, or superseded by it). A DROPPED item shows its outcome beside the status, and its supersededBy as duplicate of, resolved by or superseded by. needs names, one a line, each item it needs that is not at its status yet, with where that item stands now (qits-1897 at VERIFIED (now REFINED)), and needs met the ones that are.",
			Notes: []string{
				"-o json prints one object: the item as the service answers it, its comments, its children and supersedes, the items it closes. Control characters are written as escapes.",
			},
			Examples: []string{"qits work --entity qits-100 details", "qits work details --entity 45a14f8e-f550-45bb-a117-6b34d8c472e3 -o json"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (for example an item it does not know, HTTP 404), or cannot be reached.",
				"Used wrongly (for example no --entity), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				entity,
			},
		},
		Reads: true,
		Run:   details,
	},
	{
		Command: index.Command{
			Command: "work create",
			Summary: "File a new work item of an archetype.",
			Notes: []string{
				"Reads the payload, a JSON object, on stdin, sets its \"archetype\" from --archetype, and sends it to POST /projects/api/work. A root item names its \"project\" (id or slug), a child its \"parent\" (qualified id or id). The item starts REPORTED if its archetype has a lifecycle, and an issue OPEN. The command prints the new item, its qualified id first.",
				"With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage and the payload's JSON schema, served by the service at GET /projects/api/work/archetypes/{archetype}/schemas/create, and exits with 0.",
				"The first one prints the schema: nothing is sent.",
				"An issue takes qits:desk or qits:desk-admin; everyone else, qits:admin included, is answered HTTP 403. Its description holds at most 280 characters (HTTP 400). It may name one related item in \"relatedTo\" (qualified id or id).",
			},
			Examples: []string{"qits work create --archetype ticket </dev/null", "echo '{\"project\":\"qits\",\"title\":\"The log view stops at 64 KiB\",\"ticketType\":\"BUG\",\"impetus\":\"A long run's log is cut.\"}' | qits work create --archetype ticket", "jq -n --rawfile d plan.md '{parent:\"qits-120\",title:\"Retry\",description:$d}' | qits work create --archetype feature -o json", "echo '{\"project\":\"qits\",\"title\":\"CI retry refused\",\"description\":\"qits-ci refuses the retry. A person must lift the lease.\"}' | qits work create --archetype issue"},
			ExitCodes: []string{
				"The item is filed, or nothing was put in and the schema is printed.",
				"The platform refused (for example a payload it does not take, HTTP 400, your roles or another project, HTTP 403, or an archetype it does not know, HTTP 404), or cannot be reached.",
				"Used wrongly (for example no --archetype, or a payload that is not a JSON object), not signed in, or the session ended.",
			},
			Stdin: "body", BodyType: "application/json",
			Args: []index.Arg{
				{Key: "archetype", Options: []string{"--archetype"}, Type: "string", Label: "archetype", Required: true, Offers: []string{"EPIC", "TICKET", "FEATURE", "TASK", "ISSUE"}, Description: "The new item's archetype (required): EPIC, TICKET, FEATURE, TASK or ISSUE. Case-insensitive."},
			},
		},
		Run: create,
	},
	{
		Command: index.Command{
			Command: "work update",
			Summary: "Edit a work item's fields.",
			Notes: []string{
				"Reads a JSON merge patch on stdin and sends it unchanged to PATCH /projects/api/work/{entity} as application/merge-patch+json: a property left out stays as it is, null clears it. Status and archetype are not edited here; see status and transition.",
				"With nothing on stdin (a terminal, or empty) it sends nothing, looks the item up for its archetype, prints this usage and the patch's JSON schema for that archetype, served by the service at GET /projects/api/work/archetypes/{archetype}/schemas/update, and exits with 0.",
				"needs is the whole list: it replaces what the item needed, and [] or null clears it.",
			},
			Examples: []string{"qits work --entity qits-100 update </dev/null", "echo '{\"title\":\"The log view stops at 64 KiB\"}' | qits work --entity qits-100 update", "echo '{\"assignee\":null}' | qits work update --entity qits-100 -o json", "echo '{\"needs\":[{\"item\":\"qits-90\",\"status\":\"VERIFIED\"}]}' | qits work --entity qits-100 update"},
			ExitCodes: []string{
				"The item is edited, or nothing was put in and the schema is printed.",
				"The platform refused (for example a patch it does not take, HTTP 400, your roles or another project, HTTP 403, or an item it does not know, HTTP 404), or cannot be reached.",
				"Used wrongly (for example no --entity, or a patch that is not a JSON object), not signed in, or the session ended.",
			},
			Stdin: "body", BodyType: "application/json",
			Args: []index.Arg{
				entity,
			},
		},
		Run: update,
	},
	{
		Command: index.Command{
			Command: "work transition",
			Summary: "Reshape a work item into another archetype (a ticket into an epic, a feature into a task, ...), keeping its id, its number and its thread.",
			Notes: []string{
				"The door is full-state: what the request leaves out is cleared. So the command starts from the item as it stands (title, description, status, outcome, ticketType, impetus, assignee, supersededBy, repositoryId, implementingAt, implementedAt, and membership {parent, position} if it has a parent), merges the JSON object on stdin over it as a merge patch (null clears), sets \"archetype\", and drops every property the target archetype's schema has no slot for, naming them on stderr. It sends the result to POST /projects/api/work/transition, keyed by --entity as it was given.",
				"With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage and the target's JSON schema, served at GET /projects/api/work/archetypes/{archetype}/schemas/transition, names the required properties the item does not carry yet and the ones that would be dropped, and exits with 0.",
				"With --map it restates several items at once: the payload is the whole request, {\"<entity>\": <full state>, ...}, sent unchanged. Each key is a qualified id or an id, and each state names its \"archetype\" and every property the item is to keep, because a property left out is cleared. The service judges the map as one post-state and writes all of it or nothing, so a move with no legal order (a feature becomes an epic while its tasks become features under it) is one call. Nothing is created or deleted: every id must already exist. A status change to or from READY_FOR_DEV, or into started work or REFINED, is refused here; use status. --map takes no --entity and no --archetype.",
				"{} carries the item over as it stands. membership.parent and supersededBy take a qualified id or an id. needs is no part of this door, as tags are not: write it with update, as in echo '{\"needs\":[{\"item\":\"qits-90\",\"status\":\"VERIFIED\"}]}' | qits work --entity qits-100 update.",
				"--map with nothing on stdin prints the request's schema from the service's OpenAPI document.",
			},
			Examples: []string{"qits work --entity qits-100 transition --archetype epic </dev/null", "echo '{}' | qits work --entity qits-100 transition --archetype epic", "echo '{\"membership\":{\"parent\":\"qits-120\"}}' | qits work --entity qits-100 transition --archetype feature", "jq -n '{\"qits-101\":{archetype:\"EPIC\",title:\"Export\",status:\"REPORTED\"},\"qits-102\":{archetype:\"FEATURE\",title:\"CSV\",status:\"REPORTED\",membership:{parent:\"qits-101\"}}}' | qits work transition --map"},
			ExitCodes: []string{
				"The items are reshaped, or nothing was put in and the schema is printed.",
				"The platform refused (for example a state it does not take, HTTP 400, your roles or another project, HTTP 403, an item or archetype it does not know, HTTP 404, or a conflict, HTTP 409), or cannot be reached.",
				"Used wrongly (for example no --entity or --archetype, --map with either, or a payload that is not a JSON object), not signed in, or the session ended.",
			},
			Stdin: "body", BodyType: "application/json",
			Args: []index.Arg{
				{Key: "archetype", Options: []string{"--archetype"}, Type: "string", Label: "archetype", Offers: []string{"EPIC", "TICKET", "FEATURE", "TASK", "ISSUE"}, Description: "The archetype to turn the item into (required without --map): EPIC, TICKET, FEATURE or TASK. Case-insensitive."},
				{Key: "map", Options: []string{"--map"}, Type: "boolean", Description: "Send the payload as it is: a map of entity to full state, for several items at once."},
				optional(entity),
			},
		},
		Run: transition,
	},
	{
		Command: index.Command{
			Command: "work status",
			Summary: "Move a work item along its lifecycle: REPORTED, REFINED, READY_FOR_DEV, IMPLEMENTING, IMPLEMENTED, VERIFYING, VERIFIED, DONE, or DROPPED. Epics, tickets, features and tasks walk it by hand. A SKIP transition lets READY_FOR_DEV move straight to IMPLEMENTED, bypassing IMPLEMENTING, and IMPLEMENTED move straight to VERIFIED, bypassing VERIFYING. IMPLEMENTING only moves forward or drops; it never moves back. REFINED to READY_FOR_DEV needs a person - a person's own `qits` CLI sign-in, or the browser; an agent credential is refused.",
			Notes: []string{
				"Reads {\"target\":\"<STATUS>\"} on stdin and sends it unchanged to POST /projects/api/work/{entity}/status. The service refuses a move its lifecycle does not allow (HTTP 409).",
				"A move into DROPPED says why in \"outcome\": DUPLICATE (another item asks for the same thing), RESOLVED_ELSEWHERE (another item's change already resolved it), SUPERSEDED (a successor replaced it), OBSOLETE (the subject went away by itself), INVALID (it never was a problem) or WONT_DO (a decision was taken not to do it; scratch and probe items too). The first three name that other item in \"supersededBy\" (qualified id or id); the last three take none; any other move takes neither. Each breach is HTTP 400. Do not drop an item merely because it is hard or stale: block it instead. DROPPED moves back only to REPORTED, which clears both.",
				"With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage and the payload's schema, whose target enum is the moves open from the item's current status as the service's archetype registry (GET /projects/api/work/archetypes) states them, and exits with 0.",
				"An issue has its own lifecycle: OPEN, then RESOLVED or OBSOLETE, and both are final. A person (qits:admin, signed in) moves it to RESOLVED with the answer in an optional \"reason\"; the delivery desk does too, with a one-line \"reason\" saying why: answered, or made redundant by other work (HTTP 400 without one). Anyone else gets HTTP 403. The delivery desk or a person moves it to OBSOLETE, with a one-line \"reason\" (HTTP 400 without one). The reason lands on its thread. An issue is never dispatched and is not reshaped by transition.",
				"An epic or a feature whose children are all DONE or DROPPED can be closed straight to DONE by a person or the delivery desk (a CLOSE move).",
				"An epic's status move takes qits:admin; an agent is answered HTTP 403.",
				"REFINED to READY_FOR_DEV takes a person signed in with their own `qits` CLI or the browser; an agent credential is refused (HTTP 409, or HTTP 403 for an epic).",
			},
			Examples: []string{"qits work --entity qits-100 status </dev/null", "echo '{\"target\":\"REFINED\"}' | qits work --entity qits-100 status", "echo '{\"target\":\"DROPPED\",\"outcome\":\"DUPLICATE\",\"supersededBy\":\"qits-90\"}' | qits work --entity qits-100 status", "echo '{\"target\":\"DROPPED\",\"outcome\":\"OBSOLETE\"}' | qits work --entity qits-100 status", "echo '{\"target\":\"RESOLVED\",\"reason\":\"Lease lifted.\"}' | qits work --entity qits-100 status", "echo '{\"target\":\"OBSOLETE\",\"reason\":\"The lease ended.\"}' | qits work --entity qits-100 status"},
			ExitCodes: []string{
				"The item moved, or nothing was put in and the legal targets are printed.",
				"The platform refused (for example a drop without its outcome or reference, HTTP 400, a move the lifecycle does not allow, HTTP 409, your roles or another project, HTTP 403, or an item it does not know, HTTP 404), or cannot be reached.",
				"Used wrongly (for example no --entity, an item on a service whose registry has not yet given its archetype a lifecycle, or a payload that is not a JSON object), not signed in, or the session ended.",
			},
			Stdin: "body", BodyType: "application/json",
			Args: []index.Arg{
				entity,
			},
		},
		Run: status,
	},
	{
		Command: index.Command{
			Command: "work dossier put",
			Summary: "Add a page to an epic's or a ticket's dossier, or rewrite one.",
			Notes: []string{
				"Without --page it adds a page at the end: the payload is {\"title\":\"...\",\"body\":\"...\"}, sent to POST /projects/api/work/{entity}/dossier. The slug is made from the title and never changes.",
				"With --page it rewrites that page: the payload is {\"title\"?:\"...\",\"body\"?:\"...\",\"version\":<n>}, sent to PUT /projects/api/work/{entity}/dossier/{page}. A property left out keeps its value. version is the one get gave you; when somebody wrote to the page after you read it, the service refuses (HTTP 409). Read the page again, fold your change into it and write again; never write without a version.",
				"The body is Markdown. Write what changes and how it works: paths, names, commands, exact values. To show a sketch or a design on an epic's page, get its Markdown line from inline; never write a figure URL by hand. A ticket's dossier has no figures.",
			},
			Examples: []string{"jq -n --rawfile b plan.md '{title:\"Data flow\", body:$b}' | qits work --entity qits-100 dossier put", "jq -n --rawfile b plan.md '{body:$b, version:3}' | qits work --entity qits-100 dossier put --page data-flow", "qits work --entity qits-100 dossier put --page data-flow </dev/null"},
			ExitCodes: []string{
				"The page is written, or nothing was put in and the schema is printed.",
				"The platform refused (for example a blank title or no version, HTTP 400, another project, HTTP 403, no such item or page, HTTP 404, or a stale version or an epic past REPORTED, HTTP 409), or cannot be reached.",
				"Used wrongly (for example no --entity, or a payload that is not a JSON object), not signed in, or the session ended.",
			},
			Stdin: "body", BodyType: "application/json",
			Args: []index.Arg{
				{Key: "page", Options: []string{"--page"}, Type: "string", Label: "page", Completes: "work dossier list", Description: "The page to rewrite: its slug or its id. Leave it out to add a page."},
				entity,
			},
		},
		Run: putPage,
	},
	{
		Command: index.Command{
			Command: "work refinement open",
			Summary: "Open an epic's or a ticket's refinement room and bring its container up, as the Refine button does. An item that already has a room gets that room back, and its container is brought up again: a stopped one is woken, a running one is left running.",
			Notes: []string{
				"Sends POST /projects/api/work/{entity}/refinement, then POST /projects/api/refinements/{id}/ensure-container with the room's id. The container comes up in the background; the technical process it prints narrates that. Shows the room's id, its item, its label and its status, which is PROVISIONING while the container comes up.",
			},
			Examples: []string{"qits work --entity qits-100 refinement open", "qits work --entity qits-100 refinement open -o json"},
			ExitCodes: []string{
				"The room is open and its container is coming up.",
				"The platform refused (for example your roles, HTTP 403, an item it does not know, HTTP 404, an item that cannot be refined now, such as one not at REPORTED, a feature or a task, HTTP 409, or a branch the git host would not cut, HTTP 502), or the platform cannot be reached.",
				"Used wrongly (for example no --entity), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				entity,
			},
		},
		Run: openRoom,
	},
	{
		Command: index.Command{
			Command: "work refinement discard",
			Summary: "Discard an epic's or a ticket's refinement room. This deletes the room's container, its refining/<slug> branch, and its designs, prompt draft and prompt images with it; none of it can be brought back. The work item itself is untouched, and a later open starts a fresh room.",
			Notes: []string{
				"Reads GET /projects/api/work/{entity}/refinement for the room, then sends POST /projects/api/refinements/{id}/discard.",
			},
			Examples: []string{"qits work --entity qits-100 refinement discard", "qits work --entity qits-100 refinement discard -o json"},
			ExitCodes: []string{
				"The room is discarded.",
				"The platform refused (for example your roles, HTTP 403, or an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.",
				"Used wrongly (for example no --entity), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				entity,
			},
		},
		Run: discardRoom,
	},
	{
		Command: index.Command{
			Command: "work refinement start",
			Summary: "Start the agent session in an epic's or a ticket's refinement room, as the room's Start button does. A session that already runs is kept.",
			Notes: []string{
				"Sends POST /projects/api/refinements/{id}/ensure. Shows the room with its status and its desk status.",
			},
			Examples: []string{"qits work --entity qits-100 refinement start", "qits work --entity qits-100 refinement start -o json"},
			ExitCodes: []string{
				"The session is starting or runs.",
				"The platform refused (for example your roles, HTTP 403, or an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.",
				"Used wrongly (for example no --entity), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				entity,
			},
		},
		Run: session("ensure"),
	},
	{
		Command: index.Command{
			Command: "work refinement stop",
			Summary: "Stop the agent session in an epic's or a ticket's refinement room, as the room's Stop button does. The room, its branch and its designs stay.",
			Notes: []string{
				"Sends POST /projects/api/refinements/{id}/stop. Shows the room with its status and its desk status.",
			},
			Examples: []string{"qits work --entity qits-100 refinement stop"},
			ExitCodes: []string{
				"The session is stopped.",
				"The platform refused (for example your roles, HTTP 403, or an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.",
				"Used wrongly (for example no --entity), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				entity,
			},
		},
		Run: session("stop"),
	},
	{
		Command: index.Command{
			Command: "work refinement prompt show",
			Summary: "Show the room's unsent prompt: its version, when it changed, and its content, the editor's document as JSON text.",
			Notes: []string{
				"Sends GET /projects/api/refinements/{id}/prompt-draft.",
			},
			Examples: []string{"qits work --entity qits-100 refinement prompt show", "qits work --entity qits-100 refinement prompt show -o json"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (for example an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.",
				"Used wrongly (for example no --entity), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				entity,
			},
		},
		Reads: true,
		Run:   read("/prompt-draft", showPrompt),
	},
	{
		Command: index.Command{
			Command: "work refinement prompt save",
			Summary: "Save the room's unsent prompt.",
			Notes: []string{
				"Reads the payload, {\"content\":\"...\"} with the editor's document as JSON text, on stdin and sends it unchanged to PUT /projects/api/refinements/{id}/prompt-draft.",
			},
			Examples: []string{"echo '{\"content\":\"{\\\"type\\\":\\\"doc\\\",\\\"content\\\":[]}\"}' | qits work --entity qits-100 refinement prompt save", "qits work --entity qits-100 refinement prompt save </dev/null"},
			ExitCodes: []string{
				"The prompt is saved, or nothing was put in and the schema is printed.",
				"The platform refused (for example a payload it does not take, HTTP 400, your roles, HTTP 403, or an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.",
				"Used wrongly (for example no --entity, or a payload that is not a JSON object), not signed in, or the session ended.",
			},
			Stdin: "body", BodyType: "application/json",
			Args: []index.Arg{
				entity,
			},
		},
		Run: savePrompt,
	},
	{
		Command: index.Command{
			Command: "work refinement prompt discard",
			Summary: "Discard the room's unsent prompt.",
			Notes: []string{
				"Sends DELETE /projects/api/refinements/{id}/prompt-draft.",
			},
			Examples: []string{"qits work --entity qits-100 refinement prompt discard"},
			ExitCodes: []string{
				"The prompt is gone.",
				"The platform refused (for example your roles, HTTP 403, or an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.",
				"Used wrongly (for example no --entity), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				entity,
			},
		},
		Run: discardPrompt,
	},
	{
		Command: index.Command{
			Command: "work refinement images list",
			Summary: "List the room's prompt images: id, label, source (PASTE or SKETCH), type, whether the prompt uses it, and when it was added. -o json carries each image's bytes as base64.",
			Notes: []string{
				"Sends GET /projects/api/refinements/{id}/prompt-attachments.",
			},
			Examples: []string{"qits work --entity qits-100 refinement images list", "qits work --entity qits-100 refinement images list -o json"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (for example an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.",
				"Used wrongly (for example no --entity), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				entity,
			},
		},
		Reads: true,
		Run:   read("/prompt-attachments", showImages),
	},
	{
		Command: index.Command{
			Command: "work refinement images add",
			Summary: "Add an image to the room's prompt.",
			Notes: []string{
				"Reads the payload, {\"label\":\"...\",\"source\":\"PASTE\",\"dataBase64\":\"...\"}, on stdin and sends it unchanged to POST /projects/api/refinements/{id}/prompt-attachments. source is PASTE or SKETCH; dataBase64 is the image's bytes.",
			},
			Examples: []string{"jq -n --arg d \"$(base64 -w0 shot.png)\" '{label:\"Screenshot\", source:\"PASTE\", dataBase64:$d}' | qits work --entity qits-100 refinement images add", "qits work --entity qits-100 refinement images add </dev/null"},
			ExitCodes: []string{
				"The image is added, or nothing was put in and the schema is printed.",
				"The platform refused (for example a payload it does not take, HTTP 400, your roles, HTTP 403, or an item or room it does not know, HTTP 404), the item has no room, or the platform cannot be reached.",
				"Used wrongly (for example no --entity, or a payload that is not a JSON object), not signed in, or the session ended.",
			},
			Stdin: "body", BodyType: "application/json",
			Args: []index.Arg{
				entity,
			},
		},
		Run: addImage,
	},
	{
		Command: index.Command{
			Command: "work refinement images replace",
			Summary: "Replace one image of the room's prompt, as a sketch's Save does.",
			Notes: []string{
				"Reads the payload, {\"label\":\"...\",\"source\":\"SKETCH\",\"dataBase64\":\"...\"}, on stdin and sends it unchanged to PUT /projects/api/refinements/{id}/prompt-attachments/{attachmentId}.",
			},
			Examples: []string{"jq -n --arg d \"$(base64 -w0 flow.png)\" '{label:\"Data flow\", source:\"SKETCH\", dataBase64:$d}' | qits work --entity qits-100 refinement images replace --image 3f0c...", "qits work --entity qits-100 refinement images replace </dev/null"},
			ExitCodes: []string{
				"The image is replaced, or nothing was put in and the schema is printed.",
				"The platform refused (for example a payload it does not take, HTTP 400, your roles, HTTP 403, or no such item, room or image, HTTP 404), the item has no room, or the platform cannot be reached.",
				"Used wrongly (for example no --entity or --image, or a payload that is not a JSON object), not signed in, or the session ended.",
			},
			Stdin: "body", BodyType: "application/json",
			Args: []index.Arg{
				{Key: "image", Options: []string{"--image"}, Type: "string", Label: "image", Required: true, Completes: "work refinement images list", Description: "The image to replace (required unless nothing is put in): its id."},
				entity,
			},
		},
		Run: replaceImage,
	},
	{
		Command: index.Command{
			Command: "work refinement images delete",
			Summary: "Delete one image of the room's prompt.",
			Notes: []string{
				"Sends DELETE /projects/api/refinements/{id}/prompt-attachments/{attachmentId}.",
			},
			Examples: []string{"qits work --entity qits-100 refinement images delete --image 3f0c..."},
			ExitCodes: []string{
				"The image is gone.",
				"The platform refused (for example your roles, HTTP 403, or no such item, room or image, HTTP 404), the item has no room, or the platform cannot be reached.",
				"Used wrongly (for example no --entity or --image), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "image", Options: []string{"--image"}, Type: "string", Label: "image", Required: true, Completes: "work refinement images list", Description: "The image to delete (required): its id."},
				entity,
			},
		},
		Run: deleteImage,
	},
	{
		Command: index.Command{
			Command: "work design list",
			Summary: "List the designs of an epic's or a ticket's refinement, oldest first, without their documents: id, title, version, size, whether a dossier page shows it, and when it changed.",
			Notes: []string{
				"Reads GET /projects/api/work/{entity}/refinement for the refinement, then GET /projects/api/refinements/{id}/designs. Read a design with get before you rewrite it.",
			},
			Examples: []string{"qits work --entity qits-100 design list", "qits work --entity qits-100 design list -o json"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (for example an item it does not know, HTTP 404), the item has no open refinement, or the platform cannot be reached.",
				"Used wrongly (for example no --entity), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				entity,
			},
		},
		Reads: true,
		Run:   read("/designs", showDesigns),
	},
	{
		Command: index.Command{
			Command: "work design get",
			Summary: "Read one design in full: its title, its version and the whole HTML document, styles inline and no scripts. Send the same shape back when you rewrite it, with this version.",
			Notes: []string{
				"Reads GET /projects/api/work/{entity}/refinement for the refinement, then GET /projects/api/refinements/{id}/designs/{designId}.",
			},
			Examples: []string{"qits work --entity qits-100 design get --design 6f1c0e2a-...", "qits work --entity qits-100 design get --design 6f1c0e2a-... -o json | jq -r .html"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (for example no such item or design, HTTP 404), the item has no open refinement, or the platform cannot be reached.",
				"Used wrongly (for example no --entity or no --design), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "design", Options: []string{"--design"}, Type: "string", Label: "design", Required: true, Completes: "work design list", Description: "The design's id (required)."},
				entity,
			},
		},
		Reads: true,
		Run:   getDesign,
	},
	{
		Command: index.Command{
			Command: "work design put",
			Summary: "Add a design to an epic's or a ticket's refinement, or rewrite one.",
			Notes: []string{
				"Without --design it adds one: the payload is {\"title\":\"...\",\"html\":\"...\"}, sent to POST /projects/api/refinements/{id}/designs. With --design it rewrites that design in place: the payload is {\"title\":\"...\",\"html\"?:\"...\",\"version\":<n>}, sent to PUT /projects/api/refinements/{id}/designs/{designId}; the title is required, and leaving html out only renames it.",
				"html is a COMPLETE HTML document with inline styles and no scripts, the shape get answers. version is the one get gave you. When somebody wrote to the design after you read it, the service refuses (HTTP 409): read it again, fold your change in and write again; never write without a version.",
				"The refinement comes from GET /projects/api/work/{entity}/refinement. With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema from the service's OpenAPI document (/projects/q/openapi) and exits with 0.",
			},
			Examples: []string{"jq -n --rawfile h board.html '{title:\"Board\", html:$h}' | qits work --entity qits-100 design put", "jq -n --rawfile h board.html '{title:\"Board\", html:$h, version:2}' | qits work --entity qits-100 design put --design 6f1c0e2a-...", "qits work --entity qits-100 design put </dev/null"},
			ExitCodes: []string{
				"The design is written, or nothing was put in and the schema is printed.",
				"The platform refused (for example no title, html or version, HTTP 400, your roles, HTTP 403, no such item or design, HTTP 404, or a stale version, HTTP 409), the item has no open refinement, or the platform cannot be reached.",
				"Used wrongly (for example no --entity, or a payload that is not a JSON object), not signed in, or the session ended.",
			},
			Stdin: "body", BodyType: "application/json",
			Args: []index.Arg{
				{Key: "design", Options: []string{"--design"}, Type: "string", Label: "design", Completes: "work design list", Description: "The design to rewrite: its id. Leave it out to add a design."},
				entity,
			},
		},
		Run: putDesign,
	},
	{
		Command: index.Command{
			Command: "work design delete",
			Summary: "Delete one design of an epic's or a ticket's refinement, as the Design tab's Delete does. It cannot be brought back.",
			Notes: []string{
				"Reads GET /projects/api/work/{entity}/refinement for the refinement, then sends DELETE /projects/api/refinements/{id}/designs/{designId}.",
			},
			Examples: []string{"qits work --entity qits-100 design delete --design 6f1c0e2a-..."},
			ExitCodes: []string{
				"The design is gone.",
				"The platform refused (for example your roles, HTTP 403, or no such item or design, HTTP 404), the item has no open refinement, or the platform cannot be reached.",
				"Used wrongly (for example no --entity or no --design), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "design", Options: []string{"--design"}, Type: "string", Label: "design", Required: true, Completes: "work design list", Description: "The design's id (required)."},
				entity,
			},
		},
		Run: deleteDesign,
	},
	{
		Command: index.Command{
			Command: "ideas spawn",
			Summary: "File an epic or a ticket inspired by an idea.",
			Notes: []string{
				"Reads the idea, and starts the new item from it: \"project\" its project, \"title\" its title, \"description\" its description when it has one, and \"inspiredBy\" its id. The JSON object on stdin is merged over that as a merge patch (null removes a property), \"archetype\" is set from --archetype, and the result goes to POST /projects/api/work, the door `qits work create` sends to. The command prints the new item, its qualified id first. A ticket also needs its \"ticketType\" and \"impetus\" on stdin.",
				"With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage, what the idea fills in, the required properties still missing, and the archetype's create schema served at GET /projects/api/work/archetypes/{archetype}/schemas/create, and exits with 0. Pipe in {} to file the item as the idea fills it.",
				"The first one prints the schema: nothing is sent.",
			},
			Examples: []string{"qits ideas --entity qits-i-12 spawn --archetype epic </dev/null", "echo '{}' | qits ideas --entity qits-i-12 spawn --archetype epic", "echo '{\"ticketType\":\"IMPROVEMENT\",\"impetus\":\"Builds wait on downloads.\"}' | qits ideas spawn --entity qits-i-12 --archetype ticket"},
			ExitCodes: []string{
				"The item is filed, or nothing was put in and the schema is printed.",
				"The platform refused (for example an idea it does not know, HTTP 404, a payload it does not take, HTTP 400, or an agent, or the desk in another project, HTTP 403), or cannot be reached.",
				"Used wrongly (for example no --entity, an --archetype that is neither EPIC nor TICKET, or a payload that is not a JSON object), not signed in, or the session ended.",
			},
			Stdin: "body", BodyType: "application/json",
			Args: []index.Arg{
				{Key: "archetype", Options: []string{"--archetype"}, Type: "string", Label: "archetype", Enum: []any{"EPIC", "TICKET"}, Required: true, Description: "The new item's archetype (required): EPIC or TICKET. Case-insensitive."},
				{Key: "entity", Options: []string{"--entity"}, Type: "string", Label: "idea", Required: true, Description: "The idea: its logical id (such as qits-i-12) or its UUID, passed to the service as it is."},
			},
		},
		Run: spawn,
	},
	{
		Command: index.Command{
			Command: "pitches show",
			Summary: "One pitch. Without --number: its fields and its versions (number, size, note, when), without their HTML, from GET /projects/api/pitches/{pitch}. With --number: that version's HTML alone, from GET /projects/api/pitches/{pitch}/versions/{n}, so it can go straight to a file; -o json then prints the version's number, html, htmlBytes, note and createdAt.",
			Notes: []string{
				"--number is a version's number, from 1, or latest.",
			},
			Examples: []string{"qits pitches show --pitch 6f1c0e2a-...", "qits pitches show --pitch 6f1c0e2a-... --number latest > pitch.html", "qits pitches --pitch 6f1c0e2a-... show --number 1 -o json | jq -r .note"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (for example a pitch or version it does not know, HTTP 404), or cannot be reached.",
				"Used wrongly (for example no --pitch, or a --number that is neither a number nor latest), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "number", Options: []string{"--number"}, Type: "string", Label: "n|latest", Description: "Print the HTML of the version with this number instead of the pitch: a number from 1, or latest."},
				{Key: "pitch", Options: []string{"--pitch"}, Type: "string", Label: "pitch", Required: true, Description: "The pitch: its id, passed to the service as it is."},
			},
		},
		Reads: true,
		Run:   showPitch,
	},
}

// Groups are the texts of the words above the commands.
var Groups = map[string]index.Group{
	"work design": {Summary: "The HTML designs of an epic's or a ticket's refinement: the documents a person sees in the Design tab. list shows them, get reads one with its document, put adds or rewrites one, delete removes one.", Notes: []string{
		"There is no draft: a design is live the moment it is written, and a person may rename or delete it. The gate on the plan is the item's move from REPORTED to REFINED.",
		"--entity is the epic or the ticket, not the refinement. An item with no open refinement has no designs.",
		"Reading takes qits:admin or qits:agent. Writing takes qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403).",
	}},
	"work refinement prompt": {Summary: "The unsent prompt of an epic's or a ticket's refinement room, kept between visits: show reads it, save writes it, discard removes it."},
	"work refinement images": {Summary: "The images the unsent prompt of an epic's or a ticket's refinement room carries, pasted or sketched: list shows them, add adds one, replace rewrites one, delete removes one."},
}
