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
 * {@code qits deployments applications} (qits-3659): every application the deployer deploys, one
 * entry per environment, as the landing app's Components page reads them.
 */
@CommandLine.Command(name = "applications", mixinStandardHelpOptions = true,
        description = {"List every application the deployer deploys, one row per environment it is in: its "
                + "name, the environment's name and id, the repository it is built from, the branch an "
                + "environment build follows, and when it was first deployed there.",
                "GET /deployments/api/applications (HTTP 200 {applications: [{id, repoId, name, environmentId, "
                        + "environmentName, availableOnEnv, branch, healthPath, createdAt}]}). An application's "
                        + "id is <environmentId>:<name>, what `rollback`, `decommission` and `decommissions` "
                        + "take; the environment id is what `qits deployments list --environment` takes."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits deployments applications",
                "  qits deployments applications -o json",
                "",
                "- An application in no environment shows - there.",
                "- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk or qits:agent."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
@TuiCommand(effect = Effect.READ)
public class ApplicationsCommand extends PlatformCommand {

    @CommandLine.Option(names = "--deployments-url", paramLabel = "<url>",
            description = "The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, "
                    + "else the session's idp address with `idp` swapped for `deployments`.")
    String deploymentsUrl;

    @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json",
            description = "table (the default): one row per application and environment. json: the service's "
                    + "answer, pretty-printed.")
    String output;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = json(output);
        JsonNode answer = new DeploymentsApi(new PlatformClient(context.credential()),
                PlatformUrls.deployments(deploymentsUrl, context.env(), context.idpUrl())).applications();
        if (json) {
            ProjectsApi.printJson(context.out(), answer);
        } else {
            print(context.out(), answer);
        }
        return 0;
    }

    /** One row per application and environment, in the order the service lists them. */
    static void print(PrintStream out, JsonNode answer) {
        List<List<String>> rows = new ArrayList<>();
        for (JsonNode application : answer.path("applications")) {
            rows.add(List.of(Table.cell(SafeText.line(text(application, "name")), 48),
                    Table.cell(orDash(text(application, "environmentName")), 24),
                    Table.cell(orDash(text(application, "environmentId")), 36),
                    Table.cell(orDash(text(application, "repoId")), 48),
                    Table.cell(orDash(text(application, "branch")), 32),
                    Table.time(SafeText.line(text(application, "createdAt")))));
        }
        if (rows.isEmpty()) {
            out.println("The deployer deploys no application.");
            return;
        }
        Table.print(out, "", List.of("NAME", "ENVIRONMENT", "ENVIRONMENT ID", "REPOSITORY", "BRANCH", "CREATED"), rows);
    }

    static String orDash(String value) {
        return value.isEmpty() ? "-" : SafeText.line(value);
    }
}
