package adhoc

import (
	"bytes"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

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
// tried: typing did not call it off.
func removalNote(one placed, tried bool) string {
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
		why = "has not heard of it: clear its prompt, which has text that is not sent · "
	case "MENU":
		why = "has not heard of it: a menu is open · "
	}
	off := "typing calls it off"
	if tried {
		off = "F3 and Delete call it off"
	}
	return why + "is removed once nothing is left to push · " + off + " "
}

// keypad are the codes of the number pad in the kitty protocol that write: its
// digits, its signs and Enter.
const keypadFrom, keypadTo = 57399, 57416

// writes says whether raw is a text or an Enter of the person, in any form that a
// terminal gives it. Arrows, F keys, commands with Ctrl and what the terminal
// says by itself are none.
func writes(raw []byte) bool {
	switch {
	case len(raw) == 0 || automatic.Match(raw):
		return false
	case raw[0] != 0x1b:
		return raw[0] >= ' ' && raw[0] != 0x7f || raw[0] == '\r' || raw[0] == '\n'
	case bytes.Equal(raw, pasteStart), string(raw) == "\x1b\r", string(raw) == "\x1b\n": // Alt and Enter is a new line
		return true
	case len(raw) == 3 && raw[1] == 'O': // the number pad
		return raw[2] == 'M' || raw[2] == 'X' || raw[2] >= 'j' && raw[2] <= 'y'
	case len(raw) < 4 || raw[1] != '[':
		return false
	}
	parts := strings.Split(string(raw[2:len(raw)-1]), ";")
	code, modifier := parts[0], ""
	if len(parts) > 1 {
		modifier = parts[1]
	}
	switch last := raw[len(raw)-1]; {
	case last == '~' && code == "27" && len(parts) == 3: // as xterm tells a key with Shift
		code = parts[2]
	case last != 'u':
		return false
	}
	modifier, event, _ := strings.Cut(modifier, ":")
	key, _ := strconv.Atoi(strings.Split(code, ":")[0])
	bits, _ := strconv.Atoi(modifier)
	if command := max(bits-1, 0) & 0b111110; event == "3" || command != 0 && key != '\r' {
		return false
	}
	return key == '\r' || key >= ' ' && key != 0x7f && (key < 0xe000 || key > 0xf8ff) || key >= keypadFrom && key <= keypadTo
}

// wrote calls off the removal of the agent that is shown when the person writes
// to it: the platform cannot tell their words in the terminal from its own. What
// answers a dialog is no word to the agent, whereas typing while it is still
// starting still calls the removal off.
func (a *agent) wrote(raw []byte) {
	c := a.crew
	if c == nil || c.at.ID == "" || c.over || a.dialog || !writes(raw) {
		return
	}
	if c.wroteAt == nil {
		c.wroteAt = map[string]time.Time{}
	}
	c.wroteAt[c.at.ID] = time.Now()
	for _, one := range c.all {
		if one.ID == c.at.ID && one.Asked && c.tries(one) {
			a.keeps(c.ctx, one, "you typed, so ")
		}
	}
}

// calledOffSince is wrote for a removal that was asked for elsewhere, of which
// this terminal has learned only now.
func (a *agent) calledOffSince() {
	c := a.crew
	for _, one := range slices.Clone(c.all) {
		if at, ok := c.wroteAt[one.ID]; ok && one.leaving() && !one.AskedAt.IsZero() && at.After(one.AskedAt) && c.tries(one) {
			a.keeps(c.ctx, one, "you typed since, so ")
		}
	}
}

// tried says whether typing has tried already to call off this removal of the agent.
func (c *crew) tried(one placed) bool {
	at, ok := c.keptOnce[one.ID]
	return ok && (at.IsZero() || one.AskedAt.IsZero() || at.Equal(one.AskedAt)) // zero: it was asked for here, and no look has told when
}

// tries notes that typing calls the removal off, which it does once: the person
// has seen a refusal, and every look and key would ask again.
func (c *crew) tries(one placed) bool {
	if c.tried(one) {
		return false
	}
	if c.keptOnce == nil {
		c.keptOnce = map[string]time.Time{}
	}
	c.keptOnce[one.ID] = one.AskedAt
	return true
}

// isRemoved notes that the platform has removed the agent, before a look tells so.
func (c *crew) isRemoved(agent string) {
	if c.at.ID == agent {
		c.removed = agent
	}
	c.gone[agent] = true // a look that is under way still has it
	is := func(one placed) bool { return one.ID == agent }
	c.all, c.agents = slices.DeleteFunc(slices.Clone(c.all), is), slices.DeleteFunc(slices.Clone(c.agents), is)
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
	if asked {
		delete(c.wroteAt, agent) // it was before
		delete(c.keptOnce, agent)
	}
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
		off := "Your message to it calls the removal off, and so does typing in its `qits agents adhoc` terminal."
		if byAgent(call) { // whose message does not
			off = "A message of the person who leads it calls the removal off."
		}
		if gone, last, err = all.resolve(ctx, at.ID); err == nil && !gone {
			call.Warn("%s was told what is not pushed. It pushes or discards that, and the platform removes it once it is idle and nothing is left. "+
				"If something is left, it stays, and `qits agents adhoc list` says why. %s", at.full(), off)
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
	why := "has work that is nowhere else, or its workspace cannot be asked"
	if codeOf(err) == codeBusy {
		why = "is busy"
	}
	return failure.Failedf("%s %s: %v\n%s, or add --force to lose what it has.", at.full(), why, err, what)
}
