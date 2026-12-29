package adhoc

import (
	"context"
	"net/http"
	"unicode/utf8"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

// The removal of an agent that has work which is not pushed: the platform has
// the agent resolve that, and then removes it, whether qits is open or not
// (qits-5852).

// errNoResolve is of a platform from before that.
var errNoResolve = failure.Failedf("This platform cannot have the agent resolve its work before the removal yet.")

// leaving says that the agent resolves its work, and is removed after it.
func (one placed) leaving() bool { return one.Asked && one.Kept == "" }

const removalOf = adhocPath + "/{}/removal"

// resolve has the agent resolve what it has, and be removed then. gone: nothing
// was left, so it is removed; last is that of remove.
func (s service) resolve(ctx context.Context, agent string) (gone, last bool, err error) {
	said, err := s.call(ctx, http.MethodPost, answer.Path(removalOf, agent), nil)
	switch {
	case isGone(err):
		return true, false, nil
	case isMissing(err):
		return false, false, errNoResolve
	case err != nil:
		return false, false, err
	}
	return said.Text("removed.agentId") != "", said.True("removed.workspaceRemoved"), nil
}

// keep calls the removal off, and forgets why the last one ended.
func (s service) keep(ctx context.Context, agent string) error {
	_, err := s.call(ctx, http.MethodDelete, answer.Path(removalOf, agent), nil)
	return err
}

// resolvable says whether what refused a removal is something that the agent can resolve.
func resolvable(of placed, code string) bool {
	return of.Running && (code == codeLeftoverWork || code == codeBusy)
}

// removalNote is what the heading says of the removal of the agent that is shown.
func removalNote(one placed) string {
	switch {
	case one.Kept != "":
		return "it stays: " + one.Kept + " "
	case !one.Asked:
		return ""
	}
	why := ""
	switch one.HeldBy { // it has not heard of it yet
	case "NOTIFICATIONS_BLOCKED":
		why = "has not heard of it, for notifications are blocked (F12) · "
	case "DIALOG":
		why = "has not heard of it: answer its question first · "
	case "DRAFT", "LINE_BUSY":
		why = "has not heard of it: its prompt has text that is not sent · "
	case "MENU":
		why = "has not heard of it: a menu is open · "
	}
	return why + "is removed once nothing is left to push · F3 and Delete, or a message, calls it off "
}

// layRemoval puts it into the heading, unless something else is noted there.
func (a *agent) layRemoval(one placed) {
	c, note := a.crew, removalNote(one)
	if a.head.note == "" || a.head.note == c.removal {
		a.head.note = note
	}
	c.removal = note
}

// sent says whether raw sends a message of the person: Enter behind a text. A
// single key before it is an answer in a dialog.
func (a *agent) sent(raw []byte) bool {
	switch text := string(raw); {
	case keyOf(raw) == "enter":
		n := a.letters
		a.letters = 0
		return n > 1
	case text == "\x03":
		a.letters = 0
	case raw[0] >= ' ' && raw[0] != 0x7f: // also of a paste
		a.letters += utf8.RuneCount(raw)
	}
	return false
}

// callsOff keeps the agent that is shown: the person has written to it. The
// platform cannot tell their words in the terminal from its own.
func (a *agent) callsOff(ctx context.Context) {
	c := a.crew
	for i := range c.all {
		if one := &c.all[i]; one.ID == c.at.ID && one.Asked {
			a.keeps(ctx, *one, "you wrote to it, so ")
		}
	}
}

// keeps calls the removal of an agent off.
func (a *agent) keeps(ctx context.Context, of placed, why string) {
	c := a.crew
	c.marks(of.ID, false)
	a.gather(c.all, false)
	c.goesOn(ctx, of, keeping, func(ctx context.Context, e *errand) error {
		err := c.l.all.keep(ctx, of.ID)
		out := parted{of: of, errand: e, keeps: true, err: err, why: why}
		if of.Kept != "" && err == nil { // it had stayed anyway
			return nil
		}
		c.partings <- out
		return nil
	})
}

// marks has the list say it before the next look does.
func (c *crew) marks(agent string, asked bool) {
	for _, list := range [][]placed{c.all, c.agents} {
		for i := range list {
			if list[i].ID == agent {
				list[i].Asked, list[i].Kept, list[i].HeldBy = asked, "", ""
			}
		}
	}
}

// asksRemoval removes the agent for `qits agents adhoc remove`. stays: it
// resolves its work first, and the platform removes it then.
func asksRemoval(ctx context.Context, call *handwritten.Call, all workspaces, at placed) (last, stays bool, err error) {
	if call.On("force") && call.On("resolve") {
		return false, false, failure.Usagef("--resolve keeps the work and --force loses it: take one of them.")
	}
	if call.On("resolve") {
		var gone bool
		if gone, last, err = all.resolve(ctx, at.ID); err == nil && !gone {
			call.Warn("%s was told what is not pushed. It pushes or discards that, and the platform removes it once it is idle and nothing is left. "+
				"If something is left, it stays, and `qits agents adhoc list` says why. A message of its person to it calls the removal off.", at.full())
			return false, true, nil
		}
	} else {
		last, err = all.remove(ctx, at.ID, call.On("force"))
	}
	code := codeOf(err)
	switch {
	case resolvable(at, code):
		return false, false, workLeft(at, err, "Add --resolve to have the agent push or discard it, and be removed then")
	case code == codeLeftoverWork:
		return false, false, workLeft(at, err, "Restore it and push the work")
	}
	return last, false, err
}

func workLeft(at placed, err error, what string) error {
	return failure.Failedf("%s has work that is nowhere else, or its workspace cannot be asked: %v\n%s, or add --force to lose it.", at.full(), err, what)
}
