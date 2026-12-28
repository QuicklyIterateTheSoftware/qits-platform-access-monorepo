package main

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/machine"
)

// The estate: a wrapper with the submodules parts/svc, which has one of its own
// (webui), and parts/lib. home/repos/work/wrap is the clone.

const clone = "home/repos/work/wrap"

func bare(m *machine.Machine, name string, files map[string]string) {
	at := "home/repos/host/" + name + ".git"
	m.Write(at+"/x", "", 0o600)
	m.Git(at, "init", "-q", "--bare", "-b", "main", ".")
	m.Git("home/repos/host", "clone", "-q", name+".git", "../seed/"+name)
	for file, text := range files {
		m.Write("home/repos/seed/"+name+"/"+file, text, 0o644)
	}
	commitAll(m, name, "one")
}

// commitAll commits and pushes what the seed clone of the repository holds.
func commitAll(m *machine.Machine, name, message string) {
	seed := "home/repos/seed/" + name
	m.Git(seed, "add", "-A")
	m.Git(seed, "commit", "-q", "--allow-empty", "-m", message)
	m.Git(seed, "push", "-q", "origin", "HEAD:refs/heads/main")
}

func addSubmodule(m *machine.Machine, in, name, path string) {
	seed := "home/repos/seed/" + in
	m.Git(seed, "submodule", "--quiet", "add", "--name", name, "../"+name+".git", path)
	m.Git(seed, "config", "-f", ".gitmodules", "submodule."+name+".ignore", "all")
	m.Git(seed, "config", "-f", ".gitmodules", "submodule."+name+".update", "merge")
	commitAll(m, in, "add "+name)
}

func estate(m *machine.Machine) {
	m.Env["PATH"] += ":/usr/bin:/bin"
	m.Env["GIT_AUTHOR_NAME"], m.Env["GIT_AUTHOR_EMAIL"], m.Env["GIT_COMMITTER_NAME"], m.Env["GIT_COMMITTER_EMAIL"] = "a", "a@b", "a", "a@b"
	m.Write("home/.gitconfig", "[protocol \"file\"]\n\tallow = always\n[advice]\n\tdetachedHead = false\n", 0o644)
	bare(m, "webui", map[string]string{"index.html": "1"})
	bare(m, "svc", map[string]string{"main.go": "1"})
	addSubmodule(m, "svc", "webui", "src/webui")
	bare(m, "lib", map[string]string{"lib.go": "1"})
	bare(m, "wrap", map[string]string{"README": "1", ".gitignore": "ignored\n"})
	addSubmodule(m, "wrap", "svc", "parts/svc")
	addSubmodule(m, "wrap", "lib", "parts/lib")
	m.Git("home/repos/host", "clone", "-q", "--recurse-submodules", "wrap.git", "../work/wrap")
	m.Git(clone, "submodule", "foreach", "-q", "--recursive", "git switch -q main")
}

// heads says where each repository of the clone is, and what is changed.
func heads(m *machine.Machine) string {
	out := ""
	for _, dir := range []string{"", "/parts/svc", "/parts/svc/src/webui", "/parts/lib", "/parts/new"} {
		if _, err := os.Stat(m.Path(clone + dir + "/.git")); err != nil || strings.Contains(m.Read(clone+dir+"/.git"), "gone") {
			out += dir + " none\n"
			continue
		}
		out += fmt.Sprintln(dir, m.Git(clone+dir, "log", "-1", "--format=%s %D"), m.Git(clone+dir, "status", "--porcelain", "--ignore-submodules=all"))
	}
	return out + m.Git(clone, "worktree", "list") + "\n" + m.Git(clone, "branch", "-a")
}

// release changes the webui and releases the wrapper with it.
func release(m *machine.Machine, version string) {
	change(m, "webui", "index.html", version)
	m.Git("home/repos/seed/svc/src/webui", "pull", "-q", "origin", "main")
	commitAll(m, "svc", "bump "+version)
	m.Git("home/repos/seed/wrap/parts/svc", "pull", "-q", "origin", "main")
	m.Git("home/repos/seed/wrap", "add", "parts/svc")
	commitAll(m, "wrap", "bump "+version)
	m.Git("home/repos/seed/wrap", "tag", version)
	m.Git("home/repos/seed/wrap", "push", "-q", "origin", version)
	m.Answers["GET /events/api/events"] = `200 {"events":[{"name":"ReleaseRequestStateChanged","payload":"{\"repoName\":\"wrap\",\"version\":\"` + version + `\",\"state\":\"FINALIZED\"}"}]}`
}

func change(m *machine.Machine, name, file, text string) {
	m.Write("home/repos/seed/"+name+"/"+file, text, 0o644)
	commitAll(m, name, "change "+text)
}

const item = "home/repos/work/worktrees/qits-7"

// uuid is the item's technical id, which a person may still type.
const uuid = "01a2a261-de6e-72d5-9188-3e46b9c7d63d"

// platformOf answers for the item qits-7.
func platformOf(m *machine.Machine, status, deliveries string) {
	m.Answers["GET /projects/api/work/qits-7"] = `200 {"id":"u-7","qualifiedId":"qits-7","archetype":"TICKET","projectId":"p","projectSlug":"qits","repositoryId":"r-svc","repositoryName":"svc","status":"` + status + `","assignee":""}`
	m.Answers["GET /projects/api/work/"+uuid] = m.Answers["GET /projects/api/work/qits-7"]
	m.Answers["PATCH /projects/api/work/qits-7"] = `200 {"assignee":"dev","assigneeType":"AGENT","assigneeId":"a"}`
	m.Answers["GET /workspaces/api/agents/me"] = `200 {"id":"a","name":"dev"}`
	m.Answers["GET /githost/api/projects/qits/repositories"] = `200 {"entries":[{"repository":{"id":"r-svc","name":"svc"}},{"repository":{"id":"r-lib","name":"lib"}},{"repository":{"id":"r-wrap","name":"wrap"}}]}`
	m.Answers["GET /release/api/branch-deliveries"] = `200 {"deliveries":[` + deliveries + `]}`
	m.Answers["GET /release/api/repositories/svc/release-requests/svc-rr-1/commits"] = `200 {"commits":[]}`
	for _, repository := range []string{"svc", "lib", "wrap"} {
		m.Answers["GET /githost/api/repositories/r-"+repository+"/branches"] = `200 {"branches":[{"name":"main"}]}`
	}
}

func delivery(repository, step, changed string) string {
	return fmt.Sprintf(`{"repository":%q,"projectSlug":"qits","step":%q,"changedAt":%q,"qualifiedId":"%[1]s-rr-1"}`, repository, step, changed)
}

func worktrees(m *machine.Machine) {
	estate(m)
	signedIn(m)
	m.Env["QITS_WORKTREE_CHECKOUT"] = "<root>/" + clone
	m.Env["MAVEN_OPTS"] = "-Xmx1g -Dmaven.repo.local=<root>/home/shared-m2"
	m.Write("home/shared-m2/x", "", 0o644)
	platformOf(m, "IMPLEMENTING", "")
}

const ofNodes = "home/repos/work/worktrees/nodes-33"

// manyProjects has the checkout of the project nodes beside that of the own project, which is wrap here.
func manyProjects(m *machine.Machine) {
	worktrees(m)
	bare(m, "agent", map[string]string{"agent.go": "1"})
	bare(m, "nodes-nodes", map[string]string{"README": "1"})
	addSubmodule(m, "nodes-nodes", "agent", "parts/agent")
	m.Git("home/repos/host", "clone", "-q", "--recurse-submodules", "nodes-nodes.git", "../work/nodes")
	m.Env["QITS_WORKTREE_WRAPPER"] = "wrap-wrap"
	nodesItem(m, "IMPLEMENTING")
}

