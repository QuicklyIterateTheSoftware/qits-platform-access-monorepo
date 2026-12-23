//go:build javacli

package main

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/machine"
)

// javaBinary is a copy: Java writes the Docker helper beside itself.
func javaBinary(t *testing.T) string {
	raw, err := os.ReadFile(os.Getenv("QITS_JAVA_CLI"))
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "qits"), raw, 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "qits")
}

// meant are texts that differ on purpose: the --...-url options are gone, and
// Go says in its own words why a connection failed, and what is used wrongly.
var meant = []struct{ is, becomes string }{
	{`(?s)\nUsage: .*`, ""},
	{`(?m)^qits login --idp-url .*$`, ""},
	{` --idp-url [^\x60]+`, ""},
	{`pass --idp-url, or set`, "set"},
	{`pass --public-url[^,]*, or set`, "set"},
	{`Pass --\S+ or set (\w+)\.`, "Set $1."},
	{`"cli":"[^"]*"`, `"cli":"-"`},
	{`qits 20\d\d\.\d+\.\d+`, "qits -"},
	{`  100% .*\n`, ""}, // Java says it before it checks the digest
	{`/\. is not in`, " is not in"},
	{`(?m) +$`, ""},
}

func same(text string) string {
	for _, m := range meant {
		text = regexp.MustCompile(m.is).ReplaceAllString(text, m.becomes)
	}
	return strings.TrimSpace(text)
}

// onlyIn are the lines that one side has more often, or the whole texts when
// only their order differs.
func onlyIn(a, b string) string {
	count := map[string]int{}
	for _, line := range strings.Split(b, "\n") {
		count[line]--
	}
	for _, line := range strings.Split(a, "\n") {
		count[line]++
	}
	out := ""
	for _, line := range slices.Sorted(maps.Keys(count)) {
		if count[line] > 0 {
			out += fmt.Sprintf("Go    %q\n", line)
		} else if count[line] < 0 {
			out += fmt.Sprintf("Java  %q\n", line)
		}
	}
	if out == "" {
		return fmt.Sprintf("in another order: Go %q, Java %q", a, b)
	}
	return out
}

