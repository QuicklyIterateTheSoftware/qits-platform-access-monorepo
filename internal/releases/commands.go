package releases

import (
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/resolve"
)

// requestOfComments may be left out when --repository has one open request.
var requestOfComments = index.Arg{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Filled: true,
	Completes: "release-request list", Description: "The request: its id as list shows it (qits-ci-service-rr-12), in any case, or its uuid (with --repository also the start of the uuid). Default, with --repository: the repository's one open request."}

var one, most = new(1.0), new(500.0)

// Commands are written by hand until the services have what docs/commands.md
// names.
var Commands = []handwritten.Command{
	{
		Command: index.Command{
			Command: "release-request list",
			Summary: "List release requests: of the whole project, or of one repository with --repository.",
			Notes: []string{
				"Without --repository it shows every repository's requests, as the landing app does: the open ones and the last 10 FINALIZED, with a REPOSITORY and an APPROVAL column.",
				"Both come in the order the platform runs them, kept as the service answers: the requests with a running step, then the next ones in the scheduler's order, then the waiting ones, then the ended ones, newest first. The QUEUE column says which: RUNNING, NEXT #n, WAITING or FINISHED; ENDS is the predicted end (~), from how long the same steps usually take.",
				"NODE is where an open request runs: the node holding its work volume, and the release memory its container holds (1000->6000 MB while it waits for more). NOW is the step it runs and since when, or what it waits for: MEMORY on a node, NODE, BUILDER, PREPARER, TURN, STEP, REQUEST, GATE, UPSTREAM, APPROVAL, BUILD, RELEASE, DEPLOY, PUSH or RETRY, with the reason. -o json has it all as placement.",
				"With --repository it shows that repository's open requests only. Open means every state but FINALIZED, WITHDRAWN and OBSOLETE.",
				"--state asks for other ones in both forms. The ID column shows the request's id, <repository>-rr-<n>, which `join` and `withdraw` take. -o json also has its uuid (id); the commands take that too.",
				"The FREEZE column is the soft feature freeze: counted branches of the threshold in force (1/3), 3/3 frozen once the request takes no more new branches, off when the threshold is 0, and queued for the request that waits behind a frozen one. A dash means the platform sent no freeze.",
				"--last lists each repository's last release request instead, one per repository, as the Components page shows it: its open request, else its newest released one. With --repository it shows that repository's alone. It takes no --state.",
			},
			Examples: []string{
				"qits release-request --project qits list",
				"qits release-request --project qits list --state all --limit 20",
				"qits release-request --project qits --repository qits-ci-service list",
				"qits release-request --project qits --repository qits-ci-service list --state all -o json",
				"qits release-request --project qits list --last",
			},
			Args: []index.Arg{
				{Key: "state", Options: []string{"--state"}, Type: "string", Label: "STATE|all", Offers: []string{"PENDING", "READY", "RELEASED", "FINALIZED", "REJECTED", "FAILED", "CONFLICTED", "WITHDRAWN", "OBSOLETE", "all"},
					Description: "Only this state (PENDING, READY, RELEASED, FINALIZED, REJECTED, FAILED, CONFLICTED, WITHDRAWN, OBSOLETE), or all for every request. Default: the open ones (and, for the whole project, the last 10 FINALIZED)."},
				{Key: "limit", Options: []string{"--limit"}, Type: "integer", Label: "n", Minimum: one,
					Description: "Show at most this many requests, the first in the list's order. Default: all that came back."},
				{Key: "last", Options: []string{"--last"}, Type: "boolean",
					Description: "Each repository's last release request: its open one, else its newest released one."},
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Reads: true,
		Run:   list,
	},
	{
		Command: index.Command{
			Command: "release-request create",
			Summary: "Ask for a branch to be released once its builds are green.",
			Notes: []string{
				"The platform puts the branch where it belongs: in the repository's active request (opened if there is none), or, while that request is frozen, in the one request queued behind it. The first line printed says where the branch went; the request follows.",
				"The soft feature freeze: an active request is frozen once it holds as many counted branches as the threshold. Counted are branches that name a work item (epics, tasks, tickets of any type, bug fixes included); main, maintenance/* and release/* never count. The threshold is the repository's .config/qits/release-requests.yml feature_freeze, else the project's .config/qits/project.yml release_requests.feature_freeze, else 3; 0 turns the freeze off.",
				"While the active request is frozen, ANY new branch (a feature, a bug fix, a maintenance bump) goes into the request queued behind it, opened if there is none. The queued request folds nothing and runs no gate until the active one has released or been withdrawn.",
				"To put a branch into the frozen request anyway, name it: `join --request <its id>`.",
				"A branch that is already on a request that has not released answers that request; it opens no second one. Check the id that comes back.",
				"On a project wrapper the answer can be a request somebody else opened. A red gate holds every branch on it.",
				"There is no summary to give: the request lists its items, one per branch somebody named, with the work item the branch names, and the people who asked for it.",
				"To add another branch to a request you have, use `join`.",
			},
			Examples: []string{
				"qits release-request --project qits --repository qits-ci-service create --branch feature/log-view",
				"qits release-request --project qits --repository qits-ci-service create --branch main --priority HIGH",
			},
			Args: []index.Arg{
				{Key: "branch", Options: []string{"--branch"}, Type: "string", Label: "branch", Required: true, Completes: "repositories branches",
					Description: "The branch to release."},
				{Key: "priority", Options: []string{"--priority"}, Type: "string", Label: "priority", Offers: []string{"LOWEST", "LOW", "MEDIUM", "HIGH", "HIGHER", "BLOCKING"},
					Description: "LOWEST, LOW, MEDIUM, HIGH, HIGHER or BLOCKING. Default: the platform's (MEDIUM)."},
				resolve.ProjectArg,
				resolve.RepositoryArg,
			},
		},
		Run: create,
	},
	{
		Command: index.Command{
			Command: "release-request join",
			Summary: "Add a branch to an open release request.",
			Notes: []string{
				"The platform folds the request again with the branch and, if that makes a new commit, builds that commit. The first line printed says where the branch went; the request that came back follows.",
				"Naming the request is how a branch gets past the soft feature freeze: a frozen request takes any branch you join to it by name, and the request marks that source as an explicit join. `create` would have queued it behind the frozen request instead.",
				"Safe to repeat: a branch already on a request that has not released adds nothing and answers that request. With --priority it states that priority again; without, the branch keeps its priority.",
				"HTTP 409 refuses a RELEASED, FINALIZED, WITHDRAWN or OBSOLETE request: it takes no more branches, and the message names the next request. Join that one, or use `create`.",
				"HTTP 409 also refuses an approved request: a new branch would refold it and lapse the approval. The message names the request queued behind it.",
				"HTTP 409 also refuses a branch that is already a source of another open release request of the repository: a branch is a source of one open request at a time. The message names that request.",
			},
			Examples: []string{
				"qits release-request --project qits --repository qits-ci-service join --request qits-ci-service-rr-12 --branch feature/log-search",
				"qits release-request --project qits --repository qits-ci-service join --request qits-ci-service-rr-12 --branch feature/log-search --priority BLOCKING",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly (for example a --request that fits no request, or more than one), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Required: true, Completes: "release-request list",
					Description: "The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid."},
				{Key: "branch", Options: []string{"--branch"}, Type: "string", Label: "branch", Required: true, Completes: "repositories branches",
					Description: "The branch to add."},
				{Key: "priority", Options: []string{"--priority"}, Type: "string", Label: "priority", Offers: []string{"LOWEST", "LOW", "MEDIUM", "HIGH", "HIGHER", "BLOCKING"},
					Description: "LOWEST, LOW, MEDIUM, HIGH, HIGHER or BLOCKING. Default: MEDIUM for a new branch; a branch already on the request keeps its priority."},
				resolve.ProjectArg,
				resolve.RepositoryArg,
			},
		},
		Run: join,
	},
	{
		Command: index.Command{
			Command: "release-request move",
			Summary: "Move one branch off an open release request, onto the request queued after it.",
			Notes: []string{
				"For a source that alone holds a shared request back: it conflicts with the others, its check is red, or it is not ready. The request folds again without it and goes back to PENDING; the branch joins the request queued after this one (opened queued behind it if there is none), keeping its priority, author and feature stamp, and releases from there once this request has released or been withdrawn.",
				"This replaces force-pushing the branch back to main, withdrawing every other branch with it, or holding them all. The branch's owner is told, and both requests list the move with who made it and why.",
				"The first line printed says where the branch went; the request that now holds it follows. -o json prints both requests (from, to).",
				"Who may: qits:admin and qits:admin-agent, and the project's delivery desk, any branch; an agent only its own branch, one its token may push (HTTP 403 for another's).",
				"Refused (HTTP 409): a request that is RELEASED, FINALIZED, WITHDRAWN or OBSOLETE; a request that is itself queued; the default branch and a released tag, which every request folds; and the request's only branch, which `withdraw` is for.",
				"A branch that is not on the request is HTTP 404.",
			},
			Examples: []string{
				"qits release-request --project qits --repository qits-ci-service move --request qits-ci-service-rr-12 --branch ticket/qits-1660 --reason \"It conflicts with ticket/qits-1658.\"",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly (for example a --request that fits no request, or more than one, or an empty --reason), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Required: true, Completes: "release-request list",
					Description: "The request the branch is on: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid."},
				{Key: "branch", Options: []string{"--branch"}, Type: "string", Label: "branch", Required: true, Completes: "repositories branches",
					Description: "The branch to move."},
				{Key: "reason", Options: []string{"--reason"}, Type: "string", Label: "text", Required: true,
					Description: "Why it moves, in a sentence: both requests list it, and the branch's owner reads it."},
				resolve.ProjectArg,
				resolve.RepositoryArg,
			},
		},
		Run: move,
	},
	{
		Command: index.Command{
			Command: "release-request withdraw",
			Summary: "Withdraw an open release request, so it does not ship.",
			Notes: []string{
				"WITHDRAWN is final: the request is not built or released again, and its branches are free. The next `create` for one of them opens a new request. It prints the request that came back.",
				"Only for a request that must not ship. A gating build that was red because of the platform, not the code, runs again with `rerun-step <step id>`. A FAILED request that has not released tries its release again with `rerun --phase PUBLISH`. A REJECTED or CONFLICTED request comes back by itself when one of its branches gets a new push.",
				"Without --reason the platform writes who withdrew it.",
				"A RELEASED, FINALIZED, WITHDRAWN or OBSOLETE request cannot be withdrawn (HTTP 409).",
			},
			Examples: []string{
				"qits release-request --project qits --repository qits-ci-service withdraw --request qits-ci-service-rr-12",
				"qits release-request --project qits --repository qits-ci-service withdraw --request qits-ci-service-rr-12 --reason \"The log view moves to qits-observability\"",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly (for example a --request that fits no request, or more than one), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Required: true, Completes: "release-request list",
					Description: "The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid."},
				{Key: "reason", Options: []string{"--reason"}, Type: "string", Label: "text",
					Description: "Why it must not ship, in a sentence. The request shows it as its detail. Default: the platform writes who withdrew it."},
				resolve.ProjectArg,
				resolve.RepositoryArg,
			},
		},
		Run: withdraw,
	},
	{
		Command: index.Command{
			Command: "release-request approve",
			Summary: "Approve the fold a release request is on, so it may release once its gates are green.",
			Notes: []string{
				"The approval is given at one fold, the request's merged sha. With --kind sha, the default, it holds for that fold only: a push that folds the request again leaves it behind, and the new fold needs an approval of its own. With --kind request it carries to every later fold of the same request; the build and every other gate still run again on each fold. It prints the request's approval requirements, with their admitted roles and whether each is satisfied, and by whom, of which kind, and whether carried from an earlier fold, before the decision and again after, then the request that came back.",
				"Give --sha to approve exactly the fold you read. Without it the command approves whatever fold the request is on when it reads it.",
				"--kind request approves what the request will become, not only what you read: a later join, dependency bump or automation commit releases on it without anybody reading that fold. Give it only when that is what you mean.",
				"A person holding qits:admin may satisfy a requirement that admits person. An agent may satisfy a requirement that admits agent or agent@<its project>, including one on the very request it asked for, unless that requirement excludes the request's own authors. Asserted identity headers, service clients and qits:system are refused (HTTP 403) either way; the message names each open requirement and the roles it admits.",
				"HTTP 409 means the request is on another fold than the one sent (the message names the one it is on now), has no fold, has concluded or is being released, or every requirement at the fold is already satisfied. Read it again and judge the fold it is on.",
			},
			Examples: []string{
				"qits release-request --project qits approve --request qits-ci-service-rr-221 --sha 3f9c2e1a7b8d4c6e5f0a1b2c3d4e5f6a7b8c9d0e",
				"qits release-request --project qits approve --request qits-ci-service-rr-221 --note \"Read the diff: the pin moves to the export release.\"",
				"qits release-request --project qits approve --request qits-ci-service-rr-221 --sha 3f9c2e1a7b8d4c6e5f0a1b2c3d4e5f6a7b8c9d0e --kind request",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status and says why), cannot be reached, or the request has no fold yet, so there is nothing to approve.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Required: true, Completes: "release-request list",
					Description: "The request: its id as list shows it (qits-ci-service-rr-221), in any case, or its whole uuid. It is found in the project, so --repository is not needed."},
				{Key: "sha", Options: []string{"--sha"}, Type: "string", Label: "merged sha", Filled: true,
					Description: "The fold you judged: the request's merged sha, as the landing app or -o json shows it. This is the strict form: the platform refuses the decision (HTTP 409) if the request is on another fold by then. Without it the command judges whatever fold the request is on at the moment it is read."},
				{Key: "note", Options: []string{"--note"}, Type: "string", Label: "text",
					Description: "Why, in a sentence, for the record. A decline's note becomes the request's detail, the first thing whoever answers the decline reads. Default: none."},
				{Key: "kind", Options: []string{"--kind"}, Type: "string", Label: "sha|request", Enum: []any{"SHA", "REQUEST"}, Filled: true,
					Description: "What the approval holds for. sha: this fold only; the request folds again and the approval lapses. request: this fold and every later fold of the request. In any case. Default: the platform's (sha)."},
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Run: approve,
	},
	{
		Command: index.Command{
			Command: "release-request decline",
			Summary: "Decline the fold a release request is on, so it does not release.",
			Notes: []string{
				"A decline holds for the fold it names only; there is no --kind. The request goes REJECTED and comes back by itself when one of its branches gets a new push, which makes a new fold to judge. It is not withdraw: WITHDRAWN is final. It prints the request's approval requirements, with their admitted roles and whether each is satisfied, before the decision and again after, then the request that came back.",
				"Give --sha to decline exactly the fold you read. Without it the command declines whatever fold the request is on when it reads it.",
				"To stop a request for good, use `withdraw` instead.",
				"A person holding qits:admin may satisfy a requirement that admits person. An agent may satisfy a requirement that admits agent or agent@<its project>, including one on the very request it asked for, unless that requirement excludes the request's own authors. Asserted identity headers, service clients and qits:system are refused (HTTP 403) either way; the message names each requirement it concerns and the roles it admits.",
				"HTTP 409 means the request is on another fold than the one sent (the message names the one it is on now), has no fold, has concluded or is being released, or its fold has no approval requirement at all. Read it again and judge the fold it is on.",
			},
			Examples: []string{
				"qits release-request --project qits decline --request qits-ci-service-rr-221 --sha 3f9c2e1a7b8d4c6e5f0a1b2c3d4e5f6a7b8c9d0e --note \"The README promises an approval policy nobody has signed off yet.\"",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status and says why), cannot be reached, or the request has no fold yet, so there is nothing to decline.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Required: true, Completes: "release-request list",
					Description: "The request: its id as list shows it (qits-ci-service-rr-221), in any case, or its whole uuid. It is found in the project, so --repository is not needed."},
				{Key: "sha", Options: []string{"--sha"}, Type: "string", Label: "merged sha", Filled: true,
					Description: "The fold you judged: the request's merged sha, as the landing app or -o json shows it. This is the strict form: the platform refuses the decision (HTTP 409) if the request is on another fold by then. Without it the command judges whatever fold the request is on at the moment it is read."},
				{Key: "note", Options: []string{"--note"}, Type: "string", Label: "text",
					Description: "Why, in a sentence, for the record. A decline's note becomes the request's detail, the first thing whoever answers the decline reads. Default: none."},
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Run: decline,
	},
	{
		Command: index.Command{
			Command: "release-request regenerate",
			Summary: "Generate one release output again on an open release request: the entity diagram, the screenshot baselines, a CLI's tapes, the dependency bump, the estate pins, or the golden recordings (maven or npm).",
			Notes: []string{
				"QA checks the entity diagram, the screenshot baselines and a CLI's tapes and fails when they are stale; it does not regenerate them. This command asks for the run. The automation commits the output to maintenance/automations/<kind>/<request id>, the request folds again with it, and QA then runs again. It prints the automation job's id; `qits release-request steps --request <id>` lists the steps it runs.",
				"Without --request it takes the repository's one open request. A REJECTED request is open: a red QA is the usual reason to regenerate.",
				"409 means a run of this kind is already active for the request, the request is not open or has no fold, or bumping is off. 404 means the platform knows no such kind or request. 503 means qits-maintenance cannot be reached; nothing ran. 504 means it was asked and did not answer in time; whether it ran is unknown, so check `qits maintenance automations --request <id>` before pressing again.",
				"`qits maintenance automations --request <id>` shows each kind's state.",
			},
			Examples: []string{
				"qits release-request --project qits --repository qits-landing-app regenerate --kind screenshot-baselines",
				"qits release-request --project qits --repository qits-projects-service regenerate --request qits-projects-service-rr-12 --kind entity-diagram",
				"qits release-request --project qits --repository qits-platform-access-monorepo regenerate --kind cli-tapes",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly (for example no --request when the repository has no open request or more than one), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Completes: "release-request list", Filled: true,
					Description: "The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. Default: the repository's one open request."},
				{Key: "kind", Options: []string{"--kind"}, Type: "string", Label: "kind", Required: true, Offers: []string{"entity-diagram", "entity-exposure", "screenshot-baselines", "cli-tapes", "dependency-bump", "estate-pins", "golden-recordings-maven", "golden-recordings-npm"},
					Description: "What to generate: entity-diagram, entity-exposure, screenshot-baselines, cli-tapes, dependency-bump, estate-pins, golden-recordings-maven or golden-recordings-npm."},
				resolve.ProjectArg,
				resolve.RepositoryArg,
			},
		},
		Run: regenerate,
	},
	{
		Command: index.Command{
			Command: "release-request override",
			Summary: "Lift the upstream-in-flight gate (epic qits-897) for one upstream request that is still building, so this request's QA may start without waiting for it.",
			Notes: []string{
				"The gate holds a fold while an open request upstream of this one, in another repository of the same project, is still building its own QA, publishing or releasing. Override tells the platform to stop waiting on exactly the named upstream request; any other upstream request the gate still names keeps holding the fold. It prints the request that came back.",
				"Only a person's own CLI sign-in counts for this decision. An agent, a workspace credential or a service client is refused (HTTP 403), in the door's own words.",
				"--upstream is the upstream request exactly as the gate's check names it: its id (qits-ci-service-rr-7) or its whole uuid.",
				"HTTP 409 means the held request is not pending a verdict of its own to override (it has already got one, or it is not open), or the override is moot because the named upstream request is not building any more. Read the request again.",
				"HTTP 404 means no such held request or no such upstream request.",
			},
			Examples: []string{
				"qits release-request --project qits --repository qits-ci-frontend override --request qits-ci-frontend-rr-12 --upstream qits-ci-service-rr-7",
				"qits release-request --project qits --repository qits-ci-frontend override --request qits-ci-frontend-rr-12 --upstream qits-ci-service-rr-7 --note \"qits-ci-service-rr-7 is a doc-only change; safe to go ahead.\"",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly (for example a --request that fits no request, or more than one), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Required: true, Completes: "release-request list",
					Description: "The held request: its id as list shows it (qits-ci-frontend-rr-12), its uuid, or the start of the uuid."},
				{Key: "upstream", Options: []string{"--upstream"}, Type: "string", Label: "id", Required: true,
					Description: "The upstream request the gate is waiting for: its id (qits-ci-service-rr-7), in any case, or its whole uuid."},
				{Key: "note", Options: []string{"--note"}, Type: "string", Label: "text",
					Description: "Why, in a sentence, for the record. Default: none."},
				resolve.ProjectArg,
				resolve.RepositoryArg,
			},
		},
		Run: override,
	},
	{
		Command: index.Command{
			Command: "release-request rerun",
			Summary: "Rerun one phase of a release request's pipeline.",
			Notes: []string{
				"QA and PUBLISH re-fire that phase's CI run. DEPLOY redeploys the request's already-released version, the remedy for a deployment that got rolled back.",
				"PUBLISH on a FAILED request that has not released (its release commit or tag failed, for example after a platform fault) tries the release again at the same fold: no new request, and no withdraw. Running `rerun-step` on its failed `checkout/release commit` step does the same. The request goes back to READY; no version is stamped twice. The platform also retries such a request by itself.",
				"Otherwise the request's own state does not change here: the result of the rerun arrives later, on the event bus, the same way the first run did. This command only asks for it and prints the request as it stands now, which still shows the previous run's outcome.",
				"--phase is QA, PUBLISH or DEPLOY, in any case; the platform refuses anything else (HTTP 400).",
				"404 means the platform knows no such release request.",
				"409 means the platform, or qits-ci for a QA or PUBLISH rerun, refuses to run that phase now; the message says why.",
				"503 means qits-ci cannot be reached, or this repository is not set up with it; nothing ran.",
			},
			Examples: []string{
				"qits release-request --project qits --repository qits-ci-service rerun --request qits-ci-service-rr-12 --phase QA",
				"qits release-request --project qits --repository qits-ci-service rerun --request qits-ci-service-rr-12 --phase deploy",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly (for example a --request that fits no request, or more than one, or a --phase that is none of QA, PUBLISH or DEPLOY), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Required: true, Completes: "release-request list",
					Description: "The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid."},
				{Key: "phase", Options: []string{"--phase"}, Type: "string", Label: "phase", Required: true, Offers: []string{"QA", "PUBLISH", "DEPLOY"},
					Description: "The phase to rerun: QA, PUBLISH or DEPLOY, in any case."},
				resolve.ProjectArg,
				resolve.RepositoryArg,
			},
		},
		Run: rerun,
	},
	{
		Command: index.Command{
			Command: "release-request hold-deploy",
			Summary: "Hold a release request's deploy for a person's approval, or release the hold with --off.",
			Notes: []string{
				"A held request is tagged and published as ever when it releases, but its deployment request at qits-deployments waits until somebody approves it there: `qits deployments requests approve --request <deployment request id>`. The hold is read when the request releases, so it may be switched while the request is PENDING, READY, REJECTED or CONFLICTED. Nothing is folded again and no state moves.",
				"--reason says why, in one line of at most 120 characters. It is stored with the switch, and qits-deployments quotes it in the issue it files for the held deploy.",
				"The first line says whether the deploy is now held; the request follows, its `deploy hold` row naming who switched it last, when, and why.",
				"Without --request it takes the repository's one open request.",
				"Asking for the hold the request already has changes nothing, unless --reason gives a new reason: then that reason is recorded.",
				"Every person and every agent may switch it.",
				"HTTP 409 means the request is no longer PENDING, READY, REJECTED or CONFLICTED: it has released, or it is done for. HTTP 404 means no such request. HTTP 400 means the reason spans lines or holds more than 120 characters.",
			},
			Examples: []string{
				"qits release-request --project qits --repository qits-ci-service hold-deploy",
				"qits release-request --project qits --repository qits-ci-service hold-deploy --reason \"The owner tries the new login first.\"",
				"qits release-request --project qits --repository qits-ci-service hold-deploy --request qits-ci-service-rr-12 --off",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly (for example no --request when the repository has no open request or more than one, or a --request that fits no request), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Completes: "release-request list", Filled: true,
					Description: "The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. Default: the repository's one open request."},
				{Key: "off", Options: []string{"--off"}, Type: "boolean",
					Description: "Release the hold instead: the request deploys as soon as it releases."},
				{Key: "reason", Options: []string{"--reason"}, Type: "string", Label: "text", Filled: true,
					Description: "Why, in one line of at most 120 characters. qits-deployments quotes it in the issue it files for the held deploy. Default: no reason."},
				resolve.ProjectArg,
				resolve.RepositoryArg,
			},
		},
		Run: holdDeploy,
	},
	{
		Command: index.Command{
			Command: "release-request relocate",
			Summary: "Move a release request to another node, then say where it goes.",
			Notes: []string{
				"A request's work volume ties every step of it to one node. When that node is full and another has room, the request moves: its volume is made again on the node named with --target, else on the node with the most room, its branches are checked out again there, and its steps run from the first one whose output the volume held. A publish that passed and an image already pushed are not done again.",
				"A step that runs is never stopped. While one runs the platform refuses the move (HTTP 409); with --force the move is made once that step ended, and no other step starts before.",
				"A node is given no more requests than it builds at once, and a move goes only to a node with a free place. When the node named with --target holds as many requests as it builds at once, the platform refuses the move (HTTP 409); with --force the request goes there anyway, which only a person's own sign-in may ask (HTTP 403 for an agent). If the node fills up before the move is made, the request waits in the queue at its place, holding no node, for the next free place anywhere.",
				"A request also moves by itself when it waited a minute for memory or a builder on its node while another node has room and a free place for its next step. This command is for moving it sooner, or to a node of your choice.",
				"--target is a node's name, as `qits targets list` shows it, or its id.",
				"HTTP 409 means a step runs (ask again with --force), the request has ended or holds no volume on a node yet, it is on that node already, no other node has room and a free place, or the node named is full (ask again with --force). HTTP 400 means no node has that name. HTTP 404 means no such request.",
			},
			Examples: []string{
				"qits release-request --project qits --repository qits-ci-service relocate --request qits-ci-service-rr-12",
				"qits release-request --project qits --repository qits-ci-service relocate --request qits-ci-service-rr-12 --target qits-laptop --force",
			},
			ExitCodes: []string{
				"The move is asked; the first line says from where to where, and whether it waits for a step.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly (for example a --request that fits no request), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Required: true, Completes: "release-request list",
					Description: "The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid."},
				{Key: "target", Options: []string{"--target"}, Type: "string", Label: "node", Filled: true, Completes: "targets list",
					Description: "The node to move to: its name or id. Default: the node with the most room and a free place."},
				{Key: "force", Options: []string{"--force"}, Type: "boolean",
					Description: "While a step runs, move once it ended instead of refusing. With --target, also move to that node when it holds as many requests as it builds at once (a person's sign-in only)."},
				resolve.ProjectArg,
				resolve.RepositoryArg,
			},
		},
		Run: relocate,
	},
	{
		Command: index.Command{
			Command: "release-request dependencies",
			Summary: "Show the dependency bumps a release request's fold carries: for each dependency it bumped, every version between the old one and the new one, with the release request that shipped that version and the tickets it names.",
			Notes: []string{
				"Without --request it takes the repository's one open request.",
				"A dependency tracked by its own repository, but with no release of it recorded between the fold's commits, prints one row with a dash for version, release request and tickets. A version whose ticket thread has not been read yet prints (unread) instead of its tickets.",
			},
			Examples: []string{
				"qits release-request --project qits --repository qits-ci-service dependencies",
				"qits release-request --project qits --repository qits-ci-service dependencies --request qits-ci-service-rr-12 -o json",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly (for example no --request when the repository has no open request or more than one, or a --request that fits no request), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Completes: "release-request list", Filled: true,
					Description: "The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. Default: the repository's one open request."},
				resolve.ProjectArg,
				resolve.RepositoryArg,
			},
		},
		Reads: true,
		Run:   dependencies,
	},
	{
		Command: index.Command{
			Command: "release-request builds",
			Summary: "Show a release request's history by fold: every commit the request folded onto, the current fold first and the earlier ones newest first. A row per fold: its commit, when it folded, its build verdict, its release (version and stage), its phases (QA, PUBLISH and DEPLOY as they stand or ended at that fold) and how many build attempts it had. Under it, each fold's build attempts: one per move of a worktree, with its steps counted by state and the first one that did not succeed.",
			Notes: []string{
				"The request's own read shows the current fold alone; this is where the earlier folds stay readable, such as the fold whose release failed before main moved (qits-3929).",
				"Without --request it takes the repository's one open request. -o json prints the service's answer, every step of every attempt included.",
			},
			Examples: []string{
				"qits release-request --project qits --repository qits-ci-service builds",
				"qits release-request --project qits --repository qits-ci-service builds --request qits-ci-service-rr-12 -o json",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly (for example no --request when the repository has no open request or more than one, or a --request that fits no request), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Completes: "release-request list", Filled: true,
					Description: "The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. Default: the repository's one open request."},
				resolve.ProjectArg,
				resolve.RepositoryArg,
			},
		},
		Reads: true,
		Run:   builds,
	},
	{
		Command: index.Command{
			Command: "release-request parity",
			Summary: "Show the CLI/landing parity report of a release request's fold (qits-3721): every operation one of the two mirrored apps (qits-platform-access-monorepo and qits-landing-app) makes and the other does not, each unmatched or ignored (with the exclusion's reason), with the commit and tickets that introduced it.",
			Notes: []string{
				"It also says what the fold adds or closes compared with the repository's newest release. The report is information only: parity never fails a release request.",
				"A fold whose `check pact parity` step has not run, or a repository that mirrors no other app, has no report yet. Without --request it takes the repository's one open request. `qits parity list` shows each app's parity at its newest release, and its ticket and ignore actions.",
			},
			Examples: []string{
				"qits release-request --project qits --repository qits-landing-app parity",
				"qits release-request --project qits --repository qits-platform-access-monorepo parity --request qits-platform-access-monorepo-rr-75 -o json",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly (for example no --request when the repository has no open request or more than one, or a --request that fits no request), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Completes: "release-request list", Filled: true,
					Description: "The request: its id as list shows it (qits-ci-service-rr-12), its uuid, or the start of the uuid. Default: the repository's one open request."},
				resolve.ProjectArg,
				resolve.RepositoryArg,
			},
		},
		Reads: true,
		Run:   parity,
	},
	{
		Command: index.Command{
			Command: "release-request comments",
			Summary: "A release request's review threads: comments on the request, each thread either on the request as a whole or anchored to lines of one file. An unresolved thread holds the request's approval back (HTTP 409 THREADS_UNRESOLVED on approve).",
			Notes: []string{
				"Bare, it lists the threads that have comments you have not read yet, with those comments; --include-read lists every thread with every comment. Listing marks every comment it shows as read for you, so the next bare call shows only what is new since. create starts a thread or replies to one, update edits your own comment, resolve and unresolve close and reopen a thread.",
				"Each thread prints its id, whether it is open or resolved, and its anchor (path:start-end, with (outdated) when the lines have changed since), then each comment's author, time, an (edited) mark when it was edited, and its body. -o json prints the service's answer.",
				"Listing is not a pure read: every comment it shows is marked read for you, at the revision it shows. An edit makes the comment unread again.",
				"Without --repository, --request is needed; with --repository and no --request it takes the repository's one open request.",
				"The threads live on qits-release (https://release.qits.<QITS_DOMAIN>/release/api).",
			},
			Examples: []string{
				"qits release-request --project qits comments --request qits-ci-service-rr-12",
				"qits release-request --project qits --repository qits-ci-service comments --include-read",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (the message names the status), or cannot be reached.",
				"Used wrongly (for example neither --repository nor --request, no --request when the repository has no open request or more than one, or a --request that fits no request), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				requestOfComments,
				{Key: "include-read", Options: []string{"--include-read"}, Type: "boolean",
					Description: "List every thread with every comment, read or not. Default: only the threads with comments you have not read, and only those comments."},
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Reads: true,
		Run:   comments,
	},
	{
		Command: index.Command{
			Command: "release-request comments create",
			Summary: "Start a review thread on a release request, or reply to one with --thread.",
			Notes: []string{
				"Reads the payload, a JSON object such as {\"body\":\"...\"}, on stdin and sends it to POST /release/api/repositories/{repoId}/release-requests/{requestId}/threads (a new thread) or to .../threads/{threadId}/comments (a reply). The body is Markdown, and an @name in it tells that principal. You are its author.",
				"--anchor ties a new thread to lines of a file in the request's change; it adds {\"anchor\":{\"path\",\"lineStart\",\"lineEnd\"}} to the payload. Without it the thread is on the request as a whole.",
				"With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema from the service's OpenAPI document (/release/q/openapi) with the required fields named, and exits with 0.",
				"The last one prints the schema: nothing is sent.",
				"--anchor is path:line or path:start:end, lines counted from 1; it only starts a thread, so it cannot go with --thread.",
				"-o json prints the service's answer; the table names the thread and the comment.",
			},
			Examples: []string{
				"echo '{\"body\":\"Why is the timeout 30s here?\"}' | qits release-request --project qits comments create --request qits-ci-service-rr-12 --anchor src/main/App.java:40:44",
				"echo '{\"body\":\"Fixed in the next push.\"}' | qits release-request --project qits comments create --request qits-ci-service-rr-12 --thread 0193a1b2-0000-7000-8000-000000000001",
				"qits release-request comments create </dev/null",
			},
			ExitCodes: []string{
				"The thread is started or the reply filed, or nothing was put in and the schema is printed.",
				"The platform refused (for example your roles, HTTP 403, a request or thread it does not know, HTTP 404, or a payload it does not take, HTTP 400), cannot be reached, or its OpenAPI document does not describe the payload.",
				"Used wrongly (for example a payload that is not a JSON object, --anchor with --thread, or an anchor that is not path:start[:end]), not signed in, or the session ended.",
			},
			Stdin:    "body",
			BodyType: "application/json",
			Args: []index.Arg{
				{Key: "thread", Options: []string{"--thread"}, Type: "string", Label: "thread", Filled: true,
					Description: "Reply to this thread (its id) instead of starting a new one."},
				{Key: "anchor", Options: []string{"--anchor"}, Type: "string", Label: "path:start[:end]",
					Description: "Anchor the new thread to these lines of a file: path:line or path:start:end. Only without --thread. Default: the request as a whole."},
				requestOfComments,
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Run: commentsCreate,
	},
	{
		Command: index.Command{
			Command: "release-request comments update",
			Summary: "Edit one of your comments in a release request's review thread.",
			Notes: []string{
				"Reads the payload, a JSON object such as {\"body\":\"...\"}, on stdin and sends it unchanged to PATCH /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/comments/{commentId}. Only the comment's author may edit it; anybody else gets HTTP 403. The edit counts as a new revision, which the others see as unread.",
				"With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema from the service's OpenAPI document (/release/q/openapi) with the required fields named, and exits with 0.",
				"--thread and --comment are the full ids, as `comments --include-read -o json` shows them.",
			},
			Examples: []string{
				"echo '{\"body\":\"Why is the timeout 60s here?\"}' | qits release-request --project qits comments update --request qits-ci-service-rr-12 --thread 0193a1b2-0000-7000-8000-000000000001 --comment 0193a1b2-0000-7000-8000-000000000002",
			},
			ExitCodes: []string{
				"The comment is edited, or nothing was put in and the schema is printed.",
				"The platform refused (for example not your comment, HTTP 403, a thread or comment it does not know, HTTP 404, or a payload it does not take, HTTP 400), cannot be reached, or its OpenAPI document does not describe the payload.",
				"Used wrongly (for example a payload that is not a JSON object, or no --thread or --comment), not signed in, or the session ended.",
			},
			Stdin:    "body",
			BodyType: "application/json",
			Args: []index.Arg{
				{Key: "thread", Options: []string{"--thread"}, Type: "string", Label: "thread", Required: true,
					Description: "The thread the comment is in (required unless nothing is put in): its id."},
				{Key: "comment", Options: []string{"--comment"}, Type: "string", Label: "comment", Required: true,
					Description: "The comment to edit (required unless nothing is put in): its id."},
				requestOfComments,
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Run: commentsUpdate,
	},
	{
		Command: index.Command{
			Command: "release-request comments resolve",
			Summary: "Resolve a review thread of a release request, so it no longer holds the approval back.",
			Notes: []string{
				"Sends PUT /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/resolved with {\"resolved\":true} and prints the thread that comes back.",
				"A person, the request's project desk, or whoever started the thread may resolve it; anybody else gets HTTP 403.",
			},
			Examples: []string{
				"qits release-request --project qits comments resolve --request qits-ci-service-rr-12 --thread 0193a1b2-0000-7000-8000-000000000001",
			},
			Args: []index.Arg{
				{Key: "thread", Options: []string{"--thread"}, Type: "string", Label: "thread", Required: true,
					Description: "The thread: its id."},
				requestOfComments,
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Run: commentsResolve,
	},
	{
		Command: index.Command{
			Command: "release-request comments unresolve",
			Summary: "Reopen a resolved review thread of a release request; it holds the approval back again.",
			Notes: []string{
				"Sends PUT /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/resolved with {\"resolved\":false} and prints the thread that comes back.",
				"A person, the request's project desk, or whoever started the thread may reopen it; anybody else gets HTTP 403.",
			},
			Examples: []string{
				"qits release-request --project qits comments unresolve --request qits-ci-service-rr-12 --thread 0193a1b2-0000-7000-8000-000000000001",
			},
			Args: []index.Arg{
				{Key: "thread", Options: []string{"--thread"}, Type: "string", Label: "thread", Required: true,
					Description: "The thread: its id."},
				requestOfComments,
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Run: commentsUnresolve,
	},
	{
		Command: index.Command{
			Command: "release-request steps",
			Summary: "List the steps of the project's release requests in the order the platform runs them: what runs now, what runs next, what waits, then the ended ones, newest first.",
			Notes: []string{
				"Every repository of the project by default; --repository, --request and --state narrow it. Live steps are always all listed; --limit caps the ended ones.",
				"Columns: QUEUE (RUNNING; NEXT #n, its place in the scheduler's order, which waits for a target or release memory; WAITING, which waits for something else; STOPPED, which waits on a request that does not move by itself, REJECTED for one; FINISHED), the step's ID (what `step`, `cancel-step` and `rerun-step` take), its REQUEST and REPOSITORY, STEP (phase/step), STATE (with the attempt after a retry: FAILED #2), EXIT (the exit code), TARGET (where it runs), MEMORY MB (release memory held now / asked for), SINCE (when it started, or was queued), TOOK (so far, while it runs; after the slash how long it usually takes), ENDS (when it ended, or ~ the predicted end), REASON (what it waits for; why it failed or was skipped) and JOB (the job that runs it, its worktree and its place: 42474 fold in container; a dash for a step from before jobs).",
				"The last line counts the steps of each group the filters match.",
				"--state takes groups (RUNNING, NEXT, WAITING, STOPPED, FINISHED, and LIVE for the first three) or step states (QUEUED, STARTING, LEASED, RUNNING, ENDING, SUCCEEDED, FAILED, SKIPPED, SUPERSEDED, OWED), comma separated.",
				"The order is the service's, kept as it came: nothing here sorts the rows again.",
				"`qits release-request --project <p> step <id> --logs` shows a step's log; --follow follows a running one.",
			},
			Examples: []string{
				"qits release-request --project qits steps",
				"qits release-request --project qits steps --state LIVE",
				"qits release-request --project qits steps --state NEXT,WAITING",
				"qits release-request --project qits --repository qits-ci-service steps --state FAILED --limit 5",
				"qits release-request --project qits steps --request qits-ci-service-rr-12 -o json",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (for example a --state it does not know, HTTP 400), or cannot be reached.",
				"Used wrongly (for example a --limit outside 1 to 500), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "state", Options: []string{"--state"}, Type: "string", Label: "STATE,...", Offers: []string{"RUNNING", "NEXT", "WAITING", "STOPPED", "FINISHED", "LIVE", "QUEUED", "LEASED", "FAILED"},
					Description: "Only these groups or step states, comma separated: RUNNING, NEXT, WAITING, STOPPED, FINISHED, LIVE, or QUEUED, LEASED, FAILED and the other step states. Default: every live step and the newest ended ones."},
				{Key: "request", Options: []string{"--request"}, Type: "string", Label: "id", Completes: "release-request list", Filled: true,
					Description: "Only the steps of this release request: its id as list shows it (qits-ci-service-rr-12), or its uuid."},
				{Key: "limit", Options: []string{"--limit"}, Type: "integer", Label: "n", Minimum: one, Maximum: most,
					Description: "At most this many ended steps, the newest, from 1 to 500. Live steps are always all listed. Default: the service's, 50."},
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Reads: true,
		Run:   steps,
	},
	{
		Command: index.Command{
			Command: "release-request step",
			Summary: "Show one release step with every field: its place in the queue and what it waits for, its state, exit code and failure, its request, repository, worktree, job and commit, the target and memory, its times and how long it usually takes.",
			Notes: []string{
				"A FAILED step also shows the last lines of its log, enough to see why. --logs prints the whole log instead. --follow prints the log as it is written, until the step ends; a step that waits is followed from its start. Terminal control characters are taken out of every line.",
				"While the step runs, its log comes from its container, page after page. Once the container is gone, the log kept when the step ended is read instead: every step that ended, cancelled ones too, keeps its whole log up to 8 MiB; past that its head, its error lines and its end, a line marking each cut. A step from before qits-4008 keeps only the end of a failed one. --follow prints the kept log once the container is gone, under a line that says so, from after the lines it already printed where it can tell.",
				"The exit code says whether the read worked, not whether the step passed. Read its state.",
				"-o json prints the service's answer; with --logs it adds `log`: the whole text and where it came from (LEASE or STORED).",
				"--follow runs until the step ends or you stop it (Ctrl-C), and the MCP service refuses it: a tool call cannot stream. Use --logs there.",
			},
			Examples: []string{
				"qits release-request --project qits step 104",
				"qits release-request --project qits step 104 --logs",
				"qits release-request --project qits step 104 --follow",
				"qits release-request --project qits step 104 -o json | jq -r .step.state",
			},
			ExitCodes: []string{
				"Done, whatever the step's state. With --follow: the step ended, or the command was stopped.",
				"The platform refused (for example no such step in the project, HTTP 404), or cannot be reached.",
				"Used wrongly (for example a step id that is no number, or --follow with -o json), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "step-id", Position: 1, Type: "string", Label: "step id", Required: true, Completes: "release-request steps",
					Description: "The step: its id, as `steps` shows it."},
				{Key: "logs", Options: []string{"--logs"}, Type: "boolean",
					Description: "Also print the step's whole log."},
				{Key: "follow", Options: []string{"--follow"}, Type: "boolean",
					Description: "Print the step's log as it is written, until the step ends. Not with -o json."},
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Reads: true,
		Run:   step,
	},
	{
		Command: index.Command{
			Command: "release-request cancel-step",
			Summary: "Stop a release step that is queued or running, then show it.",
			Notes: []string{
				"Its lease or command ends, the step FAILS with the failure CANCELLED and your name and --reason in its detail, and the rest of its pipeline is skipped, as for any failed step. The fold's build turns red; `rerun-step` starts it again.",
				"A step that has ended answers HTTP 409, and so does a publish step (staging or publishing artifacts, an automation's publish): it may have pushed part of its output, so it is left to finish.",
				"HTTP 503 means the request's checkout was busy for longer than 15 seconds. Ask again.",
				"-o json prints the step as the service answers it after the cancel.",
			},
			Examples: []string{
				"qits release-request --project qits cancel-step 104",
				"qits release-request --project qits cancel-step 104 --reason \"superseded by a fix\"",
			},
			ExitCodes: []string{
				"The step is cancelled; it is printed.",
				"The platform refused: the step has ended or is a publish step (HTTP 409), the checkout is busy (HTTP 503), there is no such step (HTTP 404), or your roles do not allow it (HTTP 403). Or it cannot be reached.",
				"Used wrongly (for example a step id that is no number), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "step-id", Position: 1, Type: "string", Label: "step id", Required: true, Completes: "release-request steps",
					Description: "The step to stop: its id, as `steps` shows it."},
				{Key: "reason", Options: []string{"--reason"}, Type: "string", Label: "text", Filled: true,
					Description: "Why it is stopped, kept in the step's detail. Default: only who stopped it."},
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Run: cancelStep,
	},
	{
		Command: index.Command{
			Command: "release-request rerun-step",
			Summary: "Run a release step again, at the same commit, then show it.",
			Notes: []string{
				"A step never runs alone, since the steps before it make what it reads: the pipeline that holds it runs again, and every dependency step whose key files did not change is skipped. A fold's step runs the QA phase again (scope QA), an automation's step its automation (AUTOMATION), a release's step its publish phase (PUBLISH), a source branch's step that branch's pipeline (SOURCE). The first line names the scope.",
				"For a red step that was the platform's fault, not the code's: a flaked container, a registry that was down, a target that ran out of memory. To fix the code, push the branch instead: the request folds again and builds the new commit.",
				"On a FAILED request that has not released, its failed `checkout/release commit` step tries the release again at the same fold, as `rerun --phase PUBLISH` does: the request goes back to READY, and no version is stamped twice.",
				"HTTP 409 means the step's pipeline still runs, the step is of an older move of its worktree, or the request is queued or has ended.",
				"The rerun's steps are new steps: `steps --request <id>` lists them.",
			},
			Examples: []string{
				"qits release-request --project qits rerun-step 104",
				"qits release-request --project qits steps --request qits-ci-service-rr-12 --state FAILED",
			},
			ExitCodes: []string{
				"The pipeline runs again; the step is printed.",
				"The platform refused: its pipeline still runs, the step is of an older move, or the request is queued or ended (HTTP 409), there is no such step (HTTP 404), or your roles do not allow it (HTTP 403). Or it cannot be reached.",
				"Used wrongly (for example a step id that is no number), not signed in, or the session ended.",
			},
			Args: []index.Arg{
				{Key: "step-id", Position: 1, Type: "string", Label: "step id", Required: true, Completes: "release-request steps",
					Description: "The step to run again: its id, as `steps` shows it."},
				resolve.ProjectArg,
				resolve.Optional(resolve.RepositoryArg),
			},
		},
		Run: rerunStep,
	},
	{
		Command: index.Command{
			Command: "release-request preparers",
			Summary: "List the release preparers: the one container on each target that runs the short steps of every release request there, such as checkouts, checks and publishes.",
			Notes: []string{
				"Columns: TARGET (the start of its id once the target is gone), STATE (its lease's), MEMORY MB (release memory held now / asked for), LIMIT MB (its container's memory limit), RUNNING and WAITING (how many commands), and NOW / LAST: what it runs, else what waits and why, else what its lease says, else the last command that ended.",
				"It is platform-wide: --project and --repository do not narrow it.",
				"Most commands take about a second, so a list with none running is usual.",
				"Pushing an image runs in a preparer without being listed as a command. One that holds memory with no command is busy with such work.",
			},
			Examples: []string{
				"qits release-request preparers",
				"qits release-request preparers -o json | jq '.preparers[].commands'",
			},
			ExitCodes: []string{
				"Done.",
				"The preparers cannot be read now (HTTP 503), the platform refused, or it cannot be reached.",
				"Used wrongly, not signed in, or the session ended.",
			},
		},
		Reads: true,
		Run:   preparers,
	},
	{
		Command: index.Command{
			Command: "parity list",
			Summary: "List the project's parity: for each mirrored app, its report at its newest release, with the operations it makes that the other app does not.",
			Notes: []string{
				"A row per entry: its status (unmatched, or ignored with the exclusion's reason), the operation, the app that makes it and the one that lacks it, the commit and tickets that introduced it (a dash when they could not be traced), and the actions already taken on it (add or remove with their ticket, ignore with its release request; pending while it runs).",
				"--repository shows one app only; --unmatched leaves the ignored entries out. -o json prints the service's answer whole.",
				"Sends GET /release/api/projects/{projectId}/parity.",
			},
			Examples: []string{
				"qits parity --project qits list",
				"qits parity --project qits list --repository qits-landing-app --unmatched",
				"qits parity --project qits list -o json",
			},
			Args: []index.Arg{
				{Key: "repository", Options: []string{"--repository"}, Type: "string", Label: "repository", Completes: "repositories list",
					Description: "Only this app: its repository name or id. Applied here, not to the json form."},
				{Key: "unmatched", Options: []string{"--unmatched"}, Type: "boolean",
					Description: "Only the unmatched entries; the ignored ones are left out. Not applied to the json form."},
				resolve.ProjectArg,
			},
		},
		Reads: true,
		Run:   parityList,
	},
	{
		Command: index.Command{
			Command: "parity ticket",
			Summary: "File a ticket for an unmatched parity entry, through qits-projects, in the project: --kind add asks to make the operation in the app that lacks it, --kind remove asks to stop making it in the app that makes it. The ticket names the commit and tickets that introduced the interaction.",
			Notes: []string{
				"It prints the ticket's qualified id. Asking again answers the ticket the first call filed, and files nothing.",
				"Sends POST /release/api/projects/{projectId}/parity/tickets.",
			},
			Examples: []string{
				"qits parity --project qits ticket --kind add --provider qits-observability-goservice --operation getMemoryReport --made-by qits-landing-app",
				"qits parity --project qits ticket --kind remove --provider qits-artifacts-goservice --operation getApk --made-by qits-platform-access-monorepo -o json",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (for example no such unmatched entry, HTTP 404, or the same action still running, HTTP 409), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				{Key: "kind", Options: []string{"--kind"}, Type: "string", Label: "add|remove", Enum: []any{"add", "remove"}, Required: true,
					Description: "add: make the operation in the app that lacks it. remove: stop making it in the app that makes it."},
				{Key: "provider", Options: []string{"--provider"}, Type: "string", Label: "service", Required: true, Completes: "parity list", Column: "PROVIDER",
					Description: "The provider service of the operation, as list shows it (qits-observability-goservice)."},
				{Key: "operation", Options: []string{"--operation"}, Type: "string", Label: "operationId", Required: true, Completes: "parity list", Column: "OPERATION",
					Description: "The operation's operationId, as list shows it (getMemoryReport)."},
				{Key: "made-by", Options: []string{"--made-by"}, Type: "string", Label: "repository", Required: true, Completes: "parity list", Column: "MADE BY",
					Description: "The app that makes the operation, by repository name, as list's MADE BY shows it."},
				resolve.ProjectArg,
			},
		},
		Run: parityTicket,
	},
	{
		Command: index.Command{
			Command: "parity ignore",
			Summary: "Ignore an unmatched parity entry, with a reason: the platform commits the exclusion to the release config (.config/qits/release.yml, contracts.mirror.excluded) of the app that lacks the operation, on the maintenance branch maintenance/automations/parity-ignore/<provider>/<operationId>, and puts that branch on the app's release request. The entry reads ignored once that request releases.",
			Notes: []string{
				"Only a person holding qits:admin may ignore an entry: any other caller, every agent included, is refused with HTTP 403. An agent files a ticket instead, or asks a person.",
				"Asking again answers the ignore the first call made. An entry already ignored is HTTP 409.",
				"Sends POST /release/api/projects/{projectId}/parity/ignores.",
			},
			Examples: []string{
				"qits parity --project qits ignore --provider qits-observability-goservice --operation getMemoryReport --made-by qits-landing-app --reason \"the CLI shows no memory report yet\"",
			},
			ExitCodes: []string{
				"Done.",
				"The platform refused (HTTP 403 for anyone but a person holding qits:admin, HTTP 404 for no such unmatched entry, HTTP 409 when it is already ignored or the same ignore still runs), or cannot be reached.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			Args: []index.Arg{
				{Key: "provider", Options: []string{"--provider"}, Type: "string", Label: "service", Required: true, Completes: "parity list", Column: "PROVIDER",
					Description: "The provider service of the operation, as list shows it (qits-observability-goservice)."},
				{Key: "operation", Options: []string{"--operation"}, Type: "string", Label: "operationId", Required: true, Completes: "parity list", Column: "OPERATION",
					Description: "The operation's operationId, as list shows it (getMemoryReport)."},
				{Key: "made-by", Options: []string{"--made-by"}, Type: "string", Label: "repository", Required: true, Completes: "parity list", Column: "MADE BY",
					Description: "The app that makes the operation, by repository name, as list's MADE BY shows it."},
				{Key: "reason", Options: []string{"--reason"}, Type: "string", Label: "text", Required: true,
					Description: "Why the other app does not make the operation: written into the exclusion, at most 500 characters."},
				resolve.ProjectArg,
			},
		},
		Run: parityIgnore,
	},
	{
		Command: index.Command{
			Command: "signing-keys export",
			Summary: "Write the Android signing key to <dir>: qits-android-signing.p12 (a PKCS#12 keystore, alias qits-release) and qits-android-signing.password. Both are created readable by you alone (mode 0600), and an existing file is never overwritten.",
			Notes: []string{
				"The key is handed only to a person who names its fingerprint: type it back when asked, or pass it with --confirm. Every export is recorded with your name. An agent's token is refused.",
				"--out is created when it is missing.",
				"The paths written are printed.",
			},
			Examples: []string{
				"qits signing-keys export --out ~/keys",
				"qits signing-keys export --out ~/keys --confirm 17:AF:43:...",
			},
			ExitCodes: []string{
				"Both files were written.",
				"No key is stored, the fingerprint did not match, a file exists already, the platform refused or --out could not be written.",
				"Used wrongly, not signed in, or the session ended (run `qits login`).",
			},
			NoOutput: true,
			Args: []index.Arg{
				{Key: "out", Options: []string{"--out"}, Type: "string", Label: "dir", Required: true, Path: true,
					Description: "Where the two files are written, created when missing."},
				{Key: "confirm", Options: []string{"--confirm"}, Type: "string", Label: "sha256",
					Description: "The stored key's fingerprint, as `qits signing-keys show` prints it. Without it you are asked to type it."},
			},
		},
		NoMCP:   "it writes secrets to files of the caller's machine",
		Behaves: handwritten.Local,
		Run:     export,
	},
}

// Groups are the texts of the words above the commands.
var Groups = map[string]index.Group{
	"release-request": {
		Summary: "Release requests: the one way to release a repository. list shows them (of the whole project, or of one repository), create asks for a branch to be released, join adds a branch to an open request, move takes one branch off it onto the request queued after it, withdraw ends a request that must not ship, approve lets the fold a request is on go ahead, decline sends it back, regenerate runs one release output again, override lifts the upstream-in-flight gate for one upstream request that is itself still building, and rerun fires one pipeline phase again: QA or PUBLISH re-fire that phase's CI run, DEPLOY redeploys the already-released version, and hold-deploy holds the request's deploy for a person's approval once it releases. relocate moves a request to another node when the one it runs on is full. dependencies shows the dependency bumps a fold carries: every version between the old one and the new one, each with the release request that shipped it and the tickets it names. builds shows the request's history by fold: every commit it folded onto, each with its build verdict, its release, its phases and its build attempts. parity shows the CLI/landing parity report of the request's fold: the operations one app makes and the other does not, and what the fold adds or closes compared with the newest release. comments lists a request's review threads and writes to them.",
		Notes: []string{
			"steps lists the steps of the project's requests in the order the platform runs them: what runs now, what runs next, what waits and why, then the ended ones. step shows one step with its exit code and its log (--logs, or --follow while it runs), cancel-step stops one, and rerun-step runs one again. preparers shows what the containers that run the short steps do now.",
			"A request folds main and its branches into one commit, and the builds of that commit are its gate. States: PENDING (waiting for its builds), READY, RELEASED (the tag is cut, waiting on its remaining gates), FINALIZED (the tag is merged into main, done), REJECTED (a gating build was red), FAILED (the release itself failed), CONFLICTED (the branches do not merge), WITHDRAWN, OBSOLETE (a later request for the repository superseded this one before it finished).",
			"create, join, withdraw, approve and decline print the request's quality gates as the platform sends them: one row per gate (kind, position, state, detail), and, under a gate that is waiting on something specific, one indented line per check it is waiting for (such as the upstream request an upstream-in-flight gate names).",
			"A REJECTED or CONFLICTED request comes back by itself when one of its branches gets a new push. Fix the branch and push; do not open a new request.",
			"When a red step was the platform's fault and not the code's (a flaked container, a registry that was down), run it again with `rerun-step <step id>`: it builds the same commit again. `steps --request <id> --state FAILED` finds the request's red steps, and `step <step id>` shows why one failed. Do not open a new request, and do not withdraw this one. A FAILED request that has not released (its release commit or tag failed) tries the release again at the same fold with `rerun --phase PUBLISH`, or `rerun-step` on its failed `checkout/release commit` step; the platform also retries it by itself.",
			"When one branch alone holds a shared request back (it conflicts, its check is red, it is not ready), move it with `move`: do not force-push it back to main, and do not hold the others. An agent whose own branch blocks a shared request moves it itself.",
			"`withdraw` is only for a request that must not ship: the change is wrong, or nobody wants it any more. WITHDRAWN is final.",
			"approve and decline judge one fold: the request's merged sha. A push that folds the request again leaves the decision behind, and the new fold waits for a decision of its own.",
			"decline is not withdraw. A declined request goes REJECTED and comes back with the next push to one of its branches; WITHDRAWN is final.",
			"A release request carries a list of approval requirements, each naming the roles that may satisfy it: person, agent (an agent of the request's own project) or agent@<project slug>. approve and decline print them, with whether each is satisfied and by whom, before reading the request and again after deciding. A person holding qits:admin may satisfy a requirement admitting person; an agent may satisfy one admitting agent or agent@<its project>, including a requirement on the very request it asked for, unless that requirement excludes the request's own authors. Asserted identity headers, service clients and qits:system are refused (HTTP 403) either way.",
			"--project and --repository may come before or after the command. list, approve and decline work without --repository; approve and decline find the request in the project.",
		},
	},
	"parity": {
		Summary: "CLI/landing feature parity: the operations one of the two mirrored apps (qits-platform-access-monorepo and qits-landing-app) makes and the other does not, from each app's parity report at its newest release. list shows them, ticket files a ticket to add the operation to the app that lacks it or to remove it from the app that makes it, and ignore excludes it from the parity check with a reason.",
		Notes: []string{
			"Parity is reported, never a gate: a release request's own report is `qits release-request parity`.",
			"An entry is named by --provider, --operation and --made-by, as list shows them.",
			"ticket is open to people and agents. ignore is for a person holding qits:admin: it commits the exclusion to the lacking app's .config/qits/release.yml on a maintenance branch and puts that on the app's release request; any other caller is refused (HTTP 403).",
			"Asking again for an action already done answers what the first call did, and does nothing.",
			"--project and --output may come before or after the command.",
		},
	},
	"signing-keys": {
		Summary: "The platform's Android signing key. show names the stored key by its fingerprint, generate makes it once, export writes it to a local directory. The key is never replaced.",
	},
}