func nodesItem(m *machine.Machine, status string) {
	m.Answers["GET /projects/api/work/nodes-33"] = `200 {"id":"u-33","qualifiedId":"nodes-33","archetype":"TICKET","projectId":"n","projectSlug":"nodes","repositoryId":"r-agent","repositoryName":"agent","status":"` + status + `","assignee":""}`
	m.Answers["PATCH /projects/api/work/nodes-33"] = `200 {"assignee":"dev","assigneeType":"AGENT","assigneeId":"a"}`
	m.Answers["GET /githost/api/projects/nodes/repositories"] = `200 {"entries":[{"repository":{"id":"r-agent","name":"agent"}},{"repository":{"id":"r-nodes","name":"nodes-nodes"}}]}`
	m.Answers["GET /githost/api/repositories/r-agent/branches"] = `200 {"branches":[]}`
}

// ownProject makes qits-7 an item of the project wrap.
func ownProject(m *machine.Machine) {
	m.Answers["GET /projects/api/work/qits-7"] = strings.Replace(m.Answers["GET /projects/api/work/qits-7"], `"projectSlug":"qits"`, `"projectSlug":"wrap"`, 1)
	m.Answers["GET /githost/api/projects/wrap/repositories"] = m.Answers["GET /githost/api/projects/qits/repositories"]
}

// lookAtNodes is what is in the folder of nodes-33, which repository each is of, and where the own checkout is.
func lookAtNodes(m *machine.Machine) string {
	out := heads(m)
	for _, name := range []string{"nodes-nodes", "agent", "wrap-wrap"} {
		if _, err := os.Stat(m.Path(ofNodes + "/" + name)); err == nil {
			out += "\n" + name + ": " + m.Git(ofNodes+"/"+name, "remote", "get-url", "origin") + " " + m.Git(ofNodes+"/"+name, "branch", "--show-current")
		}
	}
	return out
}

// lookAtItem is what is in the item's folder, and the clone's state.
func lookAtItem(m *machine.Machine) string {
	out := heads(m)
	for _, name := range []string{"wrap", "svc", "lib", ".m2/repository"} {
		if entries, err := os.ReadDir(m.Path(item + "/" + name)); err == nil {
			out += "\n" + name + ":"
			for _, entry := range entries {
				out += " " + entry.Name()
			}
		}
	}
	return out
}

func commitIn(m *machine.Machine, dir, file string) string {
	m.Write(dir+"/"+file, "x", 0o644)
	m.Git(dir, "add", "-A")
	m.Git(dir, "commit", "-q", "-m", file)
	return m.Git(dir, "rev-parse", "HEAD")
}

