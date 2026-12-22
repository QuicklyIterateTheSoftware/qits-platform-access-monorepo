package artifacts

import "qits.wohlben.eu/qits-platform-access-monorepo/internal/index"

var baselinesPullText = index.Command{
	Command: "artifacts baselines pull",
	Summary: "Put the test baselines the references under <refs> name in place under --root, from the artifacts store.",
	Notes: []string{
		"For every <refs>/<path>.ref (only those whose <path> --include matches, when it is given): a file at <path> with the referenced size and sha-256 is left as it is; otherwise the bytes are downloaded next to it, checked against the reference, and moved into place. One line at the end: N references, D downloaded, S already there.",
		"It never deletes a file: a baseline that no reference names stays where it is.",
		"A 502, 503 or 504, or a request that got no answer, is tried again after 1, 2, 4, 8, 15 and 30 seconds before it fails the file: a short redeploy of the store does not fail the run.",
		"A reference that is malformed, that names a blob the store does not hold (404), or whose blob does not match it is reported by name; the others are still pulled, and the command then exits non-zero listing what failed.",
		"It reads with your own credential: QITS_TOKEN, or the session on a workstation.",
	},
	Examples: []string{
		"qits artifacts baselines pull",
		"qits artifacts baselines pull --root web --include 'src/testing/browser/freezes/**'",
	},
	ExitCodes: []string{
		"Every referenced file is in place.",
		"Refused, and re-running will not help: invalid arguments, a malformed reference, a blob the store does not hold or that does not match its reference, or a 4xx.",
		"Could not ask, or could not be answered: the store unreachable, an I/O failure, or a 5xx. Retrying may help.",
	},
	Args: []index.Arg{
		{Key: "root", Name: "root", Options: []string{"--root"}, Type: "string", Label: "dir", Default: ".", Path: true, Description: "The directory the baselines' paths are relative to. Default: the current directory."},
		{Key: "refs", Name: "refs", Options: []string{"--refs"}, Type: "string", Label: "dir", Default: ".baselines", Description: "Where the references are, relative to --root."},
		{Key: "include", Name: "include", Options: []string{"--include"}, Type: "array", Items: "string", Label: "glob", Raw: true, Description: "Only the references whose baseline path, relative to --root, this glob matches. Repeat it for more. Default: every reference."},
		{Key: "store-repository", Name: "store-repository", Options: []string{"--store-repository"}, Type: "string", Label: "name", Default: "ci-baselines", Description: "The artifacts store's repository the bytes are in."},
		{Key: "verbose", Name: "verbose", Options: []string{"--verbose"}, Type: "boolean", Description: "Also print one line per file downloaded."},
	},
	NoOutput: true,
}

var apkListText = index.Command{
	Command: "artifacts apk list",
	Summary: "List the Android packages in the store, or with --name one package's versions, newest first: its version, version code, size, the SHA-256 of the signing certificate and when it was published.",
	Notes: []string{
		"Without --name: each package with its newest version. An empty store prints a line saying so.",
	},
	Examples: []string{
		"qits artifacts apk list",
		"qits artifacts apk list --name qits-landing-kotlinapp",
		"qits artifacts apk list --name qits-landing-kotlinapp -o json",
	},
	Args: []index.Arg{
		{Key: "name", Name: "name", Options: []string{"--name"}, Type: "string", Label: "apk", Completes: "artifacts apk list", Description: "The package's name, as the list without --name gives it."},
	},
}

