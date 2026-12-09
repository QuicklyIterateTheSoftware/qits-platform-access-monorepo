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
import java.util.List;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits deployments decommissions} (qits-3529): every {@code decommission} run of one
 * application, and what each purge deleted. A failed purge and its retry are two runs.
 */
@CommandLine.Command(name = "decommissions", mixinStandardHelpOptions = true,
        description = {"List every decommission run of one application in one environment, oldest first: who "
                + "ran it, the repositories it purged, and the artifacts it deleted, or why the purge failed.",
                "GET /deployments/api/applications/{applicationId}/decommissions (HTTP 200 {decommissions: "
                        + "[{id, applicationName, environmentId, actor, decommissionedAt, repositories, "
                        + "purgeOutcome, removed, failureDetail}]}). With --environment the id is looked up in "
                        + "GET /deployments/api/applications first; after `retire` that listing no longer has "
                        + "the application, so give its id."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits deployments decommissions --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-edge-overlay",
                "",
                "- An application with no run on record lists none. HTTP 400: not an application id.",
                "- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:agent."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
@TuiCommand(effect = Effect.READ)
public class DecommissionsCommand extends PlatformCommand {

    @CommandLine.Option(names = "--deployments-url", paramLabel = "<url>",
            description = "The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, "
                    + "else the session's idp address with `idp` swapped for `deployments`.")
    String deploymentsUrl;

    @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json",
            description = "table (the default): one row per run. json: the service's answer, pretty-printed.")
    String output;

    @CommandLine.Option(names = "--application", paramLabel = "<application>", required = true,
            description = "The application, as qits-deployments names it (qits-edge-overlay) together with "
                    + "--environment, or its id alone, <environmentId>:<name>.")
    String application;

    @CommandLine.Option(names = "--environment", paramLabel = "<environment>",
            description = "The environment's name: dev. Leave it out when --application is the id.")
    String environment;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = json(output);
        DeploymentsApi api = new DeploymentsApi(new PlatformClient(context.credential()),
                PlatformUrls.deployments(deploymentsUrl, context.env(), context.idpUrl()));
        JsonNode answer = api.decommissions(DecommissionCommand.idOf(api, application, environment));
        if (json) {
            ProjectsApi.printJson(context.out(), answer);
        } else {
            print(context.out(), answer);
        }
        return 0;
    }

    /**
     * One row per run. REMOVED is what the purge deleted; {@code nothing left} for an empty list,
     * and {@code failed: <why>} when the purge FAILED, which the service says with a null list.
     */
    static void print(PrintStream out, JsonNode answer) {
        List<List<String>> rows = new ArrayList<>();
        for (JsonNode run : answer.path("decommissions")) {
            String actor = text(run, "actor");
            rows.add(List.of(Table.time(SafeText.line(text(run, "decommissionedAt"))),
                    Table.cell(SafeText.line(actor.isEmpty() ? "an operator" : actor), 32),
                    Table.cell(SafeText.line(text(run, "purgeOutcome")), 8),
                    Table.cell(SafeText.line(DecommissionCommand.versions(run.path("repositories"))), 60),
                    Table.cell(removed(run), 120)));
        }
        if (rows.isEmpty()) {
            out.println("No decommission run is on record.");
            return;
        }
        Table.print(out, "", List.of("WHEN", "ACTOR", "OUTCOME", "REPOSITORIES", "REMOVED"), rows);
    }

    private static String removed(JsonNode run) {
        JsonNode removed = run.path("removed");
        if (!removed.isArray()) {
            String detail = text(run, "failureDetail");
            return "failed: " + SafeText.line(detail.isEmpty() ? "no detail" : detail);
        }
        if (removed.isEmpty()) {
            return "nothing left";
        }
        List<String> all = new ArrayList<>();
        for (JsonNode artifact : removed) {
            all.add(SafeText.line(text(artifact, "type")) + " " + SafeText.line(text(artifact, "name"))
                    + " " + SafeText.line(DecommissionCommand.versions(artifact.path("versions"))));
        }
        return String.join("; ", all);
    }
}
