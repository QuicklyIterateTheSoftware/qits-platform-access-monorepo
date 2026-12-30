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
			Summary: "A project's work items, every archetype, in the service's order: id (qualified), archetype, status, title and when it last changed. With --assigned-to-me and no --project, the items you hold in every project. BLOCKED appears when a ticket is: yes for an explicit block, waiting when the only reason is an agent session sitting idle, and - when it is not blocked. NEEDS appears when some item needs something that is not met yet: another item, naming it as <id>@<status> (qits-1897@VERIFIED), a release request (qits-ci-service-rr-12@FINALIZED), a branch (qits/qits-ci-service:ticket/qits-12@LIVE) or a date, each with (cannot be met) when it can no longer be met, and - for an item whose needs are all met. TAGS appears when some item carries one, as its display text (RESERVED_FOR_HUMAN shows as reserved for human), and - for an item with none. ASSIGNEE appears when some item has one, and - for an item with none. A DROPPED item shows its outcome beside the status: DROPPED (DUPLICATE).",
			Notes: []string{
				"Each filter narrows the list; without one it shows everything.",
				"A project's long-running agent finds its work with --unassigned --by-priority (what it could take next, in the backlog order) and --assigned-to-me (what it holds). Both may leave out --project. --assigned-to-me then lists what you hold in every project; the qualified id names the project of each item. --unassigned then lists the agent's own project, when GET /workspaces/api/agents/me knows the caller.",
				"--archetype ISSUE without --project lists the issues of all projects, newest first: the id begins with the project's slug. Every other archetype needs --project, unless with --assigned-to-me.",
				"When the list was cut, a line on stderr says so: at --limit, or at 200 issues of all projects. --status, --project and --limit are the ways on.",
				"--archetype, --status and --outcome are case-insensitive. --parent lists the children of one item. --tag takes the tag's display form (reserved-for-human) or its enum name (RESERVED_FOR_HUMAN), either case.",
				"--assigned-to-me asks GET /workspaces/api/agents/me for the agent's id, then lists the items assigned to that agent that are not at an end: those of every project (GET /projects/api/work), or with --project of that one. It is for a project's long-running agent; any other caller gets exit 2.",
				"--assigned-to-me, --assignee and --unassigned exclude each other.",
			},
			Examples: []string{"qits work list --project qits", "qits work list --project qits --archetype epic --status REFINED", "qits work list --project qits --parent qits-120 -o json", "qits work list --project qits --status DROPPED --outcome duplicate", "qits work list --project qits --tag reserved-for-human", "qits work list --project qits --assignee developer", "qits work list --archetype ISSUE --status OPEN", "qits work list --unassigned --by-priority --limit 10", "qits work list --assigned-to-me"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (for example an unknown archetype or status, HTTP 400, or a project it does not know, HTTP 404), or cannot be reached.",
				"Used wrongly (for example no --project, two filters that exclude each other, a --limit outside 1..200, or --assigned-to-me for a caller that is no project's long-running agent), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "project", Options: []string{"--project"}, Type: "string", Label: "project", Completes: "projects list", Needed: true, Description: "The project: its id or its slug. Required, except with --archetype ISSUE (then the issues of all projects), with --assigned-to-me (then what you hold in all projects), and with --unassigned for a project's long-running agent (then the agent's own)."},
				{Key: "archetype", Options: []string{"--archetype"}, Type: "string", Label: "archetype", Offers: []string{"EPIC", "TICKET", "FEATURE", "TASK", "ISSUE"}, Description: "Only items of this archetype: EPIC, TICKET, FEATURE, TASK or ISSUE."},
				{Key: "status", Options: []string{"--status"}, Type: "string", Label: "status", Offers: []string{"REPORTED", "REFINED", "READY_FOR_DEV", "IMPLEMENTING", "IMPLEMENTED", "VERIFYING", "VERIFIED", "DONE", "DROPPED", "OPEN", "RESOLVED", "OBSOLETE"}, Description: "Only items in this status, such as REFINED or OPEN."},
				{Key: "parent", Options: []string{"--parent"}, Type: "string", Label: "entity", Completes: "work list", Within: "--project", Description: "Only the children of this item: its id or its qualified id."},
				{Key: "outcome", Options: []string{"--outcome"}, Type: "string", Label: "outcome", Enum: outcomes, Description: "Only DROPPED items dropped with this outcome: DUPLICATE, RESOLVED_ELSEWHERE, SUPERSEDED, OBSOLETE, INVALID or WONT_DO."},
				{Key: "tag", Options: []string{"--tag"}, Type: "string", Label: "tag", Offers: []string{"reserved-for-human"}, Description: "Only items carrying this tag: reserved-for-human (RESERVED_FOR_HUMAN)."},
				{Key: "assignee", Options: []string{"--assignee"}, Type: "string", Label: "text", Description: "Only items of the project assigned to this name, such as a long-running agent's (developer); the agent may be of any project. Not with --unassigned or --assigned-to-me."},
				{Key: "unassigned", Options: []string{"--unassigned"}, Type: "boolean", Description: "Only work you could take: an unassigned epic or ticket in a status an agent can move, not blocked, not reserved for a human, every need met."},
				{Key: "by-priority", Options: []string{"--by-priority"}, Type: "boolean", Description: "The backlog order: bugs first, then priority (highest first), then oldest."},
				{Key: "limit", Options: []string{"--limit"}, Type: "integer", Label: "n", Minimum: number(1), Maximum: number(200), Description: "At most this many items, 1 to 200. Without it all, but at most 200 issues of all projects."},
				{Key: "assigned-to-me", Options: []string{"--assigned-to-me"}, Type: "boolean", Description: "Only the items you hold, in every project: assigned to you and not yet at an end. With --project, those of that project. For a project's long-running agent: its id comes from GET /workspaces/api/agents/me. Not with --assignee or --unassigned."},
			},
		},
		Reads: true,
		Run:   list,
	},
	{
		Command: index.Command{
			Command: "work details",
			Summary: "One work item: its fields, its description, its comment thread, its children, and what it closes: the items of any project naming it as their supersededBy (dropped as its duplicate, resolved by it, or superseded by it). A DROPPED item shows its outcome beside the status, and its supersededBy as duplicate of, resolved by or superseded by. needs names, one a line, each thing it needs that is not met yet, with where that stands now: an item (qits-1897 at VERIFIED (now REFINED)), a release request (qits-ci-service-rr-12 at FINALIZED (now PENDING)), a branch (qits/qits-ci-service:ticket/qits-12 at LIVE (now JOINED)) or a date. One that can no longer be met says so, and why. needs met names the ones that are.",
			Notes: []string{
				"Given-up branches are the ones whose work is never released (`qits work branch give-up`): the git host deleted them and keeps the commit. -o json also has keptRef, the ref to fetch it by.",
				"The service lists the items an item closes by project, so the command asks each project. When one cannot be read, it says that they are not known.",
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
				"An issue is filed by the delivery desk, or by the agent that holds the item it names in \"relatedTo\" (for a feature or a task: its epic). Everyone else, qits:admin included, is answered HTTP 403. Its description holds at most 280 characters (HTTP 400). File it before the item gets a need: one about an item with an unmet need is refused (HTTP 409).",
				"An item may need, relate to (\"relatedTo\") and be superseded by an item of any project. An assignee may be an agent of any project: named by its id, or by its name, which is looked for in the item's project first and then has to be unique over all projects. A parent and an idea are of the item's own project.",
			},
			Examples: []string{"qits work create --archetype ticket </dev/null", "echo '{\"project\":\"qits\",\"title\":\"The log view stops at 64 KiB\",\"ticketType\":\"BUG\",\"impetus\":\"A long run's log is cut.\"}' | qits work create --archetype ticket", "jq -n --rawfile d plan.md '{parent:\"qits-120\",title:\"Retry\",description:$d}' | qits work create --archetype feature -o json", "echo '{\"project\":\"qits\",\"title\":\"CI retry refused\",\"description\":\"qits-ci refuses the retry. A person must lift the lease.\",\"relatedTo\":\"qits-123\"}' | qits work create --archetype issue"},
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
			Command: "work transition",
			Summary: "Reshape a work item into another archetype (a ticket into an epic, a feature into a task, ...), keeping its id, its number and its thread.",
			Notes: []string{
				"The door is full-state: what the request leaves out is cleared. So the command starts from the item as it stands (title, description, status, outcome, ticketType, impetus, assignee, supersededBy and the parent by their qualified ids, repositoryId by the repository's name, implementingAt, implementedAt, and membership {parent, position} if it has a parent), merges the JSON object on stdin over it as a merge patch (null clears), sets \"archetype\", and drops every property the target archetype's schema has no slot for, naming them on stderr. It sends the result to POST /projects/api/work/transition, keyed by --entity as it was given. A target that takes a repository (TASK) needs its name: when the platform names none for the item, and \"repositoryId\" is not on stdin, nothing is sent (exit 1).",
				"With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage and the target's JSON schema, served at GET /projects/api/work/archetypes/{archetype}/schemas/transition, names the required properties the item does not carry yet and the ones that would be dropped, and exits with 0.",
				"With --map it restates several items at once: the payload is the whole request, {\"<entity>\": <full state>, ...}, sent unchanged. Each key is a qualified id or an id, and each state names its \"archetype\" and every property the item is to keep, because a property left out is cleared. The service judges the map as one post-state and writes all of it or nothing, so a move with no legal order (a feature becomes an epic while its tasks become features under it) is one call. Nothing is created or deleted: every id must already exist. A status change to or from READY_FOR_DEV, or into started work or REFINED, is refused here; use status. --map takes no --entity and no --archetype.",
				"{} carries the item over as it stands. membership.parent and supersededBy take a qualified id or an id. needs is no part of this door, as tags are not: write it with update, as in echo '{\"needs\":[{\"item\":\"qits-90\",\"status\":\"VERIFIED\"}]}' | qits work --entity qits-100 update; its help names the other kinds of needs.",
				"--map with nothing on stdin prints the request's schema from the service's OpenAPI document.",
				"An archetype without an assignee, such as FEATURE, leaves the item with no holder. When somebody holds it, ask them first, then add --overwrite-assignee.",
			},
			Examples: []string{"qits work --entity qits-100 transition --archetype epic </dev/null", "echo '{}' | qits work --entity qits-100 transition --archetype epic", "echo '{\"membership\":{\"parent\":\"qits-120\"}}' | qits work --entity qits-100 transition --archetype feature", "jq -n '{\"qits-101\":{archetype:\"EPIC\",title:\"Export\",status:\"REPORTED\"},\"qits-102\":{archetype:\"FEATURE\",title:\"CSV\",status:\"REPORTED\",membership:{parent:\"qits-101\"}}}' | qits work transition --map"},
			ExitCodes: []string{
				"The items are reshaped, or nothing was put in and the schema is printed.",
				"The platform refused (for example a state it does not take, HTTP 400, your roles or another project, HTTP 403, an item or archetype it does not know, HTTP 404, or a conflict, HTTP 409), the item's repository has no name to send, or the platform cannot be reached.",
				"Used wrongly (for example no --entity or --archetype, --map with either, or a payload that is not a JSON object), not signed in, or the session ended.",
			},
			Stdin: "body", BodyType: "application/json",
			Args: []index.Arg{
				{Key: "archetype", Options: []string{"--archetype"}, Type: "string", Label: "archetype", Offers: []string{"EPIC", "TICKET", "FEATURE", "TASK", "ISSUE"}, Description: "The archetype to turn the item into (required without --map): EPIC, TICKET, FEATURE or TASK. Case-insensitive."},
				{Key: "map", Options: []string{"--map"}, Type: "boolean", Description: "Send the payload as it is: a map of entity to full state, for several items at once."},
				{Key: "overwriteAssignee", Options: []string{"--overwrite-assignee"}, Type: "boolean", Description: "Take an item from the one who holds it, on purpose. Ask the holder first."},
				optional(entity),
			},
		},
		Run: transition,
	},
	{
		Command: index.Command{
			Command: "work status",
			Summary: "Move a work item along its lifecycle: REPORTED, REFINED, READY_FOR_DEV, IMPLEMENTING, IMPLEMENTED, VERIFYING, VERIFIED, DONE, or DROPPED. Epics, tickets, features and tasks walk it by hand. A SKIP transition lets READY_FOR_DEV move straight to IMPLEMENTED, bypassing IMPLEMENTING, and IMPLEMENTED move straight to VERIFIED, bypassing VERIFYING. IMPLEMENTING only moves forward or drops; it never moves back. REFINED to READY_FOR_DEV needs a person, an admin agent, an ad-hoc agent that holds the item, or a start_refined setting; the notes say who.",
			Notes: []string{
				"Reads {\"target\":\"<STATUS>\"} on stdin and sends it unchanged to POST /projects/api/work/{entity}/status. The service refuses a move its lifecycle does not allow (HTTP 409).",
				"A move into DROPPED says why in \"outcome\": DUPLICATE (another item asks for the same thing), RESOLVED_ELSEWHERE (another item's change already resolved it), SUPERSEDED (a successor replaced it), OBSOLETE (the subject went away by itself), INVALID (it never was a problem) or WONT_DO (a decision was taken not to do it; scratch and probe items too). The first three name that other item, of any project, in \"supersededBy\" (qualified id or id); the last three take none; any other move takes neither. Each breach is HTTP 400. Do not drop an item merely because it is hard or stale: block it instead. DROPPED moves back only to REPORTED, which clears both.",
				"With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage and the payload's schema, whose target enum is the moves open from the item's current status as the service's archetype registry (GET /projects/api/work/archetypes) states them, and exits with 0.",
				"An issue has its own lifecycle: OPEN, then RESOLVED or OBSOLETE, and both are final. A person (qits:admin, signed in) moves it to RESOLVED with the answer in an optional \"reason\"; an admin agent (qits:admin-agent) and the delivery desk do too, with a one-line \"reason\" saying why: answered, or made redundant by other work (HTTP 400 without one). Anyone else gets HTTP 403. The delivery desk, a person or an admin agent moves it to OBSOLETE, with a one-line \"reason\" (HTTP 400 without one). The reason lands on its thread. An issue is given to no agent and is not reshaped by transition.",
				"An epic or a feature whose children are all DONE or DROPPED can be closed straight to DONE by a person, an admin agent or the delivery desk (a CLOSE move).",
				"An epic's status move takes qits:admin, qits:admin-agent, the delivery desk, or an agent of the epic's project. That last one may not supersede an epic (HTTP 409).",
				"REFINED to READY_FOR_DEV takes a person signed in with their own `qits` CLI or the browser, or an admin agent (qits:admin-agent), for any item, its own too. An ad-hoc agent (`qits agents adhoc`), which a person leads, may do it on an item of its project assigned to its name. The platform's one delivery desk, that of the project qits, may do it in every project while the project qits sets front_desk.delivery.start_refined. A project agent may do it on an item assigned to it while its own project sets start_refined. Any other agent credential is refused (HTTP 409).",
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
			Command: "work dossier list",
			Summary: "List the pages of an epic's or a ticket's dossier in reading order: position, slug, title, size, version and when it last changed.",
			Notes: []string{
				"Read this before you add a page, so the new page does not repeat one that is there.",
				"Asks the service with includeBody=false: -o json returns page metadata, sizes, large flags and attachmentIds without Markdown bodies. Use `qits work dossier get` to read a page.",
				"Pages over 64 KiB are flagged [large]; read with `qits work dossier get` or download their backing attachment with `qits work attachments download --entity <id> --attachment <attachmentId> --output <file>`.",
				"Refusals: 404 an item it does not know or one with no dossier.",
			},
			Examples: []string{"qits work --entity qits-100 dossier list", "qits work dossier list --entity qits-100 -o json"},
			ExitCodes: []string{
				"Done.",
				"The platform refused (for example an item it does not know or one with no dossier, HTTP 404), or cannot be reached.",
				"Used wrongly (for example no --entity), not signed in, or the session ended.",
			},
			Method: "GET", Path: specItem + "/dossier",
			Roles: []string{"qits:admin", "qits:admin-agent", "qits:agent", "qits:desk-admin"},
			Args: []index.Arg{
				entity,
			},
		},
		Reads: true,
		Run:   listDossier,
	},
	{
		Command: index.Command{
			Command: "work dossier put",
			Summary: "Add a page to an epic's or a ticket's dossier, or rewrite one.",
			Notes: []string{
				"Without --page it adds a page at the end: the payload is {\"title\":\"...\",\"body\":\"...\"}, sent to POST /projects/api/work/{entity}/dossier. The slug is made from the title and never changes.",
				"With --page it rewrites that page: the payload is {\"title\"?:\"...\",\"body\"?:\"...\",\"version\":<n>}, sent to PUT /projects/api/work/{entity}/dossier/{page}. A property left out keeps its value. version is the one get gave you; when somebody wrote to the page after you read it, the service refuses (HTTP 409). Read the page again, fold your change into it and write again; never write without a version.",
				"The body is Markdown. Write what changes and how it works: paths, names, commands, exact values. To show a sketch or a design on a page, get its Markdown line from inline; never write a figure URL by hand. You may also link any attachment of the work item.",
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
			Command: "work attachments add",
			Summary: "Attach a local file to a work item and print its metadata (never its bytes).",
			Notes: []string{
				"At most 10 MiB per file (refused before upload), 50 MiB and 50 files per work item. Empty (0-byte) files are refused.",
				"The filename defaults to the file's basename; --name overrides it. --type sets an optional declared MIME type (ignored when bytes sniff as PNG, JPEG, GIF or WebP).",
				"-o json prints the stored attachment metadata: id, filename, mimeType, size, sha256, uploadedBy, uploadedByName, createdAt, large, path and url.",
			},
			Examples: []string{
				"qits work attachments add --entity qits-100 --file screenshot.png",
				"qits work attachments add --entity qits-100 --file capture.html --name page.html --type text/html -o json",
			},
			ExitCodes: []string{
				"The file is attached, and its metadata is printed.",
				"The file is empty or larger than 10 MiB, or the platform refused (HTTP 400 invalid name/data/type, 403 another project, 404 no such item, 413 too large or quota exceeded), or cannot be reached.",
				"Used wrongly (missing --entity or --file, or the file is missing, unreadable or a directory), not signed in, or the session ended.",
			},
			Method: "POST", Path: root + "/{qualifiedId}/attachments",
			Roles: attachmentRoles,
			Args: []index.Arg{
				entity,
				{Key: "file", Name: "file", Options: []string{"--file"}, Type: "string", Label: "path", Required: true, Path: true, Description: "The local file to attach (at most 10 MiB)."},
				{Key: "name", Name: "name", Options: []string{"--name"}, Type: "string", Label: "filename", Description: "Filename stored on the work item. Default: the file's basename."},
				{Key: "type", Name: "type", Options: []string{"--type"}, Type: "string", Label: "mimeType", Description: "Optional declared MIME type. Ignored when bytes sniff as PNG, JPEG, GIF or WebP."},
			},
		},
		NoMCP: "it reads a file on your machine",
		Run:   addAttachment,
	},
	{
		Command: index.Command{
			Command: "work attachments download",
			Summary: "Download a work item attachment's bytes to a local file and print the path written.",
			Notes: []string{
				"--output is required: attachment bytes are never written to stdout.",
				"An existing file at --output is replaced atomically.",
			},
			Examples: []string{
				"qits work attachments download --entity qits-100 --attachment <attachmentId> --output screenshot.png",
			},
			ExitCodes: []string{
				"The attachment is written to --output.",
				"The platform refused (HTTP 404 no such work item or attachment, or one of another project), or cannot be reached; or the file could not be written.",
				"Used wrongly (missing --entity, --attachment or --output, or --output is a directory), not signed in, or the session ended.",
			},
			Method: "GET", Path: root + "/{qualifiedId}/attachments/{attachmentId}/content",
			Roles: attachmentRoles,
			Args: []index.Arg{
				entity,
				{Key: "attachment", Name: "attachment", Options: []string{"--attachment"}, Type: "string", Label: "id", Required: true, Completes: "work attachments list", Description: "The attachment: its id."},
				{Key: "output", Name: "output", Options: []string{"--output"}, Type: "string", Label: "file", Required: true, Path: true, Description: "Destination file path (required)."},
			},
			NoOutput: true,
		},
		Reads:   true,
		NoMCP:   "it writes files on your machine",
		Behaves: handwritten.Local,
		Run:     downloadAttachment,
	},
	{
		Command: index.Command{
			Command: "ideas spawn",
			Summary: "File an epic or a ticket inspired by an idea.",
			Notes: []string{
				"Reads the idea, and starts the new item from it: \"project\" its project's slug, \"title\" its title, \"description\" its description when it has one, and \"inspiredBy\" its logical id. The JSON object on stdin is merged over that as a merge patch (null removes a property), \"archetype\" is set from --archetype, and the result goes to POST /projects/api/work, the door `qits work create` sends to. The command prints the new item, its qualified id first. A ticket also needs its \"ticketType\" and \"impetus\" on stdin.",
				"With nothing on stdin (a terminal, or empty) it sends nothing, prints this usage, what the idea fills in, the required properties still missing, and the archetype's create schema served at GET /projects/api/work/archetypes/{archetype}/schemas/create, and exits with 0. Pipe in {} to file the item as the idea fills it.",
				"The first one prints the schema: nothing is sent.",
			},
			Examples: []string{"qits ideas --entity qits-i-12 spawn --archetype epic </dev/null", "echo '{}' | qits ideas --entity qits-i-12 spawn --archetype epic", "echo '{\"ticketType\":\"IMPROVEMENT\",\"impetus\":\"Builds wait on downloads.\"}' | qits ideas spawn --entity qits-i-12 --archetype ticket"},
			ExitCodes: []string{
				"The item is filed, or nothing was put in and the schema is printed.",
				"The platform refused (for example an idea it does not know, HTTP 404, a payload it does not take, HTTP 400, or an ordinary agent, or the desk in another project, HTTP 403), or cannot be reached.",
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