var apkDownloadText = index.Command{
	Command: "artifacts apk download",
	Summary: "Download one version of an Android package to <dir>/<name>-<version>.apk, newest version unless --version names one, after checking its SHA-256 against the digest the store lists.",
	Notes: []string{
		"A file whose digest differs is not kept.",
		"--out is created when it is missing; an apk already there under the same name is replaced.",
		"The path written is printed.",
	},
	Examples: []string{
		"qits artifacts apk download --name qits-landing-kotlinapp --out ~/Downloads",
		"qits artifacts apk download --name qits-landing-kotlinapp --version 2026.1218.101500 --out .",
	},
	ExitCodes: []string{
		"The apk was written and its digest matched.",
		"The package or version is unknown, the download failed, the digest differs or --out could not be written.",
		"Used wrongly, not signed in, or the session ended (run `qits login`).",
	},
	Args: []index.Arg{
		{Key: "name", Name: "name", Options: []string{"--name"}, Type: "string", Label: "apk", Required: true, Completes: "artifacts apk list", Description: "The package's name, as `qits artifacts apk list` gives it."},
		{Key: "version", Name: "version", Options: []string{"--version"}, Type: "string", Completes: "artifacts apk list", Description: "The version to download. Default: the newest."},
		{Key: "out", Name: "out", Options: []string{"--out"}, Type: "string", Label: "dir", Required: true, Path: true, Description: "Where the apk is written, created when missing."},
	},
	NoOutput: true,
}

var fetchDeployedPactsText = index.Command{
	Command: "artifacts fetch deployed-pacts",
	Summary: "Download the consumer pacts a provider has to keep honouring: for each consumer version that is deployed or kept as a rollback target, the pact package it was built against.",
	Notes: []string{
		"qits-maintenance names the packages (GET /maintenance/api/deployed-pacts); each one's jar comes from qits-artifacts' hosted maven repository, and its pacts/*_<provider>.json files are written to <out>/<consumer repository>/<pact version>/. One line per pact: `fetched <consumer> pact <version> for deployed <v1>, <v2>`, then the count.",
		"--out is created when it is missing. A consumer version's directory is replaced as a whole; one the platform no longer names is left as it is, so give a fresh --out to get exactly what serves now.",
		"No deployed consumer is not an error: --out is created and the command says so.",
		"In a CI step the run's token (QITS_TOKEN) reads both services; elsewhere the session or the workspace's token does.",
		"-o json prints qits-maintenance's answer with `files` (the paths written) on each pact and `out`.",
	},
	Examples: []string{
		"qits artifacts fetch deployed-pacts --provider qits-projects-service --out target/deployed-pacts",
		"qits artifacts fetch deployed-pacts --provider qits-projects-service --out /tmp/pacts -o json",
	},
	ExitCodes: []string{
		"Every named pact was written, or no consumer of the provider is deployed.",
		"qits-maintenance refused (503: qits-deployments cannot say what serves), a jar could not be downloaded, a jar holds no pacts/*_<provider>.json, or --out could not be written.",
		"Used wrongly, not signed in, or the session ended (run `qits login`).",
	},
	Args: []index.Arg{
		{Key: "provider", Name: "provider", Options: []string{"--provider"}, Type: "string", Label: "repository", Required: true, Description: "The provider's repository name, as its pact packages name it: qits-projects-service."},
		{Key: "out", Name: "out", Options: []string{"--out"}, Type: "string", Label: "dir", Required: true, Path: true, Description: "Where the pacts are written, created when missing."},
	},
}

// Groups describe the words above the commands.
var Groups = map[string]index.Group{
	"artifacts baselines": {Summary: "Test baselines kept in the artifacts store instead of git: screenshots and frozen pages a test run compares against. git keeps one reference per baseline, <refs>/<path>.ref, in a tree of its own that mirrors the baselines' paths (by default .baselines/), holding the file's sha-256 and size; the bytes live in the store's ci-baselines repository.", Notes: []string{
		"A release uploads the baselines and writes the references; pull puts the files the references name in place.",
		"A reference is exactly one line: sha256:<64 lowercase hex> <size in bytes>.",
		"--include is a glob relative to --root, with / between directories, * and ? stay inside one directory, ** crosses directories, {a,b} is either. **/x/** needs at least one directory before x, so it does not match x/ at the root itself.",
	}},
	"artifacts apk":   {Summary: "The Android packages in the artifacts store. list names them, or one package's versions; download writes one version to a local directory."},
	"artifacts fetch": {Summary: "Write published artifacts to a local directory. deployed-pacts: the consumer pacts a provider has to keep honouring, one per consumer version that is deployed or kept for a rollback."},
}
