package eu.wohlben.qits.cli.access.observe;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.complete.ProjectSource;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.access.projects.ProjectsApi;
import eu.wohlben.qits.cli.tui.api.Completes;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.PrintStream;
import java.math.BigDecimal;
import java.math.MathContext;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.UUID;

import static eu.wohlben.qits.cli.access.observe.ObserveTelemetryCommands.add;
import static eu.wohlben.qits.cli.access.observe.ObserveTelemetryCommands.cell;
import static eu.wohlben.qits.cli.access.observe.ObserveTelemetryCommands.printJson;
import static eu.wohlben.qits.cli.access.observe.ObserveTelemetryCommands.text;

/**
 * {@code qits observe rules list|show} (ticket qits-3215): the metric rules a deployed repository
 * declares and qits-observability evaluates, each with its state (OK, WARN, CRIT, NO_DATA,
 * INVALID), the value behind it and, for one rule, its transitions and recent evaluation points.
 * Reads {@code GET /observability/api/rules} and {@code /rules/{repositoryId}/{ruleId}}.
 * <p>
 * A rule's description, note and error come from the repository that declares it, so every value
 * goes through {@link SafeText}.
 */
@TuiCommand(interaction = Interaction.PLAIN, effect = Effect.READ)
@CommandLine.Command(name = "rules", mixinStandardHelpOptions = true,
        subcommands = {ObserveRulesCommand.ListCommand.class, ObserveRulesCommand.ShowCommand.class},
        description = {"Metric rules: the thresholds a deployed repository declares over its own metrics, "
                + "evaluated by qits-observability. A rule is OK, WARN or CRIT, has NO_DATA when its metric "
                + "has not arrived, and is INVALID when it cannot be evaluated.",
                "list reads the rules, not-OK first; show one rule with its transitions and evaluation points."})
public class ObserveRulesCommand implements Runnable {

    static final List<String> STATES = List.of("OK", "WARN", "CRIT", "NO_DATA", "INVALID");
    private static final String SEGMENT = "[A-Za-z0-9][A-Za-z0-9._-]*";

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    /** A number for a person: four significant digits, no exponent; the text as it came when it is no number. */
    static String number(JsonNode node, String field) {
        JsonNode value = node.get(field);
        if (value == null || value.isNull()) {
            return "";
        }
        if (!value.isNumber()) {
            return value.asText();
        }
        BigDecimal rounded = value.decimalValue().round(new MathContext(4));
        return rounded.signum() == 0 ? "0" : rounded.stripTrailingZeros().toPlainString();
    }

    static String segment(String name, String value) throws CliFailure {
        String wanted = value == null ? "" : value.strip();
        if (!wanted.matches(SEGMENT)) {
            throw new CliFailure(name + " must be letters, digits, '.', '_' or '-', as `qits observe rules list` "
                    + "shows it, not '" + SafeText.line(value) + "'.", CliFailure.USAGE);
        }
        return wanted;
    }

    /** What list and show print for a rule that is not plainly evaluated: warming up, a note, an error. */
    static String marker(JsonNode rule) {
        List<String> parts = new ArrayList<>();
        if (rule.path("warmingUp").asBoolean()) {
            parts.add("warming up");
        }
        if (!text(rule, "error").isEmpty()) {
            parts.add("error: " + text(rule, "error"));
        }
        if (!text(rule, "note").isEmpty()) {
            parts.add("note: " + text(rule, "note"));
        }
        return String.join("; ", parts);
    }

    @TuiCommand(interaction = Interaction.PLAIN, effect = Effect.READ)
    @CommandLine.Command(name = "list", mixinStandardHelpOptions = true,
            description = {"The metric rules of every deployed repository, the ones that are not OK first: state, "
                    + "since when, repository, rule, the value, the warn and crit thresholds and the description. "
                    + "A last column says when a rule is warming up (its window is not covered yet), carries a "
                    + "note, or has an error.",
                    "Reads GET /observability/api/rules. The repository id and rule id are what show takes."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits observe rules list",
                    "  qits observe rules list --project qits --state CRIT",
                    "  qits observe rules list --repository-id <repo> -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE,
                    "1:The platform refused (the message names the status), or cannot be reached.",
                    "2:Used wrongly (for example a --state that is none of the five), not signed in, or the "
                            + "session ended."})
    public static class ListCommand extends ObserveTelemetryCommands.TelemetryRead {

