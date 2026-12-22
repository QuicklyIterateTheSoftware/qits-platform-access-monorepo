package toggles

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

var listText = index.Command{
	Command: "toggles list",
	Summary: "List every declared toggle, sorted as the service answers: its slug, its declared default, its rules' version and how many rules it has, when a deployed consumer's pact last used it, and the removal ticket filed once none has for three days.",
	Examples: []string{
		"qits toggles list",
		"qits toggles list -o json",
	},
	Method: "GET", Path: "/toggles/api/toggles",
}

var showText = index.Command{
	Command: "toggles show",
	Summary: "Show one toggle: its description, declared default, version and usage, and its rules in the order they are tried.",
	Notes: []string{
		"A slug no declaration names is HTTP 404.",
	},
	Examples: []string{
		"qits toggles show toggles-smoke",
		"qits toggles show toggles-smoke -o json",
	},
	Method: "GET", Path: "/toggles/api/toggles/{slug}",
	Args: []index.Arg{
		{Key: "slug", In: "path", Name: "slug", Position: 1, Type: "string", Required: true, Completes: "toggles list", Description: "The toggle's slug, as the list names it."},
	},
}

var setRulesText = index.Command{
	Command: "toggles set-rules",
	Summary: "Replace one toggle's ordered rules.",
	Notes: []string{
		"Reads {\"version\":<n>,\"rules\":[...]} on stdin and sends it unchanged to PUT /toggles/api/toggles/{slug}/rules. version is the toggle's version as it was read; a rule is {\"kind\":\"USER\"|\"TIME\"|\"STATIC\",\"value\":true|false,\"userSubjects\":[...],\"afterInstant\":\"<instant>\"}, and exactly one STATIC rule comes last. Prints the toggle as it is now, with its new version.",
		"The second and third example edit the rules as they are: show prints version and rules in the shape set-rules takes.",
		"A USER rule's userSubjects are bearer subjects: a person's is their subject id, which `qits users subjects` lists; an agent's is its tok-... id.",
		"Refusals: 400 rules the service does not take (it names the rule's position), 403 a caller without qits:admin or qits:desk-admin, 404 an unknown slug, 409 the rules changed since that version was read: show the toggle again and resend with its version.",
	},
	Examples: []string{
		"qits toggles set-rules toggles-smoke </dev/null",
		"qits toggles show toggles-smoke -o json | jq '{version, rules}' > rules.json",
		"qits toggles set-rules toggles-smoke < rules.json",
		"echo '{\"version\":3,\"rules\":[{\"kind\":\"STATIC\",\"value\":true}]}' | qits toggles set-rules toggles-smoke",
	},
	ExitCodes: []string{
		"The rules are replaced, or nothing was put in and the body is described.",
		"The platform refused (HTTP 400, 403, 404 or 409, with the service's own sentence), or cannot be reached.",
		"Used wrongly (for example a body that is not a JSON object), not signed in, or the session ended.",
	},
	Method: "PUT", Path: "/toggles/api/toggles/{slug}/rules",
	BodyType: "application/json", Stdin: "body",
	Args: []index.Arg{
		{Key: "slug", In: "path", Name: "slug", Position: 1, Type: "string", Required: true, Completes: "toggles list", Description: "The toggle's slug, as the list names it."},
	},
}

// Groups describe the words above the commands.
var Groups = map[string]index.Group{
	"toggles": {Summary: "The platform's feature toggles in qits-toggles: list them, show one with its ordered rules, and replace a toggle's rules. A toggle is declared in the code of qits-toggles-goservice and nowhere else, so there is no create and no delete here.", Notes: []string{
		"Rules are tried in order and the first that matches decides: USER (the caller, or the user a service acts for, is one of userSubjects), TIME (now is after afterInstant), and STATIC, which always matches and is always the last.",
	}},
}