var gitScenes = []machineScene{
	{name: "checkout sync", setup: estate, look: heads, steps: []machineStep{
		{"", "checkout sync --path repos/work/wrap/parts", 0, "0 moved, 0 new, 0 skipped, 4 up to date"},
		{"", "checkout sync --path repos/work/wrap", 0, "parts/svc/src/webui  +1 commit"},
		{"", "checkout sync --path repos/work/wrap", 0, "parts/new  new"},
		{"", "checkout sync --path repos/work/wrap", 1, "parts/lib  skipped: tracked changes (lib.go)"},
		{"", "checkout sync --path repos/work/wrap", 1, "1 local commit ahead, 1 behind"},
		{"", "checkout sync --path repos/work/wrap", 1, "skipped: on other"},
		{"", "checkout sync --path repos/work/wrap", 1, "skipped: detached"},
		{"", "checkout sync --path repos/work/wrap", 1, "fast-forward refused"},
		{"", "checkout sync --path repos/work/wrap", 1, "broken gitdir pointer"},
		{"", "checkout sync --path repos/work/wrap", 2, "detached at the tag 2026.1.1"},
		{"", "checkout sync --path .", 2, "is not in a Git repository"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) { change(m, "webui", "index.html", "2"); change(m, "wrap", "README", "2") },
		2: func(m *machine.Machine) {
			bare(m, "new", map[string]string{"new.go": "1"})
			addSubmodule(m, "wrap", "new", "parts/new")
			m.Write(clone+"/untracked", "x", 0o644)
		},
		3: func(m *machine.Machine) {
			change(m, "lib", "lib.go", "2")
			m.Write(clone+"/parts/lib/lib.go", "mine", 0o644)
		},
		4: func(m *machine.Machine) { m.Git(clone+"/parts/lib", "commit", "-qam", "mine") },
		5: func(m *machine.Machine) { m.Git(clone+"/parts/svc", "switch", "-q", "-c", "other") },
		6: func(m *machine.Machine) { m.Git(clone+"/parts/new", "checkout", "-q", "--detach") },
		7: func(m *machine.Machine) { change(m, "wrap", "untracked", "theirs") },
		8: func(m *machine.Machine) { m.Write(clone+"/parts/new/.git", "gitdir: ../../gone\n", 0o644) },
		9: func(m *machine.Machine) {
			m.Write(clone+"/parts/new/.git", "gitdir: ../../.git/modules/new\n", 0o644)
			m.Git(clone, "checkout", "-q", "--detach")
			m.Git(clone, "tag", "2026.1.1")
		},
	}},
	{name: "checkout-daemon", setup: func(m *machine.Machine) { estate(m); signedIn(m) }, look: heads, steps: []machineStep{
		{"", "checkout-daemon --once --path repos/work/wrap", 2, "Pass --repository <name>"},
		{"", "checkout-daemon --once --path repos/work/wrap --repository wrap", 0, "nothing is released yet"},
		{"", "checkout-daemon --once --path repos/work/wrap --repository wrap", 0, "at 2026.1.2"},
		{"", "checkout-daemon --once --path repos/work/wrap --repository wrap", 0, "already at 2026.1.2"},
		{"", "checkout-daemon --once --path repos/work/wrap --repository wrap", 1, "changes in the submodule"},
		{"", "checkout-daemon --once --path repos/work/wrap --repository wrap", 1, "that no branch or tag holds"},
		{"", "checkout-daemon --once --path repos/work/wrap --repository wrap", 0, "at 2026.1.3"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) { m.Answers["GET /events/api/events"] = `200 {"events":[]}` },
		2: func(m *machine.Machine) { release(m, "2026.1.2") },
		4: func(m *machine.Machine) {
			release(m, "2026.1.3")
			m.Write(clone+"/parts/svc/src/webui/index.html", "mine", 0o644)
			m.Write(clone+"/parts/lib/lib.go", "mine", 0o644)
			m.Write(clone+"/parts/lib/untracked", "mine", 0o644)
		},
		5: func(m *machine.Machine) {
			m.Git(clone+"/parts/lib", "checkout", "-q", "lib.go")
			m.Git(clone+"/parts/svc/src/webui", "commit", "-qam", "mine")
		},
		6: func(m *machine.Machine) { m.Git(clone+"/parts/svc/src/webui", "branch", "mine") },
	}},
	{name: "worktree", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree show qits-7", 0, "none for qits-7"},
		{"", "worktree take qits-7 --repo lib", 0, "qits-7 is now assigned to dev"},
		{"", "worktree take qits-7", 0, "reused, on ticket/qits-7"},
		{"", "worktree show qits-7", 0, "-Dmaven.repo.local.tail="},
		{"", "worktree remove qits-7 --repo svc", 1, "One step failed"},
		{"", "worktree remove qits-7", 1, "removed"},
		{"", "worktree remove qits-7 --repo nothing", 0, "not there"},
		{"", "worktree create qits-7 --repo svc --repo nope", 1, "created on ticket/qits-7 from the existing local branch"},
		{"", "worktree create qits-7", 0, "reused, on ticket/qits-7"},
		{"", "worktree drop-artifact qits-7 a.b:c:1", 0, "dropped"},
		{"", "worktree drop-artifact qits-7 a.b:c", 0, "dropped"},
		{"", "worktree drop-artifact qits-7 a.b:c", 0, "nothing to drop"},
		{"", "worktree drop-artifact qits-7 ../x:c", 2, "is not a usable part"},
		{"", "worktree drop-artifact qits-7 x", 2, "Name the artifact"},
		{"", "worktree remove ../qits-7", 2, "qualified id"},
		{"", "worktree remove qits-7 --repo ../x", 2, "is not a repository name"},
	}, before: map[int]func(*machine.Machine){
		4: func(m *machine.Machine) { m.Write(item+"/svc/new", "x", 0o644) },
		9: func(m *machine.Machine) {
			for _, version := range []string{"1", "2"} {
				m.Write(item+"/.m2/repository/a/b/c/"+version+"/x.jar", "x", 0o644)
			}
		},
	}},
	{name: "worktree from a branch on origin", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo svc", 0, "from origin/ticket/qits-7"},
		{"", "worktree create qits-7 --repo svc", 0, "created on ticket/qits-7"},
		{"", "worktree create qits-7 --repo svc", 1, "is a worktree on other, not ticket/qits-7"},
		{"", "worktree create qits-7 --repo lib", 1, "is there and is not a worktree"},
		{"", "worktree remove qits-7", 1, "is not a worktree; nothing was removed"},
	}, before: map[int]func(*machine.Machine){
		0: func(m *machine.Machine) {
			m.Git("home/repos/seed/svc", "push", "-q", "origin", "HEAD:refs/heads/ticket/qits-7")
		},
		1: func(m *machine.Machine) { m.Remove(item + "/svc") }, // by hand
		2: func(m *machine.Machine) { m.Git(item+"/svc", "switch", "-q", "-c", "other") },
		3: func(m *machine.Machine) { m.Write(item+"/lib/x", "", 0o644) },
	}},
	{name: "worktree by the uuid", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree take " + uuid, 0, "worktrees/qits-7/svc  created on ticket/qits-7"},
		{"", "worktree create " + uuid, 0, "reused, on ticket/qits-7"}, // the repository has no name: only the wrapper's
		{"", "worktree finish " + uuid, 0, "removed"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) {
			m.Answers["GET /projects/api/work/"+uuid] = strings.Replace(m.Answers["GET /projects/api/work/"+uuid], `"repositoryName":"svc"`, `"repositoryName":null`, 1)
		},
		2: func(m *machine.Machine) { platformOf(m, "DONE", "") },
	}},
	{name: "worktree, origin does not answer", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo svc", 0, "the fetch of main failed"},
	}, before: map[int]func(*machine.Machine){0: func(m *machine.Machine) { os.Rename(m.Path("home/repos/host"), m.Path("home/repos/gone")) }}},
	{name: "worktree refusals", setup: worktrees, steps: []machineStep{
		{"", "worktree take qits-7", 1, "is assigned to other, not to dev"},
		{"", "worktree take qits-7", 1, "is assigned to dev (somebody else of that name), not to dev"},
		{"", "worktree take qits-7", 1, "went to other first"},
		{"", "worktree take qits-7 --from other", 0, "qits-7 is now assigned to dev"},
		{"", "worktree take qits-7 --from old", 0, "qits-7 is now assigned to dev"}, // a name without an id
		{"", "worktree take qits-7 --from old", 1, "is assigned to third now, not to old"},
		{"", "worktree take qits-7", 2, "does not know this caller"},
		{"", "worktree create qits-7", 2, "only a ticket or an epic"},
		{"", "worktree create qits-9", 1, "HTTP 404"},
		{"", "worktree show qits-7", 2, "is turned off here"},
		{"", "worktree show qits-7", 2, "it has no .git"},
		{"", "worktree show qits-7", 2, "Name the checkout"},
	}, before: map[int]func(*machine.Machine){
		0: func(m *machine.Machine) {
			m.Answers["GET /projects/api/work/qits-7"] = strings.Replace(m.Answers["GET /projects/api/work/qits-7"], `"assignee":""`, `"assignee":"other","assigneeType":"USER","assigneeId":"u"`, 1)
		},
		1: func(m *machine.Machine) { // a user has the agent's name
			platformOf(m, "REFINED", "")
			m.Answers["GET /projects/api/work/qits-7"] = strings.Replace(m.Answers["GET /projects/api/work/qits-7"], `"assignee":""`, `"assignee":"dev","assigneeType":"USER","assigneeId":"u"`, 1)
		},
		2: func(m *machine.Machine) {
			platformOf(m, "REFINED", "")
			m.Answers["PATCH /projects/api/work/qits-7"] = `200 {"assignee":"other","assigneeType":"AGENT","assigneeId":"b"}`
		},
		3: func(m *machine.Machine) {
			platformOf(m, "REFINED", "")
			m.Answers["GET /projects/api/work/qits-7"] = strings.Replace(m.Answers["GET /projects/api/work/qits-7"], `"assignee":""`, `"assignee":"other","assigneeType":"USER","assigneeId":"u"`, 1)
		},
		4: func(m *machine.Machine) {
			m.Answers["GET /projects/api/work/qits-7"] = strings.Replace(m.Answers["GET /projects/api/work/qits-7"], `"assignee":"other","assigneeType":"USER","assigneeId":"u"`, `"assignee":"old"`, 1)
		},
		5: func(m *machine.Machine) {
			m.Answers["GET /projects/api/work/qits-7"] = strings.Replace(m.Answers["GET /projects/api/work/qits-7"], `"assignee":"old"`, `"assignee":"third"`, 1)
		},
		6: func(m *machine.Machine) { m.Answers["GET /workspaces/api/agents/me"] = `404 {}` },
		7: func(m *machine.Machine) {
			m.Answers["GET /projects/api/work/qits-7"] = `200 {"qualifiedId":"qits-7","archetype":"FEATURE"}`
		},
		9: func(m *machine.Machine) { m.Env["QITS_WORKTREE_COMMANDS"] = " Off" },
		10: func(m *machine.Machine) {
			m.Env["QITS_WORKTREE_COMMANDS"], m.Env["QITS_WORKTREE_CHECKOUT"], m.Env["QITS_WORKTREE_WRAPPER"] = "", "", "no-such-wrapper"
		},
		11: func(m *machine.Machine) { m.Env["QITS_WORKTREE_WRAPPER"] = "" },
	}},
	// A standing agent holds items of every project (qits-5421). Its checkouts are beside each other, and its own is wrap's.
	{name: "worktree of another project's item", setup: manyProjects, look: lookAtNodes, steps: []machineStep{
		{"", "worktree take nodes-33", 0, "worktrees/nodes-33/agent  created on ticket/nodes-33 from origin/main"},
		{"", "worktree create nodes-33", 0, "worktrees/nodes-33/nodes-nodes  reused, on ticket/nodes-33"},
		{"", "worktree show nodes-33", 0, "nodes-nodes  "},
		{"", "worktree finish nodes-33", 1, "agent: 1 commit(s) the platform does not hold on ticket/nodes-33"},
		{"", "worktree finish nodes-33", 0, "removed"},
		{"", "worktree create nodes-33 --repo agent", 0, "worktrees/nodes-33/nodes-nodes  created on ticket/nodes-33"},
		{"", "worktree drop-artifact nodes-33 a.b:c", 0, "nothing to drop"},
		{"", "worktree remove nodes-33", 0, "removed"},
		{"", "worktree take qits-7", 0, "worktrees/qits-7/wrap-wrap  created on ticket/qits-7"},
		{"", "worktree create nodes-33 --repo agent --checkout repos/work/wrap", 1, "declares no submodule agent"},
		{"", "worktree take nodes-33", 2, "The item is of the project nodes, and there is no checkout of it at "},
	}, before: map[int]func(*machine.Machine){
		3: func(m *machine.Machine) { nodesItem(m, "DONE"); commitIn(m, ofNodes+"/agent", "e") },
		4: func(m *machine.Machine) {
			head := m.Git(ofNodes+"/agent", "rev-parse", "HEAD")
			m.Answers["GET /githost/api/repositories/r-agent/branches"] = `200 {"branches":[{"name":"ticket/nodes-33"}]}`
			m.Answers["GET /githost/api/repositories/r-agent/commits"] = `200 {"commits":[{"hash":"` + head + `"}]}`
			m.Answers["GET /release/api/branch-deliveries"] = `200 {"deliveries":[{"repository":"agent","projectSlug":"nodes","step":"LIVE","changedAt":"x"}]}`
		},
		8: func(m *machine.Machine) { platformOf(m, "IMPLEMENTING", ""); ownProject(m) },
		9: func(m *machine.Machine) { nodesItem(m, "IMPLEMENTING") },
		10: func(m *machine.Machine) {
			os.Rename(m.Path("home/repos/work/nodes"), m.Path("home/repos/work/gone"))
			delete(m.Answers, "PATCH /projects/api/work/nodes-33") // it is not taken either
		},
	}},
	{name: "worktree of another project's item, with --checkout", setup: manyProjects, look: lookAtNodes, steps: []machineStep{
		{"", "worktree create nodes-33 --checkout repos/work/nodes", 0, "worktrees/nodes-33/nodes-nodes  created on ticket/nodes-33"},
		{"", "worktree create nodes-33", 0, "worktrees/nodes-33/nodes-nodes  reused, on ticket/nodes-33"},
	}},
	// No PATCH is answered until the last step: what is refused is not taken.
	{name: "worktree take, refused before the item is taken", setup: manyProjects, look: lookAtNodes, steps: []machineStep{
		{"", "worktree take nodes-33", 2, "is no checkout of its wrapper nodes-nodes: its origin is svc. Nothing was changed."},
		{"", "worktree take nodes-33", 2, "its origin is not known. Nothing was changed."},
		{"", "worktree take nodes-33", 1, "worktrees/nodes-33/wrap-wrap, under the name of another repository. Nothing was changed."},
		{"", "worktree take nodes-33 --checkout repos/work/nodes", 1, "under the name of another repository"},
		{"", "worktree take nodes-33", 0, "worktrees/nodes-33/nodes-nodes  reused, on ticket/nodes-33"},
	}, before: map[int]func(*machine.Machine){
		0: func(m *machine.Machine) {
			delete(m.Answers, "PATCH /projects/api/work/nodes-33")
			os.Rename(m.Path("home/repos/work/nodes"), m.Path("home/repos/work/kept"))
			m.Git("home/repos/host", "clone", "-q", "svc.git", "../work/nodes")
		},
		1: func(m *machine.Machine) { m.Git("home/repos/work/nodes", "remote", "remove", "origin") },
		2: func(m *machine.Machine) { // as the CLI of before left it
			os.RemoveAll(m.Path("home/repos/work/nodes"))
			os.Rename(m.Path("home/repos/work/kept"), m.Path("home/repos/work/nodes"))
			m.Git("home/repos/work/nodes", "worktree", "add", "-q", "-b", "ticket/nodes-33", m.Path(ofNodes+"/wrap-wrap"))
		},
		4: func(m *machine.Machine) {
			m.Git("home/repos/work/nodes", "worktree", "move", m.Path(ofNodes+"/wrap-wrap"), m.Path(ofNodes+"/nodes-nodes"))
			nodesItem(m, "IMPLEMENTING")
		},
	}},
	{name: "worktree of an item that somebody else took", setup: worktrees, steps: []machineStep{
		{"", "worktree take qits-7", 1, "Somebody else took qits-7 first; nothing was made."},
	}, before: map[int]func(*machine.Machine){0: func(m *machine.Machine) {
		m.Answers["PATCH /projects/api/work/qits-7"] = `409 {"error":"ASSIGNEE_CHANGED","message":"qits-7 is assigned to other now"}`
	}}},
	{name: "worktree finish", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo svc --repo lib", 0, "created"},
		{"", "worktree finish qits-7", 1, "qits-7 is IMPLEMENTING, not VERIFIED, DONE or DROPPED"},
		{"", "worktree finish qits-7", 1, "svc: uncommitted changes or untracked files: a, b, c and 1 more"},
		{"", "worktree finish qits-7", 1, "svc: 1 commit(s) the platform does not hold on ticket/qits-7"},
		{"", "worktree finish qits-7", 1, "was never released"},
		{"", "worktree finish qits-7", 1, "ticket/qits-7 is JOINED in svc (svc-rr-1), not LIVE"},
		{"", "worktree finish qits-7", 1, "and the worktree has 1 commit(s) main lacks"},
		{"", "worktree finish qits-7", 1, "uncommitted changes"}, // also when it is live
		{"", "worktree finish qits-7", 1, "svc: 1 commit(s)"},    // and dropped
		{"", "worktree finish qits-7", 0, "removed"},
		{"", "worktree finish qits-7", 0, "none for qits-7"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) { m.Write(item+"/.m2/repository/x", "", 0o644) },
		2: func(m *machine.Machine) {
			platformOf(m, "DONE", "")
			for _, name := range []string{"a", "b", "c", "d"} {
				m.Write(item+"/svc/"+name, "x", 0o644)
			}
		},
		3: func(m *machine.Machine) { commitIn(m, item+"/svc", "e") },
		4: func(m *machine.Machine) { onHost(m, m.Git(item+"/svc", "rev-parse", "HEAD")) },
		5: func(m *machine.Machine) {
			platformOf(m, "DONE", delivery("svc", "LIVE", "2026-01-01T00:00:00Z")+","+delivery("svc", "JOINED", "2026-01-02T00:00:00Z"))
			onHost(m, m.Git(item+"/svc", "rev-parse", "HEAD"))
		},
		6: func(m *machine.Machine) { platformOf(m, "DONE", delivery("svc", "WITHDRAWN", "")) },
		7: func(m *machine.Machine) {
			platformOf(m, "VERIFIED", delivery("svc", "WITHDRAWN", "2026-01-01T00:00:00Z")+","+delivery("svc", "LIVE", "2026-01-02T00:00:00Z"))
			m.Answers["GET /release/api/repositories/svc/release-requests/svc-rr-1/commits"] = `200 {"commits":[{"hash":"` + m.Git(item+"/svc", "rev-parse", "HEAD") + `"}]}`
			m.Write(item+"/lib/lib.go", "changed", 0o644)
		},
		8: func(m *machine.Machine) {
			m.Git(item+"/lib", "checkout", "-q", "lib.go")
			platformOf(m, "DROPPED", "")
		},
		9: func(m *machine.Machine) { onHost(m, m.Git(item+"/svc", "rev-parse", "HEAD")) },
	}},
	{name: "worktree finish, the branch left its request", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo lib", 0, "created"},
		{"", "worktree finish qits-7", 1, "the branch still holds 1 commit(s) main lacks: 0123abcd"},
		{"", "worktree finish qits-7", 1, "HTTP 500"},
		{"", "worktree finish qits-7", 0, "removed"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) {
			platformOf(m, "DONE", delivery("svc", "MOVED", "x"))
			onHost(m, "0123abcdef")
		},
		2: func(m *machine.Machine) { m.Answers["GET /githost/api/repositories/r-svc/branches"] = "500 {}" },
		3: func(m *machine.Machine) {
			m.Answers["GET /githost/api/repositories/r-svc/branches"] = `200 {"branches":[]}`
		},
	}},
	// Nobody wrote to the branch in svc here, so each of these would pass if
	// the check were skipped.
	{name: "worktree finish, whose delivery it is", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo lib", 0, "created"},
		{"", "worktree finish qits-7", 1, "does not say that this is a repository of the item's project"},
		{"", "worktree finish qits-7", 1, "does not say that this is a repository of the item's project"},
		{"", "worktree finish qits-7", 1, "does not say that this is a repository of the item's project"},
		{"", "worktree finish qits-7", 1, "the platform names no release request"},
		{"", "worktree finish qits-7", 1, "the project has no repository by that name now"},
		{"", "worktree finish qits-7", 1, "the project has no repository by that name now"},
		{"", "worktree finish qits-7", 1, "the repository of that name now does not have the request"},
		{"", "worktree finish qits-7", 1, "HTTP 500"},
		{"", "worktree finish qits-7", 1, "ticket/qits-7 is JOINED in svc (old-rr-1), not LIVE"},
		{"", "worktree finish qits-7", 0, "removed"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) { // an old row without the slug
			platformOf(m, "DONE", strings.Replace(delivery("svc", "LIVE", "x"), `"qits"`, "null", 1))
		},
		2: func(m *machine.Machine) { // svc of another project, though it is live
			platformOf(m, "DONE", strings.Replace(delivery("svc", "LIVE", "x"), `"qits"`, `"other"`, 1))
		},
		3: func(m *machine.Machine) { // it does not hide that of this project, nor the other way round
			platformOf(m, "DONE", delivery("svc", "LIVE", "2026-01-02T00:00:00Z")+","+strings.Replace(delivery("svc", "JOINED", "2026-01-01T00:00:00Z"), `"qits"`, `"other"`, 1))
		},
		4: func(m *machine.Machine) {
			platformOf(m, "DONE", strings.Replace(delivery("svc", "WITHDRAWN", "x"), `"svc-rr-1"`, "null", 1))
		},
		5: func(m *machine.Machine) { platformOf(m, "DONE", delivery("before", "WITHDRAWN", "x")) }, // renamed since
		6: func(m *machine.Machine) { // the delivery has the id for a name, and a repository has none
			platformOf(m, "DONE", delivery("", "WITHDRAWN", "x"))
			m.Answers["GET /githost/api/projects/qits/repositories"] = `200 {"entries":[{"repository":{"id":"r-svc","name":null}}]}`
		},
		7: func(m *machine.Machine) { // renamed, and another repository is svc now
			platformOf(m, "DONE", delivery("svc", "WITHDRAWN", "x"))
			m.Answers["GET /release/api/repositories/svc/release-requests/svc-rr-1/commits"] = `404 {"error":"NO_SUCH_RELEASE_REQUEST"}`
		},
		8: func(m *machine.Machine) {
			m.Answers["GET /release/api/repositories/svc/release-requests/svc-rr-1/commits"] = "500 {}"
		},
		9: func(m *machine.Machine) { // live in the svc of now, not in the one that was svc before
			old := strings.Replace(delivery("svc", "JOINED", "2026-01-01T00:00:00Z"), "svc-rr-1", "old-rr-1", 1)
			platformOf(m, "DONE", old+","+delivery("svc", "LIVE", "2026-01-02T00:00:00Z"))
		},
		10: func(m *machine.Machine) { platformOf(m, "DONE", delivery("svc", "WITHDRAWN", "x")) },
	}},
	// Commits are in the worktree: what the platform holds decides.
	{name: "worktree finish, commits and whose request it is", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo svc", 0, "created"},
		{"", "worktree finish qits-7", 1, "svc: 1 commit(s) the platform does not hold"},
		{"", "worktree finish qits-7", 1, "HTTP 404"},
		{"", "worktree finish qits-7", 1, "svc: 1 commit(s) the platform does not hold"},
		{"", "worktree finish qits-7", 0, "removed"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) { // no request is named, so none is asked for the commit
			head := commitIn(m, item+"/svc", "e")
			platformOf(m, "DONE", strings.Replace(delivery("svc", "LIVE", "x"), `"svc-rr-1"`, "null", 1))
			m.Answers["GET /release/api/repositories/svc/release-requests/svc-rr-1/commits"] = `200 {"commits":[{"hash":"` + head + `"}]}`
		},
		2: func(m *machine.Machine) { // renamed, and another repository is svc now
			platformOf(m, "DONE", delivery("svc", "LIVE", "x"))
			delete(m.Answers, "GET /release/api/repositories/svc/release-requests/svc-rr-1/commits")
		},
		3: func(m *machine.Machine) { // a dropped item too: the request of another project's svc says nothing
			platformOf(m, "DROPPED", strings.Replace(delivery("svc", "LIVE", "x"), `"qits"`, `"other"`, 1))
			m.Answers["GET /release/api/repositories/svc/release-requests/svc-rr-1/commits"] = `200 {"commits":[{"hash":"` + m.Git(item+"/svc", "rev-parse", "HEAD") + `"}]}`
		},
		4: func(m *machine.Machine) {
			held := m.Answers["GET /release/api/repositories/svc/release-requests/svc-rr-1/commits"]
			platformOf(m, "DONE", delivery("svc", "LIVE", "x"))
			m.Answers["GET /release/api/repositories/svc/release-requests/svc-rr-1/commits"] = held
		},
	}},
	// A branch that was given up is done while it is gone.
	{name: "worktree finish, a given-up branch", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo svc", 0, "created"},
		{"", "worktree finish qits-7", 1, "svc: 1 commit(s) the platform does not hold on ticket/qits-7: "}, // a server without the field
		{"", "worktree finish qits-7", 1, "ticket/qits-7 is PUSHED in svc (), not LIVE"},                    // it is there again
		{"", "worktree finish qits-7", 1, "HTTP 500"},                                                       // nobody knows whether it is
		{"", "worktree finish qits-7", 1, "answered without the branches"},
		{"", "worktree finish qits-7", 1, "HTTP 503"},
		{"", "worktree finish qits-7", 1, "HTTP 502"},
		{"", "worktree finish qits-7", 1, "svc: uncommitted changes or untracked files: a"},
		{"", "worktree finish qits-7", 1, "svc: 1 commit(s) the platform does not hold on ticket/qits-7: "}, // the one after
		{"", "worktree finish qits-7", 1, "qits-7 is IMPLEMENTING"},
		{"", "worktree finish qits-7", 0, "removed"},
		{"", "worktree finish qits-7", 0, "none for qits-7"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) {
			commitIn(m, item+"/svc", "e")
			giveUp(m, "VERIFIED", pushed, svcHead(m))
			platformOf(m, "VERIFIED", pushed)
		},
		2: func(m *machine.Machine) { giveUp(m, "VERIFIED", pushed, svcHead(m)); onHost(m, svcHead(m)) },
		3: func(m *machine.Machine) { m.Answers["GET /githost/api/repositories/r-svc/branches"] = "500 {}" },
		4: func(m *machine.Machine) { m.Answers["GET /githost/api/repositories/r-svc/branches"] = "200 {}" },
		5: func(m *machine.Machine) { m.Answers["GET /githost/api/projects/qits/repositories"] = "503 {}" },
		6: func(m *machine.Machine) { m.Answers["GET /projects/api/work/qits-7"] = "502 {}" },
		7: func(m *machine.Machine) {
			giveUp(m, "VERIFIED", pushed, svcHead(m))
			m.Write(item+"/svc/a", "x", 0o644)
		},
		8: func(m *machine.Machine) {
			kept := svcHead(m)
			commitIn(m, item+"/svc", "f")
			giveUp(m, "VERIFIED", pushed, kept)
		},
		9: func(m *machine.Machine) { giveUp(m, "IMPLEMENTING", pushed, svcHead(m)) },
		10: func(m *machine.Machine) { // the worktree is behind what was pushed
			kept := svcHead(m)
			m.Git(item+"/svc", "reset", "-q", "--hard", "HEAD~1")
			giveUp(m, "VERIFIED", pushed, kept)
		},
	}},
	{name: "worktree finish, what a given-up branch does not settle", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo svc", 0, "created"},
		{"", "worktree finish qits-7", 1, "which the clone does not have"},
		{"", "worktree finish qits-7", 1, "ticket/qits-7 is JOINED in lib (lib-rr-1), not LIVE"},
		{"", "worktree finish qits-7", 1, "ticket/qits-7 is PUSHED in svc (), not LIVE"},
		{"", "worktree finish qits-7", 1, "ticket/qits-7 is PUSHED in before (), not LIVE"},
		{"", "worktree finish qits-7", 1, "ticket/qits-7 is PUSHED in svc (), not LIVE"},
		{"", "worktree finish qits-7", 1, "ticket/qits-7 is RELEASED in svc (svc-rr-1), not LIVE"},
		{"", "worktree finish qits-7", 1, "was never released"},
		{"", "worktree finish qits-7", 1, "svc: 1 commit(s) the platform does not hold"},
		{"", "worktree finish qits-7", 1, "svc: 1 commit(s) the platform does not hold"},
		{"", "worktree finish qits-7", 0, "removed"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) { // somebody pushed more from another clone
			commitIn(m, item+"/svc", "e")
			giveUp(m, "VERIFIED", pushed, strings.Repeat("0123456789", 4))
		},
		2: func(m *machine.Machine) { // another repository
			giveUp(m, "VERIFIED", pushed+","+delivery("lib", "JOINED", "2026-01-01T00:00:00Z"), svcHead(m))
		},
		3: func(m *machine.Machine) { // two of the name, one renamed since: nothing says which was given up
			giveUp(m, "VERIFIED", pushed+","+pushed, svcHead(m))
		},
		4: func(m *machine.Machine) { // a name that no repository has now
			giveUp(m, "VERIFIED", strings.Replace(pushed, `"svc"`, `"before"`, 1), svcHead(m))
		},
		5: func(m *machine.Machine) { // a second branch of the item
			giveUp(m, "VERIFIED", pushed, svcHead(m))
			m.Answers["GET /projects/api/work/qits-7"] = strings.Replace(m.Answers["GET /projects/api/work/qits-7"], `"branch":"ticket/qits-7"`, `"branch":"ticket/qits-7-x"`, 1)
		},
		6: func(m *machine.Machine) { // pushed again and released, which deleted it
			giveUp(m, "VERIFIED", delivery("svc", "RELEASED", "2026-01-03T00:00:00Z"), svcHead(m))
		},
		7: func(m *machine.Machine) { // a row without a time says nothing
			giveUp(m, "VERIFIED", "", svcHead(m))
			m.Answers["GET /projects/api/work/qits-7"] = strings.Replace(m.Answers["GET /projects/api/work/qits-7"], `"at":"2026`, `"at":"x`, 1)
			onHost(m, svcHead(m))
		},
		8: func(m *machine.Machine) { // a withdrawn request does not hold what came after
			kept := svcHead(m)
			head := commitIn(m, item+"/svc", "f")
			giveUp(m, "VERIFIED", delivery("svc", "WITHDRAWN", "2026-01-03T00:00:00Z"), kept)
			m.Answers["GET /release/api/repositories/svc/release-requests/svc-rr-1/commits"] = `200 {"commits":[{"hash":"` + head + `"}]}`
		},
		9:  func(m *machine.Machine) { giveUp(m, "DROPPED", "", m.Git(item+"/svc", "rev-parse", "HEAD~1")) },
		10: func(m *machine.Machine) { giveUp(m, "DROPPED", "", svcHead(m)) },
	}},
	// A worktree would bring a given-up branch back at main's head.
	{name: "worktree take, a given-up branch", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree take qits-7 --repo lib --repo svc", 0, "svc  not made: ticket/qits-7 was given up there at 01234567. `qits worktree create qits-7 --repo svc` makes one all the same"},
		{"", "worktree create qits-7", 0, "svc  not made: "},
		{"", "worktree take qits-7", 1, "HTTP 500"}, // nobody knows whether it is gone
		{"", "worktree create qits-7 --repo svc", 0, "worktrees/qits-7/svc  created on ticket/qits-7 from origin/main"},
		{"", "worktree take qits-7", 0, "worktrees/qits-7/svc  reused, on ticket/qits-7"},
		{"", "worktree remove qits-7", 0, "removed"},
		{"", "worktree take qits-7", 0, "worktrees/qits-7/svc  created on ticket/qits-7"}, // it was pushed again
		{"", "worktree remove qits-7", 0, "removed"},
		{"", "worktree take qits-7", 0, "worktrees/qits-7/svc  created on ticket/qits-7"}, // a server without the field
	}, before: map[int]func(*machine.Machine){
		0: func(m *machine.Machine) { giveUp(m, "IMPLEMENTING", pushed, strings.Repeat("0123456789", 4)) },
		2: func(m *machine.Machine) { m.Answers["GET /githost/api/repositories/r-svc/branches"] = "500 {}" },
		3: func(m *machine.Machine) { giveUp(m, "IMPLEMENTING", pushed, strings.Repeat("0123456789", 4)) },
		6: func(m *machine.Machine) { onHost(m, strings.Repeat("0123456789", 4)) },
		8: func(m *machine.Machine) { platformOf(m, "IMPLEMENTING", pushed) },
	}},
	// The wrapper's branch can be given up too, and --repo of another
	// repository does not bring it back.
	{name: "worktree create, a given-up branch of the wrapper", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo svc", 0, "wrap  not made: "},
		{"", "worktree create qits-7 --repo wrap", 0, "worktrees/qits-7/wrap  created on ticket/qits-7"},
	}, before: map[int]func(*machine.Machine){
		0: func(m *machine.Machine) {
			giveUp(m, "IMPLEMENTING", "", strings.Repeat("0123456789", 4))
			const at = "GET /projects/api/work/qits-7"
			m.Answers[at] = strings.Replace(m.Answers[at], `{"repository":"svc"`, `{"repository":"wrap"`, 1)
		},
	}},
	// The worktree stands on main, the item's branch in the clone does not.
	{name: "worktree finish, a commit on the branch beside the worktree", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo svc", 0, "created"},
		{"", "worktree finish qits-7", 1, "svc: the worktree does not stand on the local branch ticket/qits-7, which has 1 commit(s) nobody else holds: "},
		{"", "worktree finish qits-7", 1, "which has 1 commit(s) nobody else holds: "}, // the one after the kept one
		{"", "worktree finish qits-7", 1, "which the clone does not have"},
		{"", "worktree finish qits-7", 1, "HTTP 500"},
		{"", "worktree finish qits-7", 1, "nobody else holds: "}, // the request is one of another svc
		{"", "worktree finish qits-7", 1, "and the project has no repository by that name to ask for them"},
		{"", "worktree finish qits-7", 1, "which has 2 commit(s) nobody else holds: "}, // and dropped
		{"", "worktree finish qits-7", 0, "removed"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) {
			commitIn(m, item+"/svc", "e")
			m.Git(item+"/svc", "checkout", "-q", "--detach", "origin/main")
			platformOf(m, "DONE", delivery("svc", "LIVE", "x"))
		},
		2: func(m *machine.Machine) {
			kept := svcBranch(m)
			m.Git(item+"/svc", "switch", "-q", "ticket/qits-7")
			commitIn(m, item+"/svc", "f")
			m.Git(item+"/svc", "checkout", "-q", "--detach", "origin/main")
			giveUp(m, "VERIFIED", pushed, kept)
		},
		3: func(m *machine.Machine) { giveUp(m, "VERIFIED", pushed, strings.Repeat("0123456789", 4)) },
		4: func(m *machine.Machine) {
			platformOf(m, "DONE", delivery("svc", "LIVE", "x"))
			m.Answers["GET /release/api/repositories/svc/release-requests/svc-rr-1/commits"] = "500 {}"
		},
		5: func(m *machine.Machine) {
			m.Answers["GET /release/api/repositories/svc/release-requests/svc-rr-1/commits"] = `404 {"error":"NO_SUCH_RELEASE_REQUEST"}`
		},
		6: func(m *machine.Machine) {
			platformOf(m, "DONE", "")
			m.Answers["GET /githost/api/projects/qits/repositories"] = `200 {"entries":[]}`
		},
		7: func(m *machine.Machine) { platformOf(m, "DROPPED", "") },
		8: func(m *machine.Machine) { giveUp(m, "VERIFIED", pushed, svcBranch(m)) }, // the kept commit is the last
	}},
	{name: "worktree finish, a branch beside the worktree that was released", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo svc --repo lib", 0, "created"},
		{"", "worktree finish qits-7", 0, "removed"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) {
			// svc: squashed, and the origin has no such branch. The request
			// brought the commit in.
			head := commitIn(m, item+"/svc", "e")
			// lib: merged as it is, and only the clone's origin/main says so.
			commitIn(m, item+"/lib", "e")
			m.Git(item+"/lib", "push", "-q", "origin", "HEAD:refs/heads/main")
			for _, name := range []string{"svc", "lib"} {
				m.Git(item+"/"+name, "checkout", "-q", "--detach", "origin/main")
			}
			platformOf(m, "DONE", delivery("svc", "LIVE", "x")+","+delivery("lib", "LIVE", "x"))
			m.Answers["GET /release/api/repositories/svc/release-requests/svc-rr-1/commits"] = `200 {"commits":[{"hash":"` + head + `"}]}`
		},
	}},
	{name: "worktree finish, a pushed branch beside the worktree", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo svc", 0, "created"},
		{"", "worktree finish qits-7", 0, "removed"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) { // only the remote-tracking ref has it
			commitIn(m, item+"/svc", "e")
			m.Git(item+"/svc", "push", "-q", "origin", "HEAD:refs/heads/ticket/qits-7")
			m.Git(item+"/svc", "checkout", "-q", "--detach", "origin/main")
			platformOf(m, "DONE", delivery("svc", "LIVE", "x"))
		},
	}},
	// Nobody has a worktree of svc: its branch is the only thing left.
	{name: "worktree finish, a given-up branch without a worktree", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo lib", 0, "created"},
		{"", "worktree finish qits-7", 1, "ticket/qits-7 is PUSHED in svc (), not LIVE"},
		{"", "worktree finish qits-7", 0, "removed"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) { platformOf(m, "VERIFIED", pushed) },
		2: func(m *machine.Machine) { giveUp(m, "VERIFIED", pushed, strings.Repeat("0123456789", 4)) },
	}},
	// The branch was merged into another one, which was released. Each refusal is the only one but for what its line names.
	{name: "worktree finish, a branch that went out inside another", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo svc", 0, "created"},
		{"", "worktree finish qits-7", 1, "ticket/qits-7 is PUSHED in svc (), not LIVE: 1 commit(s) of it are not in 2026.101.100000, the newest released version on main: "},
		{"", "worktree finish qits-7", 1, "1 commit(s) of it are not in 2026.101.100000"}, // on main without a release
		{"", "worktree finish qits-7", 1, "1 commit(s) of it are not in 2026.101.100000"}, // a tag of the clone alone
		{"", "worktree finish qits-7", 1, "1 commit(s) of it are not in 2026.101.100000"}, // a tag that is not on main
		{"", "worktree finish qits-7", 1, "the git host still has the branch"},
		{"", "worktree finish qits-7", 1, "HTTP 500"}, // nobody knows whether it has
		{"", "worktree finish qits-7", 1, "HTTP 502"}, // nor its last commit
		{"", "worktree finish qits-7", 1, "does not say at which commit the branch was deleted"},
		{"", "worktree finish qits-7", 1, "does not say at which commit the branch was deleted"}, // that of another repository
		{"", "worktree finish qits-7", 1, "its last commit 01234567 is not on main"},             // pushed from another clone
		{"", "worktree finish qits-7", 1, "1 commit(s) of it are not in 2026.102.100000"},        // the same, and the clone has it
		{"", "worktree finish qits-7", 1, "main cannot be fetched: "},
		{"", "worktree finish qits-7", 1, "is not the one of the git host, or is behind it"},
		{"", "worktree finish qits-7", 1, "1 commit(s) of it are not in 2026.102.100000"}, // the worktree has more
		{"", "worktree finish qits-7", 1, "1 commit(s) of it are not in 2026.102.100000"}, // the local branch has more
		{"", "worktree finish qits-7", 1, "svc: uncommitted changes or untracked files: a"},
		{"", "worktree finish qits-7", 1, "qits-7 is IMPLEMENTING"},
		{"", "worktree finish qits-7", 1, "ticket/qits-7 is PUSHED in svc (), not LIVE"}, // two of the name
		{"", "worktree finish qits-7", 0, "released  svc  ticket/qits-7 went out inside another branch: 2026.102.100000 has all its commits"},
		{"", "worktree finish qits-7", 1, "there is no worktree of it here"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) {
			m.Git(svcHost, "tag", "-a", "-m", "x", "2026.101.100000", "main")
			insideAnother(m, commitIn(m, item+"/svc", "e"))
		},
		2: func(m *machine.Machine) {
			m.Git(item+"/svc", "push", "-q", "origin", "HEAD:refs/heads/main")
			insideAnother(m, svcHead(m))
		},
		3: func(m *machine.Machine) { m.Git(item+"/svc", "tag", "2026.102.90000") },
		4: func(m *machine.Machine) { // a release that failed: its tag is there and has the commit
			m.Git(item+"/svc", "checkout", "-q", "--detach")
			failed := commitIn(m, item+"/svc", "failed")
			m.Git(item+"/svc", "push", "-q", "origin", failed+":refs/tags/2026.101.110000")
			m.Git(item+"/svc", "switch", "-q", "ticket/qits-7")
		},
		5: func(m *machine.Machine) {
			m.Git(svcHost, "tag", "-a", "-m", "x", "2026.102.100000", "main")
			insideAnother(m, svcHead(m))
			const at = "GET /githost/api/repositories/r-svc/branches"
			m.Answers[at] = strings.Replace(m.Answers[at], "]", `,{"name":"ticket/qits-7","sha":"x"}]`, 1)
		},
		6: func(m *machine.Machine) { m.Answers["GET /githost/api/repositories/r-svc/branches"] = "500 {}" },
		7: func(m *machine.Machine) {
			insideAnother(m, svcHead(m))
			m.Answers["GET /events/api/events"] = "502 {}"
		},
		8: func(m *machine.Machine) { m.Answers["GET /events/api/events"] = `200 {"events":[]}` },
		9: func(m *machine.Machine) {
			insideAnother(m, svcHead(m))
			m.Answers["GET /events/api/events"] = strings.Replace(m.Answers["GET /events/api/events"], "r-svc", "r-old", 1)
		},
		10: func(m *machine.Machine) { insideAnother(m, strings.Repeat("0123456789", 4)) },
		11: func(m *machine.Machine) { // the commit "failed" of before
			insideAnother(m, m.Git(svcHost, "rev-parse", "2026.101.110000^{commit}"))
		},
		12: func(m *machine.Machine) {
			insideAnother(m, svcHead(m))
			m.Git(item+"/svc", "config", "remote.origin.url", "/nowhere")
		},
		13: func(m *machine.Machine) {
			m.Git(item+"/svc", "config", "remote.origin.url", m.Path(svcHost))
			const at = "GET /githost/api/repositories/r-svc/branches"
			m.Answers[at] = strings.Replace(m.Answers[at], svcHead(m), strings.Repeat("0123456789", 4), 1)
		},
		14: func(m *machine.Machine) {
			insideAnother(m, svcHead(m))
			m.Git(item+"/svc", "checkout", "-q", "--detach")
			commitIn(m, item+"/svc", "f")
		},
		15: func(m *machine.Machine) {
			m.Git(item+"/svc", "switch", "-q", "ticket/qits-7")
			commitIn(m, item+"/svc", "g")
			m.Git(item+"/svc", "checkout", "-q", "--detach", "HEAD~1")
		},
		16: func(m *machine.Machine) {
			m.Git(item+"/svc", "branch", "-q", "-f", "ticket/qits-7", "HEAD")
			m.Git(item+"/svc", "switch", "-q", "ticket/qits-7")
			m.Write(item+"/svc/a", "x", 0o644)
		},
		17: func(m *machine.Machine) {
			m.Remove(item + "/svc/a")
			m.Answers["GET /projects/api/work/qits-7"] = strings.Replace(m.Answers["GET /projects/api/work/qits-7"], "VERIFIED", "IMPLEMENTING", 1)
		},
		18: func(m *machine.Machine) {
			insideAnother(m, svcHead(m))
			m.Answers["GET /release/api/branch-deliveries"] = `200 {"deliveries":[` + pushed + "," + pushed + `]}`
		},
		19: func(m *machine.Machine) { insideAnother(m, svcHead(m)) },
	}},
	// All of the branch was pushed from another clone, so only a fetch of main brings it here.
	{name: "worktree finish, a branch of another clone that went out inside another", setup: worktrees, look: lookAtItem, steps: []machineStep{
		{"", "worktree create qits-7 --repo lib", 0, "created"},
		{"", "worktree finish qits-7", 1, "there is no worktree of it here to look for its commits in. If it went out inside another branch: `qits worktree create qits-7 --repo svc`"},
		{"", "worktree finish qits-7", 1, "its folder here is not a worktree"},
		{"", "worktree create qits-7 --repo svc", 0, "created"},
		{"", "worktree finish qits-7", 1, "its main has no released version"},
		{"", "worktree finish qits-7", 0, "2026.1002.90000 has all its commits"},
	}, before: map[int]func(*machine.Machine){
		1: func(m *machine.Machine) { insideAnother(m, m.Git(svcHost, "rev-parse", "main")) },
		2: func(m *machine.Machine) { m.Write(item+"/svc/x", "", 0o644) },
		3: func(m *machine.Machine) { m.Remove(item + "/svc") },
		5: func(m *machine.Machine) {
			m.Git(svcHost, "tag", "2026.919.100000", "main")
			change(m, "svc", "main.go", "2")
			m.Git(svcHost, "tag", "2026.1002.90000", "main")
			insideAnother(m, m.Git(svcHost, "rev-parse", "main"))
		},
	}},
}