        @Completes(ProjectSource.class)
        @CommandLine.Option(names = "--project", paramLabel = "<project>",
                description = "Only the rules of this project: its id or its slug.")
        String project;

        @CommandLine.Option(names = "--repository-id", paramLabel = "<id>",
                description = "Only the rules of this repository (its id).")
        String repositoryId;

        @CommandLine.Option(names = "--state", paramLabel = "<OK|WARN|CRIT|NO_DATA|INVALID>",
                description = "Only rules in this state.")
        String state;

        @CommandLine.Option(names = "--projects-url", paramLabel = "<url>",
                description = "The projects service's base URL, without /projects, used to look a slug up. "
                        + "Default: QITS_PROJECTS_URL, else the session's idp address with `idp` swapped for "
                        + "`projects`.")
        String projectsUrl;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json();
            String wanted = state == null ? null : state.strip().toUpperCase(Locale.ROOT);
            if (wanted != null && !STATES.contains(wanted)) {
                throw new CliFailure("--state must be OK, WARN, CRIT, NO_DATA or INVALID, not '"
                        + SafeText.line(state) + "'.", CliFailure.USAGE);
            }
            List<String> query = new ArrayList<>();
            add(query, "project", projectId(context));
            add(query, "repositoryId", repositoryId);
            add(query, "state", wanted);
            JsonNode answer = rules(context, "", query);
            if (json) {
                printJson(context.out(), answer);
                return 0;
            }
            List<List<String>> rows = new ArrayList<>();
            for (JsonNode rule : answer.path("rules")) {
                rows.add(List.of(cell(text(rule, "state"), 8), Table.time(text(rule, "since")),
                        cell(text(rule, "repositoryId") + (text(rule, "repoName").isEmpty() ? ""
                                : " " + text(rule, "repoName")), 80),
                        cell(text(rule, "ruleId"), 40), cell(number(rule, "value"), 12),
                        cell(number(rule, "warn"), 12), cell(number(rule, "crit"), 12),
                        cell(text(rule, "description"), 80), cell(marker(rule), 80)));
            }
            if (rows.isEmpty()) {
                context.out().println("No metric rules.");
                return 0;
            }
            Table.print(context.out(), "",
                    List.of("STATE", "SINCE", "REPOSITORY", "RULE", "VALUE", "WARN", "CRIT", "DESCRIPTION", "NOTE"),
                    rows);
            return 0;
        }

