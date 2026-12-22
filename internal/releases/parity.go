package releases

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

func parityList(ctx context.Context, call *handwritten.Call) error {
	id, _, err := projectID(ctx, call)
	if err != nil {
		return err
	}
	all, err := get(ctx, call, answer.Path("/release/api/projects/{}/parity", id))
	if err != nil {
		return err
	}
	return call.Print(all, func() {
		wanted, any := call.Text("repository"), false
		for _, r := range all.Items("repositories") {
			name := r.Cell("repoName")
			if wanted != "" && !strings.EqualFold(wanted, name) && !strings.EqualFold(wanted, r.Text("repoId")) {
				continue
			}
			if any {
				fmt.Fprintln(call.Out)
			}
			any = true
			if name == "-" {
				name = r.Cell("repoId")
			}
			fmt.Fprintf(call.Out, "%s at %s: %d unmatched, %d ignored, compared with %s.\n", name, r.Cell("version"), r.Int("unmatched"), r.Int("ignored"),
				about(clean(r.Text("counterpart")), " at ", clean(r.Text("counterpartAt"))))
			var shown []*answer.Value
			for _, e := range r.Items("entries") {
				if !call.On("unmatched") || strings.EqualFold(e.Text("status"), "unmatched") {
					shown = append(shown, e)
				}
			}
			entries(call, shown)
		}
		switch {
		case any:
		case wanted == "":
			fmt.Fprintln(call.Out, "No parity yet: no mirrored app of this project has released a parity report.")
		default:
			fmt.Fprintf(call.Out, "No parity for '%s': it is no mirrored app of this project, or has released no parity report.\n", clean(wanted))
		}
	})
}

func entries(call *handwritten.Call, all []*answer.Value) {
	if len(all) == 0 {
		fmt.Fprintln(call.Out, "No entries.")
		return
	}
	call.Table([]string{"STATUS", "PROVIDER", "OPERATION", "MADE BY", "LACKED BY", "INTRODUCED", "ACTIONS", "REASON"}, rows(all, func(e *answer.Value) []string {
		return []string{e.Cell("status"), e.Cell("provider"), e.Cell("operationId"), e.Cell("madeBy"), e.Cell("lackedBy"), introduced(e), actions(e), e.Cell("reason")}
	}))
}

func introduced(e *answer.Value) string {
	text := strings.Join(append([]string{e.Text("introduction.shortSha")}, e.Texts("introduction.tickets")...), " ")
	return answer.Dash(answer.Line(strings.TrimSpace(text)))
}

// actions are what was done about the entry.
func actions(e *answer.Value) string {
	var done []string
	for _, kind := range []string{"add", "remove", "ignore"} {
		a := e.At("actions." + kind)
		if !a.Object() {
			continue
		}
		text := about(about(kind, " ", a.Text("ticket")), " ", a.Text("request"))
		if a.Text("state") == "pending" {
			text += " (pending)"
		}
		done = append(done, answer.Line(text))
	}
	return answer.Dash(strings.Join(done, "; "))
}

// parityReport shows what the fold of a request adds and closes.
func parityReport(call *handwritten.Call, label string, said *answer.Value) {
	p := said.At("parity")
	at := about("", " at ", short(said.Text("sha"), 12))
	if !p.Object() {
		fmt.Fprintf(call.Out, "No parity report for %s%s yet: its fold has not run `check pact parity`, or the repository mirrors no other app.\n", clean(label), at)
		return
	}
	fmt.Fprintf(call.Out, "Parity of %s (%s%s) with %s: %d unmatched, %d ignored.\n", clean(p.Text("repository")), clean(label), at,
		about(clean(p.Text("counterpart")), " at ", clean(p.Text("counterpartAt"))), p.Int("unmatched"), p.Int("ignored"))
	released := p.At("main")
	if released.Object() {
		fmt.Fprintf(call.Out, "Compared with the release %s (%d unmatched): %d added, %d closed.\n", clean(released.Text("version")),
			released.Int("unmatched"), len(p.Items("added")), len(p.Items("closed")))
	} else {
		fmt.Fprintln(call.Out, "No release to compare with: nothing added or closed is shown.")
	}
	for _, failed := range p.Texts("failures") {
		fmt.Fprintln(call.Out, "failure: "+clean(failed))
	}
	if released.Object() {
		fmt.Fprintln(call.Out, "\nAdded by this fold:")
		entries(call, p.Items("added"))
		fmt.Fprintln(call.Out, "\nClosed by this fold:")
		if len(p.Items("closed")) == 0 {
			fmt.Fprintln(call.Out, "No entries.")
		} else {
			call.Table([]string{"NOW", "PROVIDER", "OPERATION", "MADE BY", "INTRODUCED"}, rows(p.Items("closed"), func(e *answer.Value) []string {
				return []string{e.Cell("now"), e.Cell("provider"), e.Cell("operationId"), e.Cell("madeBy"), introduced(e)}
			}))
		}
	}
	fmt.Fprintln(call.Out, "\nEvery entry:")
	entries(call, p.Items("entries"))
}

func entry(call *handwritten.Call) body {
	return body{"provider": call.Text("provider"), "operationId": call.Text("operation"), "madeBy": call.Text("made-by")}
}

func parityTicket(ctx context.Context, call *handwritten.Call) error {
	return act(ctx, call, "tickets", entry(call).add(call, "kind"))
}

func parityIgnore(ctx context.Context, call *handwritten.Call) error {
	if n := len([]rune(call.Text("reason"))); n > 500 {
		return failure.Usagef("--reason has %d characters; at most 500.", n)
	}
	err := act(ctx, call, "ignores", entry(call).add(call, "reason"))
	if status(err) == http.StatusForbidden {
		return failure.Failedf("%v\nIgnoring a parity entry is for a person holding qits:admin. File a ticket instead (`qits parity ticket --kind add|remove ...`), or ask a person to ignore it.", err)
	}
	return err
}

func act(ctx context.Context, call *handwritten.Call, what string, b body) error {
	id, _, err := projectID(ctx, call)
	if err != nil {
		return err
	}
	said, err := send(ctx, call, http.MethodPost, answer.Path("/release/api/projects/{}/parity/"+what, id), b)
	if err != nil {
		return err
	}
	return call.Print(said, func() {
		of := clean(fmt.Sprintf("%s %s (made by %s)", b["provider"], b["operationId"], b["madeBy"]))
		if said.Text("kind") == "ignore" {
			fmt.Fprintf(call.Out, "ignore of %s (%s): commit %s on %s, release request %s.\nreason: %s\n", of, said.Cell("state"),
				short(said.Text("commit"), 12), said.Cell("branch"), said.Cell("request"), said.Cell("reason"))
		} else {
			fmt.Fprintf(call.Out, "%s ticket %s for %s (%s).\n", said.Cell("kind"), said.Cell("ticket"), of, said.Cell("state"))
		}
		fmt.Fprintf(call.Out, "by %s\n", about(said.Cell("actor"), " at ", when(said, "at")))
	})
}