func compareResults(t *testing.T, where string, ours, theirs machine.Result, differs string) {
	t.Helper()
	without := func(text string) string {
		if differs == "" {
			return same(text)
		}
		return same(strings.Join(slices.DeleteFunc(strings.Split(text, "\n"), func(line string) bool { return strings.Contains(line, differs) }), "\n"))
	}
	check := func(what, a, b string) {
		t.Helper()
		if a != b {
			t.Errorf("%s: %s\n%s", where, what, onlyIn(a, b))
		}
	}
	check("exit", fmt.Sprint(ours.Exit), fmt.Sprint(theirs.Exit))
	check("stdout", without(ours.Out), without(theirs.Out))
	check("stderr", without(ours.Err), without(theirs.Err))
	check("started", strings.Join(ours.Started, "\n"), strings.Join(theirs.Started, "\n"))
	check("requests", strings.Join(ours.Requests, "\n"), strings.Join(theirs.Requests, "\n"))
	for _, name := range slices.Sorted(maps.Keys(ours.Files)) {
		if _, there := theirs.Files[name]; !there {
			t.Errorf("%s: only Go writes %s", where, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(theirs.Files)) {
		if _, there := ours.Files[name]; !there {
			t.Errorf("%s: only Java writes %s", where, name)
			continue
		}
		check("file "+name, same(ours.Files[name]), same(theirs.Files[name]))
	}
}

func TestTheMachineInJava(t *testing.T) {
	goes, java := goBinary(t), javaBinary(t)
	for _, scene := range machineScenes {
		t.Run(scene.name, func(t *testing.T) {
			ours, theirs := playMachine(t, goes, scene), playMachine(t, java, scene)
			for i := range ours {
				compareResults(t, scene.steps[i].args, ours[i], theirs[i], scene.differs)
			}
		})
	}
}

func TestGitLoginInJava(t *testing.T) { playGitLogin(t, javaBinary(t), true) }

// Any start of the files, put together at random: both programs leave the same
// bytes.
func TestAnyFilesInJava(t *testing.T) {
	goes, java := goBinary(t), javaBinary(t)
	rounds := 60
	fmt.Sscan(os.Getenv("ROUNDS"), &rounds)
	for seed := range rounds {
		scene := machineScene{setup: func(m *machine.Machine) { anyFiles(m, rand.New(rand.NewPCG(uint64(seed), 7))) }}
		play := func(program string) (*machine.Machine, []machine.Result) {
			m := machine.New(t, program)
			scene.setup(m)
			var results []machine.Result
			for _, args := range anySteps {
				results = append(results, m.Run("", strings.Fields(args)...))
			}
			return m, results
		}
		_, ours := play(goes)
		_, theirs := play(java)
		for i := range ours {
			compareResults(t, fmt.Sprintf("seed %d, %s", seed, anySteps[i]), ours[i], theirs[i], "")
		}
		if t.Failed() {
			return
		}
	}
}

var anySteps = []string{"registry-login --configure --dry-run", "registry-login --configure", "registry-login --configure --remove-stale --dry-run",
	"network-access down", "registry-login --configure --remove-stale", "registry-login", "offboarding --yes --force"}

func anyFiles(m *machine.Machine, r *rand.Rand) {
	everything(m)
	some := func(most int, from ...string) string {
		out := ""
		for range r.IntN(most + 1) {
			out += from[r.IntN(len(from))]
		}
		return out
	}
	end := []string{"\n", "\n", "\r\n", "\n\n"}[r.IntN(4)] // Java fails on \r alone
	block := func(comment, inside, tail string) string {
		return comment + ">>> qits registry-login: managed by the qits CLI, edits here are replaced >>>" + inside + comment + "<<< qits registry-login <<<" + tail
	}
	key := "//" + strings.TrimPrefix(m.URL, "http://") + "/artifacts/npm/npm/"
	mode := []os.FileMode{0o600, 0o644, 0o664, 0o400}[r.IntN(4)]
	file := func(name, content string) {
		content = strings.TrimSuffix(content, []string{"", "\n", "\r\n"}[r.IntN(3)])
		switch r.IntN(6) {
		case 0: // none
		case 1:
			m.Write("home/dotfiles/"+filepath.Base(name), content, mode)
			os.MkdirAll(filepath.Dir(m.Path(name)), 0o755)
			os.Remove(m.Path(name))
			to, _ := filepath.Rel(filepath.Dir(m.Path(name)), m.Path("home/dotfiles/"+filepath.Base(name)))
			os.Symlink(to, m.Path(name))
		default:
			m.Write(name, content, mode)
		}
	}
	file("home/.npmrc", some(12, "a=b"+end, "; c"+end, "# proxy=x"+end, "  "+end, end, key+":_authToken=me"+end, "  "+key+":x=1"+end,
		"PROXY = http://p"+end, "https_proxy=q"+end, "noproxy = a"+end, "no-proxy="+end, "//x.dev.localhost/:_password=p"+end, "ä=ü\u00a0"+end,
		"username=u"+end, "cafile[]=x"+end, "# "+block("", "\nold\n# ", end), "# >>> qits registry-login: managed by the qits CLI, edits here are replaced >>>"+end))
	file("home/.netrc", some(8, "machine 127.0.0.1 login a password b"+end, "machine github.com"+end+"  login x"+end+"  password y"+end, "#machine 127.0.0.1"+end,
		"default login a password b"+end, "\tmachine\t127.0.0.1"+end, end, "# "+block("", "\nmachine 127.0.0.1 login old password old\n# ", end)))
	file("home/.config/go/env", some(8, "GOPROXY=direct"+end, " GOAUTH = off"+end, "GONOSUMDB"+end, "GOFLAGS=-x"+end, "# GOPROXY=a"+end, end, "# "+block("", "\n# ", end)))
	xml := func(kind string) string {
		return some(4, "<"+kind+"><id>qits-maven-host</id><url>http://a</url></"+kind+">", "\n   <"+kind+">\n      <id> qits-maven </id>\n   </"+kind+">  "+end,
			"<"+kind+"><url> http://z.dev.localhost/a </url><id>old</id></"+kind+">\n", "  <!-- <"+kind+"><id>qits-maven</id></"+kind+"> -->\n", "<"+kind+"><id>old</id><password>p\nq</password></"+kind+">",
			"<"+kind+"><id>mine</id><active>FALSE</active></"+kind+">\n", "<"+kind+"><id>qits-network-access</id></"+kind+">\n", "<"+kind+"><id>corp</id><username>ü</username></"+kind+">\n",
			"\n    <!-- "+block("", " -->\n<"+kind+"><id>qits-network-access</id></"+kind+">\n <!-- ", " -->")+end)
	}
	section := func(name, kind string) string {
		switch r.IntN(6) {
		case 0:
			return ""
		case 1:
			return "  <" + name + "/>\n"
		case 2:
			return "<" + name + " />"
		case 3:
			return "<" + name + ">" + xml(kind) + "</" + name + ">"
		case 4:
			return "\t<" + name + ">  \n" + xml(kind) + "\t</" + name + ">" + end
		}
		return "  <" + name + ">\n  </" + name + ">\n"
	}
	settings := []string{"", "<?xml version=\"1.0\"?>\n<!-- <settings> \n -->\n"}[r.IntN(2)] + []string{"<settings>", "<settings xmlns=\"x\">\n", "<settings\n>\n"}[r.IntN(3)] +
		section("proxies", "proxy") + "<profiles>a</profiles>" + section("mirrors", "mirror") + "\n" + section("servers", "server") + []string{"</settings>", "\n  </settings >\n", "</settings>\n<!-- end -->"}[r.IntN(3)]
	if r.IntN(12) == 0 {
		settings = []string{"  \n", "<settings/>", "<project/>"}[r.IntN(3)]
	}
	file("home/.m2/settings.xml", settings)
	fields := []string{`"credHelpers":{` + []string{``, `"gcr.io":"gcloud"`, `"127.0.0.1":"x","a":"qits"`, `"` + strings.TrimPrefix(m.URL, "http://") + `":"qits"`}[r.IntN(4)] + `}`,
		`"auths":{` + []string{``, `"` + m.URL + `/v2/":{"auth":"c2VjcmV0"}`, `"registry.dev.localhost:8080":{"auth":"c2VjcmV0"},"https://index.docker.io/v1/":{}`}[r.IntN(3)] + `}`,
		`"credsStore":"desktop.exe"`, `"detachKeys":"ctrl-\u001b,\"\\/<&>ä\u007f"`, `"plugins":{"x":{"a":null,"b":[true,false,-3,"",[],{}]}}`, `"empty":{}`}
	r.Shuffle(len(fields), func(i, j int) { fields[i], fields[j] = fields[j], fields[i] })
	docker := "{" + strings.Join(fields[:r.IntN(len(fields)+1)], ",\n") + "}"
	if r.IntN(15) == 0 {
		docker = []string{" ", "[]", "{", `{"credHelpers":null}`}[r.IntN(4)]
	}
	file("home/.docker/config.json", docker)
	if r.IntN(3) == 0 {
		m.Env["QITS_NETWORK_ACCESS_PROXY"] = "off"
		m.Remove("home/.config/qits/access.json")
	}
}

// Both programs refresh the same two sessions at the same time.
func TestManyHelpersAtOnceWithJava(t *testing.T) { helpers(t, 10, goBinary(t), javaBinary(t)) }

func TestTheDaemonAndCommandsWithJava(t *testing.T) {
	goes, java := goBinary(t), javaBinary(t)
	t.Run("Java's daemon", func(t *testing.T) { daemons(t, java, goes) })
	t.Run("Go's daemon", func(t *testing.T) { daemons(t, goes, java) })
}
