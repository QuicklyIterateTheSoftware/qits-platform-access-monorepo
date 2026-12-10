package eu.wohlben.qits.cli.access.deployments;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.access.projects.ProjectsApi;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.PrintStream;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * {@code qits deployments resolver-drift} (qits-3256): each private service's live {@code --dns}
 * list against the one a deployment would hand it now, and what its next deployment does. A read:
 * the report changes nothing. {@code align} (qits-3508) moves every service the report marks
 * {@code rolling} onto the wanted list.
 */
@CommandLine.Command(name = "resolver-drift", mixinStandardHelpOptions = true,
        subcommands = {ResolverDriftCommand.AlignCommand.class},
        description = {"Show which private services resolve through other DNS servers than a deployment would "
                + "hand them now: the resolver applications the deployer prefers, the --dns list it hands out, "
                + "and per service its live list and what its next deployment does. The last lines count the "
                + "services per verdict.",
                "Verdicts: match (nothing to do), rolling (the next deployment moves the resolvers by a rolling "
                        + "update), recreate (the next deployment recreates the service), none (no --dns at all: a "
                        + "resolver such as qits-dns, or created while no resolver was found), unreadable (the "
                        + "inspect failed), unknown (no list to compare with; `why` says why).",
                "Sends GET /deployments/api/resolver-drift. A container gets its resolvers when it is created or "
                        + "updated, so a changed resolver setting reaches each service only with its own next "
                        + "deployment; this shows which still wait for it. `align` moves the rolling ones now."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits deployments resolver-drift",
                "  qits deployments resolver-drift -o json",
                "",
                "- HTTP 503: this deployer hands out no resolvers (it does not run on swarm).",
                "- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:agent."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
@TuiCommand(effect = Effect.READ)
public class ResolverDriftCommand extends PlatformCommand {

    /** The verdicts the deployer answers, in the order the summary lists them. */
    static final List<String> VERDICTS = List.of("match", "rolling", "recreate", "none", "unreadable", "unknown");

    @CommandLine.Option(names = "--deployments-url", paramLabel = "<url>", scope = CommandLine.ScopeType.INHERIT,
            description = "The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, "
                    + "else the session's idp address with `idp` swapped for `deployments`.")
    String deploymentsUrl;

    @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json", scope = CommandLine.ScopeType.INHERIT,
            description = "table (the default): the report, a table and a count per verdict. json: the service's "
                    + "answer, pretty-printed.")
    String output;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = json();
        JsonNode report = new DeploymentsApi(new PlatformClient(context.credential()),
                PlatformUrls.deployments(deploymentsUrl, context.env(), context.idpUrl())).resolverDrift();
        if (json) {
            ProjectsApi.printJson(context.out(), report);
        } else {
            print(context.out(), report);
        }
        return 0;
    }

    boolean json() throws CliFailure {
        if (output == null || output.isBlank() || output.equalsIgnoreCase("table")) {
            return false;
        }
        if (output.equalsIgnoreCase("json")) {
            return true;
        }
        throw new CliFailure("--output is table or json, not '" + output + "'.", CliFailure.USAGE);
    }

    private static String text(JsonNode node, String field) {
        JsonNode value = node.get(field);
        return value == null || value.isNull() || value.isMissingNode() ? "" : SafeText.line(value.asText());
    }

    private static String list(JsonNode values) {
        List<String> all = new ArrayList<>();
        values.forEach(v -> all.add(v.asText()));
        return all.isEmpty() ? "-" : String.join(",", all);
    }

    /** The header lines, the services, and one count per verdict. */
    static void print(PrintStream out, JsonNode report) {
        out.println("checked     " + Table.time(text(report, "checkedAt")));
        out.println("resolvers   " + Table.cell(list(report.path("resolverApplications")), 120));
        out.println("wanted      " + Table.cell(list(report.path("wanted")), 120));
        String why = text(report, "why");
        if (!why.isEmpty()) {
            out.println("why         " + Table.cell(why, 200));
        }
        out.println();
        List<List<String>> rows = new ArrayList<>();
        Map<String, Integer> counts = new LinkedHashMap<>();
        VERDICTS.forEach(v -> counts.put(v, 0));
        for (JsonNode s : report.path("services")) {
            String verdict = text(s, "verdict");
            counts.merge(verdict.isEmpty() ? "-" : verdict, 1, Integer::sum);
            rows.add(List.of(Table.cell(text(s, "service"), 48), Table.cell(text(s, "application"), 40),
                    Table.cell(list(s.path("live")), 60), Table.cell(verdict, 12)));
        }
        if (rows.isEmpty()) {
            out.println("No private service.");
        } else {
            Table.print(out, "", List.of("SERVICE", "APPLICATION", "LIVE", "VERDICT"), rows);
        }
        out.println();
        counts.forEach((verdict, n) -> out.printf("%-12s %d%n", Table.cell(verdict, 12), n));
    }

    /**
     * {@code qits deployments resolver-drift align} (qits-3508): {@code POST
     * /deployments/api/resolver-drift/align} (qits-3270). The deployer queues a rolling update for
     * every service the report marks {@code rolling} and answers 202 with the report as it stood
     * before the move, which this prints the way the bare command does.
     */
    @CommandLine.Command(name = "align", mixinStandardHelpOptions = true,
            description = {"Move every private service the drift report marks rolling onto the wanted resolver list "
                    + "now, by a rolling update, instead of waiting for each one's next deployment. Services with "
                    + "another verdict are left as they are: a recreate still waits for its own deployment.",
                    "Sends POST /deployments/api/resolver-drift/align (HTTP 202). The move is queued on the deploy "
                            + "worker, so the answer is the report as it stood before the move, printed like "
                            + "`qits deployments resolver-drift`: the services marked rolling are the ones it moves. "
                            + "Run `qits deployments resolver-drift` again later to see them match."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits deployments resolver-drift align",
                    "  qits deployments resolver-drift align -o json",
                    "",
                    "- HTTP 503: this deployer hands out no resolvers (it does not run on swarm); nothing was queued.",
                    "- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:system; qits:agent is "
                            + "refused."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(effect = Effect.WRITE)
    public static class AlignCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ResolverDriftCommand drift;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = drift.json();
            JsonNode before = new DeploymentsApi(new PlatformClient(context.credential()),
                    PlatformUrls.deployments(drift.deploymentsUrl, context.env(), context.idpUrl())).alignResolvers();
            if (json) {
                ProjectsApi.printJson(context.out(), before);
            } else {
                context.out().println("Aligning the resolvers: the report before the move, every rolling service "
                        + "is queued for a rolling update.");
                context.out().println();
                print(context.out(), before);
            }
            return 0;
        }
    }
}
