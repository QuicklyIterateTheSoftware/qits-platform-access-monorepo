package network

import (
	"bufio"
	"context"
	"errors"
	"net/url"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/registry"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/repo"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

var offboarding = handwritten.Command{NoMCP: onThisMachine, Behaves: handwritten.Local, Run: leave, Command: index.Command{
	Command: "offboarding",
	Summary: "Leaves the platform from this workstation in one command, the counterpart of `qits onboarding`.",
	Notes: []string{
		"First it revokes this machine's network-access device, through the companion and before the companion goes, then removes the companion's container, its key's volume and access.json, exactly as `qits network-access down --revoke` does.",
		"Then it signs this machine out: it stops and disables the qits-session-daemon user service, takes the qits blocks out of the npm, Maven and Go files `qits registry-login --configure` wrote and its entry out of the Docker config, and deletes registries.json, git.json (the Git sign-in) and t.json (the session of `qits login`).",
		"To join again, mint a fresh onboarding token and run: curl -fsSL -H 'Qits-Key: <key>' https://public.qits.<domain>/onboarding | QITS_ONBOARDING_TOKEN=<token> sh (the key is the part of the token between qits_onb_<kind>_ and the ~; the line minted with the token is this one, filled in)",
		"Without --yes it lists what it removes and asks for a yes on the terminal; with no terminal and no --yes it refuses.",
		"When the revoke is refused (not signed in, a 401 or 403, network-access out of reach) it stops before removing anything and says why. --force removes this machine's side anyway and says that the device is still active: revoke it on the network-access page.",
		"Revoking takes qits:admin. On a machine that has not joined and is not signed in it says so and exits 0. With QITS_TOKEN or inside the platform it refuses.",
		"Left as they are: Git's credential helper line for the git host, docker-credential-qits, the session daemon's unit file, and the qits binary.",
	},
	Examples: []string{"qits offboarding", "qits offboarding --dry-run", "qits offboarding --yes", "qits offboarding --yes --force"},
	ExitCodes: []string{"Left (with --force, also when the device could not be revoked), or nothing to leave.",
		"The platform refused the revoke or cannot be reached, docker or a file failed, or the answer to the question was not yes.",
		"Used wrongly, not signed in while a device is to be revoked, no terminal to ask on and no --yes, or not on a workstation.",
		"Docker is missing or not running while a companion is to be removed."},
	NoOutput: true, Args: []index.Arg{
		{Key: "yes", Options: []string{"--yes"}, Type: "boolean", Description: "Do not ask for the confirmation."},
		{Key: "force", Options: []string{"--force"}, Type: "boolean", Description: "When the device cannot be revoked, remove this machine's side anyway."},
		dryRun("Remove nothing; list what offboarding would do."),
	},
}}

func leave(ctx context.Context, call *handwritten.Call) error {
	m, env, store := machineOf(call), call.Platform.Env, call.Platform.Store()
	if err := env.OnWorkstation("qits offboarding is for a workstation: with QITS_TOKEN or inside the platform there is no sign-in or device of this machine to remove."); err != nil {
		return err
	}
	logins := registry.Logins{Dir: m.dir}
	state, err := m.state()
	if err != nil {
		return err
	}
	session, git := repo.Exists(store.Path()), repo.Exists(store.GitPath())
	if state == nil && !session && !git && !logins.Configured() {
		m.Printf("Nothing to leave: this workstation has not joined the platform and nobody is signed in here (%s).\n", m.dir)
		return nil
	}
	domain := m.domain(state)

	var plan []string
	if state != nil {
		if state.PeerID != "" {
			plan = append(plan, "revoke the device "+safetext.Line(state.PeerID)+" at network-access, through the companion")
		}
		plan = append(plan, "run "+line(removeContainer), "run "+line(removeVolume), "delete "+access.Path(m.dir))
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
	if m.On("dry-run") {
		m.Println("dry run: nothing ran; offboarding would, in order:\n" + steps)
		return nil
	}
	if !m.On("yes") {
		if !m.Terminal {
			return failure.Usagef("qits offboarding asks before it removes anything, and there is no terminal to ask on: pass --yes (or --dry-run to see what it would do).")
		}
		m.Printf("This workstation leaves the platform:\n%s\nType yes to leave: ", steps)
		typed, _ := bufio.NewReader(m.In).ReadString('\n')
		if !strings.EqualFold(strings.TrimSpace(typed), "yes") {
			return failure.Failedf("Nothing was removed.")
		}
	}

	stillActive := ""
	if state != nil {
		if stillActive, err = m.leaveNetwork(ctx, state, session); err != nil {
			return err
		}
	}
	if said, ok := registry.StopDaemon(ctx, env); !ok {
		m.Warn("%s", said)
	} else if said != "" {
		m.Println(said)
	}
	done, err := logins.Remove()
	for _, line := range done {
		m.Println(line)
	}
	if err == nil && git {
		if err = store.DeleteGit(); err == nil {
			m.Println("deleted " + store.GitPath() + " (the Git sign-in)")
		}
	}
	if err == nil && session {
		if err = store.Delete(); err == nil {
			m.Println("deleted " + store.Path() + " (the session of `qits login`)")
		}
	}
	if err != nil {
		return failure.Failedf("Cannot finish signing this machine out: %v\nRun `qits offboarding` again once that is fixed.", err)
	}
	if stillActive == "" {
		m.Println("\nThis workstation has left the platform.")
	} else {
		m.Printf("\nThis workstation's side is removed, but its device %s is STILL ACTIVE: revoke it on the network-access page.\n", safetext.Line(stillActive))
	}
	m.Printf("To join again, mint a fresh onboarding token and run:\n  curl -fsSL -H 'Qits-Key: <key>' https://public.qits.%s/onboarding | QITS_ONBOARDING_TOKEN=<token> sh\n(the key is the part of the token between qits_onb_<kind>_ and the ~; the line minted with the token is this one, filled in)\n", domain)
	return nil
}

// leaveNetwork revokes the device and removes the companion. It returns the
// device when --force went on without the revoke.
func (m machine) leaveNetwork(ctx context.Context, state *access.State, signedIn bool) (string, error) {
	force := m.On("force")
	stopped := func(err error, what string) error {
		var known *failure.Error
		if errors.As(err, &known) {
			known.Message += "\nNothing was removed: " + what + ". Fix that and run `qits offboarding` again, or pass --force to remove this machine's side anyway (the device then stays active until it is revoked on the network-access page)."
		}
		return err
	}
	d, noDocker := dockerOf(m.Platform.Env)
	if noDocker != nil {
		if !force {
			return "", stopped(noDocker, "the companion cannot be removed without Docker")
		}
		m.Warn("warning: %v The companion's container and volume stay; remove them with `docker rm -f %s` and `docker volume rm %s` later.", noDocker, container, volume)
	}
	stillActive := ""
	if state.PeerID != "" {
		if err := m.revoke(ctx, state.PeerID); err != nil {
			id := safetext.Line(state.PeerID)
			if !force {
				return "", stopped(err, "the device "+id+" could not be revoked")
			}
			stillActive = state.PeerID
			why, _, _ := strings.Cut(err.Error(), "\n")
			m.Warn("warning: the device %s could not be revoked (%s); --force removes this machine's side anyway, and the device stays active until it is revoked on the network-access page.", id, safetext.Line(why))
		}
	}
	if signedIn { // the git host's address comes from the session
		m.gitFollows(ctx, "")
	}
	if noDocker == nil {
		if err := m.removeCompanion(ctx, d, state, true, false); err != nil {
			return "", err
		}
		m.Println("the companion is removed; platform calls go direct")
	} else if err := access.Delete(m.dir); err != nil {
		return "", failure.Failedf("Cannot delete %s: %v", access.Path(m.dir), err)
	}
	m.remind(ctx, state)
	return stillActive, nil
}

// domain is the platform's, for the line that joins again.
func (m machine) domain(state *access.State) string {
	if state != nil && strings.TrimSpace(state.Domain) != "" {
		return safetext.Line(state.Domain)
	}
	if read, err := m.Platform.Store().Read(); err == nil && read != nil {
		if at, err := url.Parse(read.IdpURL); err == nil {
			if domain, ok := strings.CutPrefix(at.Hostname(), "idp.qits."); ok {
				return safetext.Line(domain)
			}
		}
	}
	if told := strings.TrimSpace(m.Platform.Env["QITS_DOMAIN"]); told != "" {
		return safetext.Line(told)
	}
	return "<domain>"
}
