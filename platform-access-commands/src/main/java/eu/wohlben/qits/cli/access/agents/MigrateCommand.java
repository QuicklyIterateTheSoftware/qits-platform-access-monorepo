package eu.wohlben.qits.cli.access.agents;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.complete.ProjectSource;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.access.targets.TargetsCommand;
import eu.wohlben.qits.cli.tui.api.Completes;
import picocli.CommandLine;

import java.io.PrintStream;
import java.util.ArrayList;
import java.util.List;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits agents migrate} (qits-3212): a project's long-running agent moved to another execution
 * target, on qits-agents-service's {@code /agents/api/projects/{project}/agents/{name}/migration}.
 * The other {@code qits agents} verbs drive qits-workspaces' per-ticket agents; this one is the first
 * write to qits-agents-service, and its help says so.
 * <p>
 * One command, two modes: bare it asks for the move ({@code requestAgentMigration}), with {@code
 * --status} it reads the newest one ({@code getAgentMigration}). So it is a write for the MCP
 * catalog. {@code --project} goes on the path as given, because the service takes a slug or an id.
 */
@CommandLine.Command(name = "migrate", mixinStandardHelpOptions = true,
        description = {"Move a project's long-running agent (such as developer) to another execution target, or "
                + "read how its newest move stands. Unlike the other verbs here, this is not a per-ticket agent: "
                + "it is the agent qits-agents-service runs for the project.",
                "POST /agents/api/projects/{project}/agents/{name}/migration with {targetId?, force?} (HTTP 202, "
                        + "the move); with --status, GET on the same path. The move needs qits:admin or "
                        + "qits:desk-admin; an agent with qits:agent alone is refused (HTTP 403) by design. "
                        + "--status is open to every reader.",
                "Without --target the agent goes anywhere but where it runs now. --target takes a target's name "
                        + "or id, as `qits targets show` does."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits agents migrate --project qits --name developer",
                "  qits agents migrate --project qits --name developer --target buildbox",
                "  qits agents migrate --project qits --name developer --target buildbox --force",
                "  qits agents migrate --project qits --name developer --status",
                "",
                "- The move is asynchronous: it goes REQUESTED, PACKED, MOVING, RESTORING, then DONE, REFUSED or "
                        + "FAILED. Read where it stands with --status.",
                "- HTTP 409 names its code first: AGENT_RETIRED, MIGRATION_IN_PROGRESS, ALREADY_THERE, AGENT_BUSY or "
                        + "AGENT_NOT_RUNNING. --force skips the busy and not-running refusals, and the refusal "
                        + "over leftover work.",
                "- A REFUSED move lists what is at risk in its findings: read them with --status.",
                "- --status with no move yet says so and exits 1."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {"0:The move was asked for, or (--status) read; it is printed.",
                "1:The platform refused (the message names the status and its code), cannot be reached, or "
                        + "(--status) the agent was never moved.",
                HelpText.USAGE})
public class MigrateCommand extends PlatformCommand {

    @Completes(ProjectSource.class)
    @CommandLine.Option(names = "--project", paramLabel = "<project>", required = true,
            description = "The project: its slug or id.")
    String project;

    @CommandLine.Option(names = "--name", paramLabel = "<agent>", required = true,
            description = "The agent's name in the project, such as developer.")
    String name;

    @CommandLine.Option(names = "--target", paramLabel = "<name|id>",
            description = "The execution target to move it to: its name or id. Left out: anywhere but where it "
                    + "runs now.")
    String target;

    @CommandLine.Option(names = "--force",
            description = "Move it even while it is busy, not running, or holds work not yet pushed.")
    boolean force;

    @CommandLine.Option(names = "--status",
            description = "Read the agent's newest move instead of asking for one.")
    boolean status;

    @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json",
            description = "table (the default): for a person. json: the service's answer, pretty-printed, with "
                    + "control characters written as escapes.")
    String output;

    @CommandLine.Option(names = "--agents-url", paramLabel = "<url>",
            description = "qits-agents-service's base URL, without /agents. Default: QITS_AGENTS_URL, else derived "
                    + "from the idp address, like the other services.")
    String agentsUrl;

    @CommandLine.Option(names = "--system-url", paramLabel = "<url>",
            description = "qits-system-service's base URL, without /system, where --target by name is looked up. "
                    + "Default: QITS_SYSTEM_URL, else derived from the idp address.")
    String systemUrl;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = json(output);
        String wantedProject = required(project, "--project <slug|id>");
        String wantedName = required(name, "--name <agent>");
        if (status && (target != null || force)) {
            throw new CliFailure("--status reads the newest move; it takes no --target or --force.", CliFailure.USAGE);
        }
        AgentsApi api = AgentsApi.connect(context, agentsUrl);
        JsonNode answer;
        if (status) {
            try {
                answer = api.migration(wantedProject, wantedName);
            } catch (CliFailure refused) {
                if (refused.status() == 404 && refused.getMessage().contains("never moved")) {
                    throw new CliFailure("No migration of " + SafeText.line(wantedName) + " yet.", CliFailure.FAILED);
                }
                throw refused;
            }
        } else {
            answer = api.requestMigration(wantedProject, wantedName,
                    body(target == null ? null : TargetsCommand.targetId(context, systemUrl, target), force));
        }
        if (json) {
            try {
                context.out().println(SafeText.JSON.writerWithDefaultPrettyPrinter().writeValueAsString(answer));
            } catch (JsonProcessingException impossible) {
                throw new CliFailure("cannot print the answer as JSON", CliFailure.FAILED);
            }
            return 0;
        }
        if (!status) {
            context.out().println("Asked to move agent " + SafeText.line(wantedName) + " of project "
                    + SafeText.line(wantedProject) + ". It moves asynchronously: `qits agents migrate --project "
                    + SafeText.line(wantedProject) + " --name " + SafeText.line(wantedName)
                    + " --status` reads where it stands.");
        }
        print(context.out(), answer);
        return 0;
    }

    /** {@code {targetId?, force?}}: each field only when given, so {@code {}} asks for anywhere, unforced. */
    static ObjectNode body(String targetId, boolean force) {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        if (targetId != null) {
            body.put("targetId", targetId);
        }
        if (force) {
            body.put("force", true);
        }
        return body;
    }

    /** A move, for a person: one labelled line per field that is set, each finding on a line of its own. */
    static void print(PrintStream out, JsonNode migration) {
        List<List<String>> rows = new ArrayList<>();
        add(rows, "id", text(migration, "id"));
        add(rows, "state", text(migration, "state"));
        add(rows, "to target", text(migration, "pinTargetId"));
        add(rows, "away from target", text(migration, "avoidTargetId"));
        add(rows, "from target", text(migration, "fromTargetId"));
        if (migration.path("force").asBoolean(false)) {
            rows.add(List.of("forced", "yes"));
        }
        boolean first = true;
        for (JsonNode finding : migration.path("findings")) {
            rows.add(List.of(first ? "findings" : "", Table.cell(finding.asText(), 400)));
            first = false;
        }
        add(rows, "detail", text(migration, "detail"));
        add(rows, "bundle session", text(migration, "bundleSessionId"));
        if (migration.path("hasBundle").asBoolean(false)) {
            rows.add(List.of("bundle", "held"));
        }
        add(rows, "requested by", text(migration, "requestedBy"));
        if (!text(migration, "requestedAt").isEmpty()) {
            rows.add(List.of("requested", Table.time(text(migration, "requestedAt"))));
        }
        if (!text(migration, "updatedAt").isEmpty()) {
            rows.add(List.of("updated", Table.time(text(migration, "updatedAt"))));
        }
        Table.print(out, "  ", null, rows);
    }

    private static void add(List<List<String>> rows, String label, String value) {
        if (!value.isEmpty()) {
            rows.add(List.of(label, Table.cell(value, 400)));
        }
    }

    private static String required(String value, String option) throws CliFailure {
        String wanted = value == null ? "" : value.strip();
        if (wanted.isEmpty()) {
            throw new CliFailure("Give " + option + ".", CliFailure.USAGE);
        }
        return wanted;
    }
}
