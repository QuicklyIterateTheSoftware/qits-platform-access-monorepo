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

import static eu.wohlben.qits.cli.access.deployments.ApplicationsCommand.orDash;
import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits deployments list} (qits-3659): one environment's deployments, as the landing app's
 * Components page reads them.
 */
@CommandLine.Command(name = "list", mixinStandardHelpOptions = true,
        description = {"List one environment's deployments: each application's deployments with their version, "
                + "status, start and finish, and the detail of a failure.",
                "GET /deployments/api/deployments?environmentId=<id> (HTTP 200 {deployments: [{id, applicationId, "
                        + "applicationName, version, commitSha, runId, status, containerName, detail, createdAt, "
                        + "finishedAt, retiredSettings}]}). `qits deployments applications` shows each "
                        + "environment's id."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits deployments list --environment 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f",
                "  qits deployments list --environment 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f -o json",
                "",
                "- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:agent."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
@TuiCommand(effect = Effect.READ)
public class DeploymentsListCommand extends PlatformCommand {

    @CommandLine.Option(names = "--deployments-url", paramLabel = "<url>",
            description = "The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, "
                    + "else the session's idp address with `idp` swapped for `deployments`.")
    String deploymentsUrl;

    @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json",
            description = "table (the default): one row per deployment. json: the service's answer, pretty-printed.")
    String output;

    @CommandLine.Option(names = "--environment", paramLabel = "<environmentId>", required = true,
            description = "The environment's id, as `qits deployments applications` shows it.")
    String environment;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = json(output);
        if (environment.isBlank()) {
            throw new CliFailure("--environment names no environment.", CliFailure.USAGE);
        }
        JsonNode answer = new DeploymentsApi(new PlatformClient(context.credential()),
                PlatformUrls.deployments(deploymentsUrl, context.env(), context.idpUrl())).deployments(environment);
        if (json) {
            ProjectsApi.printJson(context.out(), answer);
        } else {
            print(context.out(), answer);
        }
        return 0;
    }

    /** One row per deployment, in the order the service lists them. */
    static void print(PrintStream out, JsonNode answer) {
        List<List<String>> rows = new ArrayList<>();
        for (JsonNode deployment : answer.path("deployments")) {
            rows.add(List.of(Table.cell(SafeText.line(text(deployment, "applicationName")), 48),
                    Table.cell(orDash(text(deployment, "version")), 24),
                    Table.cell(orDash(text(deployment, "status")), 12),
                    Table.time(SafeText.line(text(deployment, "createdAt"))),
                    Table.time(SafeText.line(text(deployment, "finishedAt"))),
                    Table.cell(SafeText.line(text(deployment, "id")), 36),
                    Table.cell(orDash(text(deployment, "detail")), 80)));
        }
        if (rows.isEmpty()) {
            out.println("No deployment in this environment.");
            return;
        }
        Table.print(out, "", List.of("APPLICATION", "VERSION", "STATUS", "CREATED", "FINISHED", "ID", "DETAIL"), rows);
    }
}
