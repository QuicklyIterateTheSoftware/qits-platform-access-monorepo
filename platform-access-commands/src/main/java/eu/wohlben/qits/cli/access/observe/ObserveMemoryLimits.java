package eu.wohlben.qits.cli.access.observe;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.ArrayNode;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.platform.Table;

import java.io.PrintStream;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

import static eu.wohlben.qits.cli.access.observe.ObserveTelemetryCommands.cell;
import static eu.wohlben.qits.cli.access.observe.ObserveTelemetryCommands.text;

/**
 * {@code qits observe memory --limits} (qits-3831): qits-maintenance's memory-limit decision for each
 * deployed application, as the landing app's component Memory card shows it: the declared limit, the
 * ten-day working-set peak the rule judges, the headroom between them, and what the rule decided and
 * why. Reads {@code GET /maintenance/api/memory-limits}.
 */
public final class ObserveMemoryLimits {

    private ObserveMemoryLimits() {
    }

    /** The answer with only {@code application}'s decisions, or the answer itself when none is named. */
    static JsonNode only(JsonNode answer, String application) {
        if (application == null || application.isBlank() || !(answer instanceof ObjectNode object)) {
            return answer;
        }
        ObjectNode copy = object.deepCopy();
        ArrayNode kept = copy.putArray("decisions");
        for (JsonNode d : answer.path("decisions")) {
            if (application.strip().equals(text(d, "application"))) {
                kept.add(d);
            }
        }
        return copy;
    }

    /** One table row per decision: application, repository, limit, peak, headroom, OOM kills, decision, reason. */
    public static List<List<String>> rows(JsonNode answer) {
        List<List<String>> rows = new ArrayList<>();
        for (JsonNode d : answer.path("decisions")) {
            rows.add(List.of(cell(text(d, "application"), 60), cell(text(d, "repository"), 60), limit(d),
                    size(d, "workingSetPeakBytes"), headroom(d), String.valueOf(d.path("oomKills").asLong()),
                    cell(decision(d), 40), cell(text(d, "reason"), 20)));
        }
        return rows;
    }

    public static void print(PrintStream out, JsonNode answer) {
        JsonNode window = answer.path("window");
        String span = cell(text(window, "from"), 40) + " to " + cell(text(window, "until"), 40) + " (UTC)";
        List<List<String>> rows = rows(answer);
        if (rows.isEmpty()) {
            out.println("No memory-limit decision for " + span + ": no deployment file declares an application.");
        } else {
            out.println("Memory-limit decisions, ten-day window " + span + ", evaluated "
                    + cell(text(answer, "evaluatedAt"), 40) + ":");
            Table.print(out, "", List.of("APPLICATION", "REPOSITORY", "LIMIT", "PEAK (WORKING SET)", "HEADROOM",
                    "OOM KILLS", "DECISION", "REASON"), rows);
            for (JsonNode d : answer.path("decisions")) {
                StringBuilder why = new StringBuilder(cell(text(d, "explanation"), 400));
                if (!text(d, "heldBecause").isBlank()) {
                    why.append(why.isEmpty() ? "" : "; ").append("held because ")
                            .append(cell(text(d, "heldBecause"), 200));
                }
                if (!text(d, "problem").isBlank()) {
                    why.append(why.isEmpty() ? "" : "; ").append("problem: ").append(cell(text(d, "problem"), 200));
                }
                out.println("  " + cell(text(d, "application"), 60) + " (" + cell(text(d, "file"), 120) + "): "
                        + why);
            }
            out.println("PEAK is the ten-day peak of the process's own memory (container.memory.anon), which the "
                    + "rule judges; HEADROOM is the limit minus that peak.");
        }
        JsonNode budget = answer.path("budget");
        if (budget.isObject()) {
            out.println("Budget: declared limits " + size(budget, "declaredBytes") + ", "
                    + size(budget, "afterRaisesBytes") + " after the raises, of " + size(budget, "budgetBytes")
                    + " (" + budget.path("percent").asLong() + "% of the node's " + size(budget, "nodeBytes")
                    + "); no single limit above " + size(budget, "maxLimitBytes") + ".");
        }
        List<String> unclaimed = new ArrayList<>();
        for (JsonNode u : answer.path("unclaimed")) {
            unclaimed.add(cell(text(u, "service"), 60) + " (limit " + size(u, "limitBytes") + ", last seen "
                    + cell(text(u, "lastDay"), 20) + ")");
        }
        if (!unclaimed.isEmpty()) {
            out.println("Measured but declared by no deployment file: " + String.join(", ", unclaimed) + ".");
        }
    }

    /** What the rule decided, in words: raise to, lower to, keep, held at, or why there is nothing to decide. */
    static String decision(JsonNode d) {
        String reason = text(d, "reason");
        String current = text(d, "current");
        String proposed = text(d, "proposed");
        if (reason.startsWith("RAISE")) {
            return "raise to " + proposed;
        }
        if (reason.startsWith("HELD")) {
            return current.isBlank() ? "held" : "held at " + current;
        }
        return switch (reason) {
            case "LOWER" -> "lower to " + proposed;
            case "KEEP" -> "keep " + current;
            case "NO_LIMIT" -> "no limit declared";
            case "NO_HISTORY" -> "no history yet";
            case "DISABLED" -> "opted out";
            default -> reason.toLowerCase(Locale.ROOT).replace('_', ' ');
        };
    }

    /** The declared limit as written in the deployment file, or "none". */
    private static String limit(JsonNode d) {
        String current = text(d, "current");
        return current.isBlank() ? "none" : cell(current, 20);
    }

    /** The headroom and its share of the limit; "-" where either is unknown. */
    private static String headroom(JsonNode d) {
        JsonNode headroom = d.get("headroomBytes");
        if (headroom == null || !headroom.canConvertToLong() || headroom.isNull()) {
            return "-";
        }
        long value = headroom.asLong();
        String amount = (value < 0 ? "-" : "") + Table.bytes(Math.abs(value));
        JsonNode limit = d.get("currentBytes");
        if (limit == null || limit.isNull() || !limit.canConvertToLong() || limit.asLong() <= 0) {
            return amount;
        }
        return amount + String.format(Locale.ROOT, " (%.0f%%)", 100.0 * value / limit.asLong());
    }

    private static String size(JsonNode node, String field) {
        JsonNode value = node.get(field);
        if (value == null || value.isNull() || !value.canConvertToLong()) {
            return "-";
        }
        return Table.bytes(value.asLong());
    }
}
