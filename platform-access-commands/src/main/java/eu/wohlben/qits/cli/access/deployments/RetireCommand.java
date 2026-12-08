package eu.wohlben.qits.cli.access.deployments;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;
import eu.wohlben.qits.cli.access.projects.ProjectsApi;
import picocli.CommandLine;

import java.io.PrintStream;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits deployments retire}: one application in one environment removed, with nothing in its
 * place (qits-3261). The deployer's retire door had no command; every action needs one.
 * <p>
 * The door takes no body, so there is no {@code --reason}: the deployer stamps the rows with who
 * asked and nothing else. It takes the id or a name and an environment, the way {@code redeploy}
 * does.
 */
@CommandLine.Command(name = "retire", mixinStandardHelpOptions = true,
        description = {"Remove one application in one environment that nothing replaces. The deployer removes its "
                + "swarm service, its catalogue row, its settings and its idp client (unless a setting still "
                + "names that client), and marks its deployments DECOMMISSIONED. It keeps its databases "
                + "and volumes. A rollback does not undo it: only a new release of its repository deploys the "
                + "application again, and its settings are gone. It prints the service it removes.",
                "POST /deployments/api/applications/{applicationId}/retire (HTTP 202 {applicationId, "
                        + "applicationName, environmentId, serviceName, deploymentId, previousStatus}). The "
                        + "deployer does the work after it answers; `qits deployments` listings show the result. "
                        + "With --environment the id is looked up in GET /deployments/api/applications first."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits deployments retire --application qits-edge-overlay --environment dev",
                "  qits deployments retire --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-edge-overlay",
                "",
                "- Calling it again on a retired application finishes what was left.",
                "- HTTP 400: not an application id. HTTP 404: nothing was ever deployed for it, or its "
                        + "environment is gone. HTTP 409: a deployment of it is still in flight, or it is the "
                        + "deployer itself. Each is exit 1, and nothing was queued.",
                "- Takes qits:admin, qits:admin-agent, qits:desk-admin or qits:desk; qits:agent is refused."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
public class RetireCommand extends PlatformCommand {

    @CommandLine.Option(names = "--deployments-url", paramLabel = "<url>",
            description = "The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, "
                    + "else the session's idp address with `idp` swapped for `deployments`.")
    String deploymentsUrl;

    @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json",
            description = "table (the default): one line. json: the service's answer, pretty-printed.")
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
        boolean json = json();
        String app = SettingsCommand.required(application,
                "Name the application: --application <application> --environment <environment>.");
        DeploymentsApi api = new DeploymentsApi(new PlatformClient(context.credential()),
                PlatformUrls.deployments(deploymentsUrl, context.env(), context.idpUrl()));
        String shownEnvironment = null;
        String id;
        if (environment != null && !environment.isBlank()) {
            shownEnvironment = environment.strip();
            id = RedeployCommand.idOf(api.applications(), app.strip(), shownEnvironment);
        } else if (app.contains(":")) {
            id = app.strip();
        } else {
            throw new CliFailure("Name the environment: --environment <environment>, or give the id "
                    + "<environmentId>:<name> as --application.", CliFailure.USAGE);
        }
        JsonNode answer = api.retireApplication(id);
        if (json) {
            ProjectsApi.printJson(context.out(), answer);
            return 0;
        }
        printQueued(context.out(), answer, shownEnvironment);
        return 0;
    }

    private boolean json() throws CliFailure {
        if (output == null || output.isBlank() || output.equalsIgnoreCase("table")) {
            return false;
        }
        if (output.equalsIgnoreCase("json")) {
            return true;
        }
        throw new CliFailure("--output is table or json, not '" + output + "'.", CliFailure.USAGE);
    }

    /**
     * {@code Retiring <name> in <environment> (queued; removes service <service>, was <status>)}: the
     * environment's name when it was given, else the id the answer carries.
     */
    static void printQueued(PrintStream out, JsonNode answer, String environment) {
        String where = environment != null ? environment : text(answer, "environmentId");
        out.println("Retiring " + SafeText.line(text(answer, "applicationName"))
                + " in " + SafeText.line(where)
                + " (queued; removes service " + SafeText.line(text(answer, "serviceName"))
                + ", was " + SafeText.line(text(answer, "previousStatus")) + ")");
    }
}