// pushed is the delivery of a branch that no release request ever had. It stays when the branch is deleted.
var pushed = strings.Replace(delivery("svc", "PUSHED", "2026-01-01T00:00:00Z"), `"svc-rr-1"`, "null", 1)

func svcHead(m *machine.Machine) string { return m.Git(item+"/svc", "rev-parse", "HEAD") }

// svcBranch is where the item's branch is in the clone, whatever the worktree stands on.
func svcBranch(m *machine.Machine) string {
	return m.Git(item+"/svc", "rev-parse", "refs/heads/ticket/qits-7")
}

// giveUp says that the item's branch in svc is given up at the commit. The git host has no such branch.
func giveUp(m *machine.Machine, status, deliveries, commit string) {
	platformOf(m, status, deliveries)
	const at = "GET /projects/api/work/qits-7"
	m.Answers[at] = strings.TrimSuffix(m.Answers[at], "}") + `,"givenUpBranches":[{"repository":"svc","branch":"ticket/qits-7","commit":"` + commit +
		`","keptRef":"refs/qits/given-up/ticket/qits-7/` + commit + `","reason":"r","by":"dev","at":"2026-01-02T00:00:00Z"}]}`
}

const svcHost = "home/repos/host/svc.git"

// insideAnother says that no release request had the item's branch in svc, and that it was deleted at the commit.
func insideAnother(m *machine.Machine, commit string) {
	platformOf(m, "VERIFIED", pushed)
	m.Answers["GET /githost/api/repositories/r-svc/branches"] = `200 {"branches":[{"name":"main","sha":"` + m.Git(svcHost, "rev-parse", "main") + `"}]}`
	m.Answers["GET /events/api/events"] = `200 {"events":[{"name":"SCMDeleteBranch","payload":"{\"branch\":\"ticket/qits-7\",\"repoId\":\"r-svc\",\"sha\":\"` + commit + `\"}"}],"nextCursor":null}`
}

