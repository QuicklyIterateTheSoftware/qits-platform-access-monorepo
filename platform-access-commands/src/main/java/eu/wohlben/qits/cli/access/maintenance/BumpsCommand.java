package eu.wohlben.qits.cli.access.maintenance;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.access.projects.ProjectsApi;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.PrintStream;
import java.util.ArrayList;
import java.util.List;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits maintenance bumps} (qits-4019): where every owed version bump stands, qits-maintenance's
 * {@code getBumpStanding}, as the landing app's bumps menu reads it: how many repositories are owed a
 * bump and how many a release request carries, then each owed repository with its state, what it waits
 * on and what its bump moves.
 */
@CommandLine.Command(name = "bumps", mixinStandardHelpOptions = true,
        description = {"List the owed version bumps: every repository owed a bump, whether a release request "
                + "carries it (IN FLIGHT), it waits on other owed repositories (WAITING), or it waits for room "
                + "(OWED), and what its bump moves.",
                "GET /maintenance/api/bumps/standing (HTTP 200, {outcome, summary, capacity, free, owed, held, "
                        + "standing:[{repository, reason, blockedBy, changes}]}). The first line is the "
                        + "dispatcher's own sentence; -o json is the whole answer."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits maintenance bumps",
                "  qits maintenance bumps -o json",
                "",
                "- A row's CHANGES names its first change and how many more there are.",
                "- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk, qits:system or qits:agent."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
@TuiCommand(effect = Effect.READ)
public class BumpsCommand extends PlatformCommand {

    static final List<String> HEADERS = List.of("REPOSITORY", "STATE", "WAITS ON", "CHANGES");

    @CommandLine.ParentCommand
    MaintenanceCommand parent;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = parent.json();
        JsonNode answer = parent.maintenance(context).bumpStanding();
        if (json) {
            ProjectsApi.printJson(context.out(), answer);
            return 0;
        }
        print(context.out(), answer);
        return 0;
    }

    /** The dispatcher's sentence, the counts, and one row per owed repository; a line when none is owed. */
    static void print(PrintStream out, JsonNode standing) {
        List<List<String>> rows = rows(standing);
        if (rows.isEmpty()) {
            out.println("No version bump is owed.");
            return;
        }
        String summary = SafeText.line(text(standing, "summary"));
        if (!summary.isEmpty()) {
            out.println(summary);
        }
        out.println(standing.path("owed").asLong() + " owed, " + standing.path("held").asLong() + " in flight");
        Table.print(out, "", HEADERS, rows);
    }

    /** One row per owed repository, in the order the service lists them. */
    static List<List<String>> rows(JsonNode standing) {
        List<List<String>> rows = new ArrayList<>();
        for (JsonNode entry : standing.path("standing")) {
            List<String> waits = new ArrayList<>();
            entry.path("blockedBy").forEach(name -> waits.add(SafeText.line(name.asText())));
            rows.add(List.of(cell(text(entry, "repository"), 60), state(text(entry, "reason")),
                    waits.isEmpty() ? "-" : Table.cell(String.join(", ", waits), 60),
                    changes(entry.path("changes"))));
        }
        return rows;
    }

    /** {@code HELD} is in flight, {@code BLOCKED} waits on another owed repository, {@code READY} is owed. */
    static String state(String reason) {
        return switch (reason) {
            case "HELD" -> "IN FLIGHT";
            case "BLOCKED" -> "WAITING";
            case "READY" -> "OWED";
            default -> reason.isEmpty() ? "-" : SafeText.line(reason);
        };
    }

    private static String changes(JsonNode changes) {
        if (!changes.isArray() || changes.isEmpty()) {
            return "-";
        }
        JsonNode first = changes.get(0);
        String line = SafeText.line(text(first, "name")) + " " + SafeText.line(text(first, "from")) + " → "
                + SafeText.line(text(first, "to"));
        if (changes.size() > 1) {
            line += " (+" + (changes.size() - 1) + " more)";
        }
        return Table.cell(line, 100);
    }

    private static String cell(String value, int max) {
        String line = SafeText.line(value);
        return line.isEmpty() ? "-" : Table.cell(line, max);
    }
}
