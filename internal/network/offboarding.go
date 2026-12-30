package network

import (
	"bufio"
	"context"
	"net/url"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/gitconfig"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/registry"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/repo"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Commands are those of this package.
var Commands = []handwritten.Command{browserCommand, offboarding}

var offboarding = handwritten.Command{NoMCP: "it signs out the person on this machine", Behaves: handwritten.Local, Run: leave, Command: index.Command{
	Command: "offboarding",
	Summary: "Leaves the platform from this workstation in one command.",
	Notes: []string{
		"It signs this machine out: it stops and disables the qits-session-daemon user service, takes the qits blocks out of the npm, Maven and Go files `qits registry-login --configure` wrote and its entry out of the Docker config, and deletes access.json, registries.json, git.json (the Git sign-in) and t.json (the session of `qits login`).",
		"To sign in again later, run `QITS_DOMAIN=<domain> qits login`: the first sign-in needs the platform's name, which `offboarding` prints at its end.",
		"Without --yes it lists what it removes and asks for a yes on the terminal; with no terminal and no --yes it refuses.",
		"On a machine that has not joined and is not signed in it says so and exits 0. With QITS_TOKEN or inside the platform it refuses.",
		"Left as they are: Git's credential helper line for the git host, docker-credential-qits, the session daemon's unit file, and the qits binary.",
	},
	Examples:  []string{"qits offboarding", "qits offboarding --dry-run", "qits offboarding --yes"},
	ExitCodes: []string{"Left, or nothing to leave.", "A file failed, or the answer to the question was not yes.", "Used wrongly, no terminal to ask on and no --yes, or not on a workstation."},
	NoOutput:  true,
	Args: []index.Arg{
		{Key: "yes", Options: []string{"--yes"}, Type: "boolean", Description: "Do not ask for the confirmation."},
		{Key: "dry-run", Options: []string{"--dry-run"}, Type: "boolean", Description: "Remove nothing; list what offboarding would do."},
	},
}}

func leave(ctx context.Context, call *handwritten.Call) error {
	env, store := call.Platform.Env, call.Platform.Store()
	if err := env.OnWorkstation("qits offboarding is for a workstation: with QITS_TOKEN or inside the platform there is no sign-in or device of this machine to remove."); err != nil {
		return err
	}
	dir := store.Dir
	logins := registry.Logins{Dir: dir}
	state, err := access.Read(dir)
	if err != nil {
		return failure.Failedf("%v", err)
	}
	session, git := repo.Exists(store.Path()), repo.Exists(store.GitPath())
	if state == nil && !session && !git && !logins.Configured() {
		call.Printf("Nothing to leave: this workstation has not joined the platform and nobody is signed in here (%s).\n", dir)
		return nil
	}
	domain := workstationDomain(call, state)

	var plan []string
	if state != nil {
		plan = append(plan, "delete "+access.Path(dir))
	}
	if stop := registry.DaemonPlan(env); stop != "" {
		plan = append(plan, stop)
	}
	plan = append(plan, logins.Plan()...)
	if git {
		plan = append(plan, "delete "+store.GitPath()+" (the Git sign-in)")
	}
	if session {
		plan = append(plan, "delete "+store.Path()+" (the session of `qits login`)")
	}
	steps := "- " + strings.Join(plan, "\n- ")
	if call.On("dry-run") {
		call.Println("dry run: nothing ran; offboarding would, in order:\n" + steps)
		return nil
	}
	if !call.On("yes") {
		if !call.Terminal {
			return failure.Usagef("qits offboarding asks before it removes anything, and there is no terminal to ask on: pass --yes (or --dry-run to see what it would do).")
		}
		call.Printf("This workstation leaves the platform:\n%s\nType yes to leave: ", steps)
		typed, _ := bufio.NewReader(call.In).ReadString('\n')
		if !strings.EqualFold(strings.TrimSpace(typed), "yes") {
			return failure.Failedf("Nothing was removed.")
		}
	}

	if state != nil {
		if session {
			if host, err := call.Platform.GitHost(); err == nil {
				if origin, err := gitconfig.Origin(host); err == nil {
					if said, err := gitconfig.Follow(ctx, env, origin, ""); err != nil {
						call.Warn("%v", err)
					} else if said != "" {
						call.Println(said)
					}
				}
			}
		}
		if err := access.Delete(dir); err != nil {
			return failure.Failedf("Cannot delete %s: %v", access.Path(dir), err)
		}
		call.Println("deleted " + access.Path(dir))
	}
	if said, ok := registry.StopDaemon(ctx, env); !ok {
		call.Warn("%s", said)
	} else if said != "" {
		call.Println(said)
	}
	done, err := logins.Remove()
	for _, line := range done {
		call.Println(line)
	}
	if err == nil && git {
		if err = store.DeleteGit(); err == nil {
			call.Println("deleted " + store.GitPath() + " (the Git sign-in)")
		}
	}
	if err == nil && session {
		if err = store.Delete(); err == nil {
			call.Println("deleted " + store.Path() + " (the session of `qits login`)")
		}
	}
	if err != nil {
		return failure.Failedf("Cannot finish signing this machine out: %v\nRun `qits offboarding` again once that is fixed.", err)
	}
	call.Println("\nThis workstation has left the platform.")
	call.Printf("To sign in again: QITS_DOMAIN=%s qits login\n", domain)
	return nil
}

func workstationDomain(call *handwritten.Call, state *access.State) string {
	if state != nil && strings.TrimSpace(state.Domain) != "" {
		return safetext.Line(state.Domain)
	}
	if read, err := call.Platform.Store().Read(); err == nil && read != nil {
		if at, err := url.Parse(read.IdpURL); err == nil {
			if domain, ok := strings.CutPrefix(at.Hostname(), "idp.qits."); ok {
				return safetext.Line(domain)
			}
		}
	}
	if told := strings.TrimSpace(call.Platform.Env["QITS_DOMAIN"]); told != "" {
		return safetext.Line(told)
	}
	return "<domain>"
}
