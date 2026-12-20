package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.Table;

import java.io.PrintStream;
import java.util.ArrayList;
import java.util.List;
import java.util.function.Predicate;

/**
 * How the parity commands print CLI/landing parity (qits-3721): {@code qits release-request parity}
 * (one request's report) and {@code qits parity list} (each app at its newest release). Every value
 * comes from pact files, commit subjects and people's reasons, so each goes through {@link SafeText}.
 * <p>
 * Read defensively: an entry's {@code introduction} is absent when its commit could not be traced,
 * a report's {@code main} is null when there is no release to compare with, and an entry's actions
 * are each null until done.
 */
final class ParityTables {

    private ParityTables() {
    }

    static String text(JsonNode node, String field) {
        JsonNode value = node == null ? null : node.get(field);
        return value == null || value.isNull() || value.isMissingNode() ? "" : SafeText.line(value.asText());
    }

    /** {@code 4539b547c qits-3830}: the commit that introduced the interaction and its tickets; a dash when untraced. */
    static String introduced(JsonNode entry) {
        JsonNode introduction = entry.get("introduction");
        if (introduction == null || !introduction.isObject()) {
            return "-";
        }
        List<String> parts = new ArrayList<>();
        String sha = text(introduction, "shortSha");
        if (!sha.isEmpty()) {
            parts.add(sha);
        }
        introduction.path("tickets").forEach(t -> parts.add(SafeText.line(t.asText())));
        return parts.isEmpty() ? "-" : String.join(" ", parts);
    }

    /** {@code add qits-900; ignore csc-rr-2}: what was done about the entry, from the parity view; a dash for nothing. */
    static String actions(JsonNode entry) {
        JsonNode actions = entry.get("actions");
        if (actions == null || !actions.isObject()) {
            return "-";
        }
        List<String> done = new ArrayList<>();
        for (String kind : List.of("add", "remove", "ignore")) {
            JsonNode action = actions.get(kind);
            if (action == null || !action.isObject()) {
                continue;
            }
            String what = "ignore".equals(kind) ? text(action, "request") : text(action, "ticket");
            String state = text(action, "state");
            done.add(kind + (what.isEmpty() ? "" : " " + what) + ("pending".equals(state) ? " (pending)" : ""));
        }
        return done.isEmpty() ? "-" : String.join("; ", done);
    }

    /** One row per entry: STATUS, PROVIDER, OPERATION, MADE BY, LACKED BY, INTRODUCED, [ACTIONS,] REASON. */
    static void printEntries(PrintStream out, String indent, Iterable<JsonNode> entries, boolean withActions,
            Predicate<JsonNode> shown) {
        List<List<String>> rows = new ArrayList<>();
        for (JsonNode e : entries) {
            if (!shown.test(e)) {
                continue;
            }
            List<String> row = new ArrayList<>(List.of(
                    Table.cell(text(e, "status"), 10),
                    Table.cell(text(e, "provider"), 40),
                    Table.cell(text(e, "operationId"), 48),
                    Table.cell(text(e, "madeBy"), 32),
                    Table.cell(text(e, "lackedBy"), 32),
                    Table.cell(introduced(e), 40)));
            if (withActions) {
                row.add(Table.cell(actions(e), 48));
            }
            String reason = text(e, "reason");
            row.add(Table.cell(reason.isEmpty() ? "-" : reason, 80));
            rows.add(row);
        }
        List<String> headers = new ArrayList<>(List.of("STATUS", "PROVIDER", "OPERATION", "MADE BY", "LACKED BY",
                "INTRODUCED"));
        if (withActions) {
            headers.add("ACTIONS");
        }
        headers.add("REASON");
        if (rows.isEmpty()) {
            out.println(indent + "No entries.");
        } else {
            Table.print(out, indent, headers, rows);
        }
    }

    /** One request's parity report: what it compares, the counts, what the fold adds and closes, then every entry. */
    static void printReport(PrintStream out, String requestLabel, JsonNode answer) {
        JsonNode parity = answer.get("parity");
        String sha = text(answer, "sha");
        if (parity == null || !parity.isObject()) {
            out.println("No parity report for " + requestLabel + (sha.isEmpty() ? "" : " at " + shortSha(sha))
                    + " yet: its fold has not run `check pact parity`, or the repository mirrors no other app.");
            return;
        }
        out.println("Parity of " + text(parity, "repository") + " (" + requestLabel
                + (sha.isEmpty() ? "" : " at " + shortSha(sha)) + ") with " + text(parity, "counterpart")
                + (text(parity, "counterpartAt").isEmpty() ? "" : " at " + text(parity, "counterpartAt")) + ": "
                + parity.path("unmatched").asInt() + " unmatched, " + parity.path("ignored").asInt() + " ignored.");
        JsonNode main = parity.get("main");
        if (main != null && main.isObject()) {
            out.println("Compared with the release " + text(main, "version") + " (" + main.path("unmatched").asInt()
                    + " unmatched): " + parity.path("added").size() + " added, " + parity.path("closed").size()
                    + " closed.");
        } else {
            out.println("No release to compare with: nothing added or closed is shown.");
        }
        parity.path("failures").forEach(f -> out.println("failure: " + SafeText.line(f.asText())));
        if (main != null && main.isObject()) {
            out.println();
            out.println("Added by this fold:");
            printEntries(out, "  ", parity.path("added"), false, e -> true);
            out.println();
            out.println("Closed by this fold:");
            List<List<String>> closed = new ArrayList<>();
            parity.path("closed").forEach(e -> closed.add(List.of(
                    Table.cell(text(e, "now"), 10),
                    Table.cell(text(e, "provider"), 40),
                    Table.cell(text(e, "operationId"), 48),
                    Table.cell(text(e, "madeBy"), 32),
                    Table.cell(introduced(e), 40))));
            if (closed.isEmpty()) {
                out.println("  No entries.");
            } else {
                Table.print(out, "  ", List.of("NOW", "PROVIDER", "OPERATION", "MADE BY", "INTRODUCED"), closed);
            }
        }
        out.println();
        out.println("Every entry:");
        printEntries(out, "  ", parity.path("entries"), false, e -> true);
    }

    /** The action row a ticket or an ignore answered, in one or two lines. */
    static void printAction(PrintStream out, String entryLabel, JsonNode action) {
        String kind = text(action, "kind");
        String state = text(action, "state");
        String by = text(action, "actor");
        String at = text(action, "at");
        if ("ignore".equals(kind)) {
            out.println("ignore of " + entryLabel + " (" + state + "): commit "
                    + shortSha(text(action, "commit")) + " on " + text(action, "branch") + ", release request "
                    + orDash(text(action, "request")) + ".");
            out.println("reason: " + orDash(text(action, "reason")));
        } else {
            out.println(kind + " ticket " + orDash(text(action, "ticket")) + " for " + entryLabel + " (" + state
                    + ").");
        }
        out.println("by " + orDash(by) + (at.isEmpty() ? "" : " at " + Table.time(at)));
    }

    static String shortSha(String sha) {
        return sha.length() > 12 ? sha.substring(0, 12) : orDash(sha);
    }

    private static String orDash(String value) {
        return value.isEmpty() ? "-" : value;
    }
}