// onHost puts the branch with the commit on svc at the git host.
func onHost(m *machine.Machine, commit string) {
	m.Answers["GET /githost/api/repositories/r-svc/branches"] = `200 {"branches":[{"name":"main"},{"name":"ticket/qits-7"}]}`
	m.Answers["GET /githost/api/repositories/r-svc/commits"] = `200 {"commits":[{"hash":"` + commit + `"}]}`
}

// Two projects can have a repository of the same name, so the request is asked
// for with the project.
func TestFinishNamesTheProject(t *testing.T) {
	scene := machineScene{setup: worktrees, steps: []machineStep{{"", "worktree finish qits-7", 0, "none for qits-7"}},
		before: map[int]func(*machine.Machine){0: func(m *machine.Machine) { platformOf(m, "DONE", delivery("svc", "WITHDRAWN", "x")) }}}
	asked := strings.Join(playMachine(t, goBinary(t), scene)[0].Requests, "\n")
	for _, want := range []string{"/release/api/branch-deliveries?branch=ticket%2Fqits-7&project=qits ", "/release/api/repositories/svc/release-requests/svc-rr-1/commits?project=qits "} {
		if !strings.Contains(asked, want) {
			t.Errorf("%s is not among the requests:\n%s", want, asked)
		}
	}
}

// The last commit is that of the branch in this repository, since it was pushed.
func TestFinishAsksForTheDeletedBranch(t *testing.T) {
	scene := machineScene{setup: worktrees, steps: []machineStep{{"", "worktree create qits-7 --repo svc", 0, "created"}, {"", "worktree finish qits-7", 0, "removed"}},
		before: map[int]func(*machine.Machine){1: func(m *machine.Machine) {
			m.Git(svcHost, "tag", "2026.101.100000", "main")
			insideAnother(m, svcHead(m))
		}}}
	asked := strings.Join(playMachine(t, goBinary(t), scene)[1].Requests, "\n")
	const want = "/events/api/events?name=SCMDeleteBranch&attr=repoid=r-svc&attr=branch=ticket%2Fqits-7&since=<time>&order=desc&limit=1 "
	if !strings.Contains(strings.ReplaceAll(asked, "2026-01-01T00%3A00%3A00Z", "<time>"), want) {
		t.Errorf("%s is not among the requests:\n%s", want, asked)
	}
}