        /** The project's id: a uuid goes as it is, a slug or a name is looked up in the projects service. */
        private String projectId(CliContext context) throws CliFailure, InterruptedException {
            if (project == null || project.isBlank()) {
                return null;
            }
            String wanted = project.strip();
            try {
                UUID.fromString(wanted);
                return wanted;
            } catch (IllegalArgumentException notAUuid) {
                return text(ProjectsApi.connect(context, projectsUrl).project(wanted), "id");
            }
        }
    }

    @TuiCommand(interaction = Interaction.PLAIN, effect = Effect.READ)
    @CommandLine.Command(name = "show", mixinStandardHelpOptions = true,
            description = {"One metric rule in full: its state and value, the metric it watches and how, its "
                    + "thresholds, the version that declared it, then its state transitions and the points of its "
                    + "recent evaluation (time, value, state), in the order the service sends them.",
                    "Reads GET /observability/api/rules/{repositoryId}/{ruleId}. -o json prints the service's "
                            + "answer: {\"rule\": ..., \"transitions\": [...], \"points\": [...]}."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits observe rules show 00000000-0000-4000-8000-0000000000a1 latency-p95",
                    "  qits observe rules show <repositoryId> <ruleId> -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE,
                    "1:The platform refused (for example an unknown rule, HTTP 404), or cannot be reached.",
                    "2:Used wrongly (for example a rule id with a slash), not signed in, or the session ended."})
    public static class ShowCommand extends ObserveTelemetryCommands.TelemetryRead {

        @CommandLine.Parameters(index = "0", paramLabel = "<repositoryId>",
                description = "The repository's id, as `qits observe rules list` shows it.")
        String repositoryId;

        @CommandLine.Parameters(index = "1", paramLabel = "<ruleId>",
                description = "The rule's id within its repository.")
        String ruleId;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json();
            String repository = segment("<repositoryId>", repositoryId);
            String rule = segment("<ruleId>", ruleId);
            JsonNode answer = rules(context, "/" + repository + "/" + rule, List.of());
            if (json) {
                printJson(context.out(), answer);
                return 0;
            }
            print(context.out(), answer);
            return 0;
        }

        private static void print(PrintStream out, JsonNode answer) {
            JsonNode rule = answer.path("rule");
            out.println("METRIC RULE " + cell(text(rule, "repoName"), 80) + " / " + cell(text(rule, "ruleId"), 80)
                    + "  " + cell(text(rule, "description"), 120));
            List<List<String>> rows = new ArrayList<>();
            field(rows, "state", text(rule, "state"));
            if (!text(rule, "since").isEmpty()) {
                rows.add(List.of("since", Table.time(text(rule, "since"))));
            }
            field(rows, "value", number(rule, "value"));
            field(rows, "repository", text(rule, "repositoryId"));
            field(rows, "project", text(rule, "projectId"));
            field(rows, "application", text(rule, "application"));
            field(rows, "metric", text(rule, "metric"));
            List<String> where = new ArrayList<>();
            for (Map.Entry<String, JsonNode> w : rule.path("where").properties()) {
                where.add(w.getKey() + "=" + w.getValue().asText());
            }
            field(rows, "where", String.join(" ", where));
            field(rows, "aggregation", text(rule, "aggregation"));
            field(rows, "window", text(rule, "window"));
            field(rows, "direction", text(rule, "direction"));
            field(rows, "warn", number(rule, "warn"));
            field(rows, "crit", number(rule, "crit"));
            if (rule.path("warmingUp").asBoolean()) {
                field(rows, "warming up", "yes, covered from " + Table.time(text(rule, "coveredFrom")));
            }
            field(rows, "error", text(rule, "error"));
            field(rows, "note", text(rule, "note"));
            field(rows, "version", text(rule, "version"));
            field(rows, "commit", text(rule, "commitSha"));
            field(rows, "open issue", text(rule, "openIssue"));
            Table.print(out, "  ", null, rows);

            List<List<String>> transitions = new ArrayList<>();
            for (JsonNode t : answer.path("transitions")) {
                transitions.add(List.of(Table.time(text(t, "at")), cell(text(t, "from"), 8), cell(text(t, "to"), 8),
                        cell(number(t, "value"), 12)));
            }
            if (transitions.isEmpty()) {
                out.println("transitions: none.");
            } else {
                out.println("transitions:");
                Table.print(out, "  ", List.of("AT", "FROM", "TO", "VALUE"), transitions);
            }

            List<List<String>> points = new ArrayList<>();
            for (JsonNode p : answer.path("points")) {
                points.add(List.of(Table.time(text(p, "at")), cell(number(p, "value"), 12),
                        cell(text(p, "state"), 8)));
            }
            if (points.isEmpty()) {
                out.println("points: none.");
            } else {
                out.println("points:");
                Table.print(out, "  ", List.of("TIME", "VALUE", "STATE"), points);
            }
        }

        private static void field(List<List<String>> rows, String name, String value) {
            if (!value.isEmpty()) {
                rows.add(List.of(name, cell(value, 200)));
            }
        }
    }
}
