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
 * {@code qits deployments redeploy}: one application in one environment deployed again at the
 * version it is serving, so a changed setting reaches it without a new release (qits-3185). No
 * build: the deployer queues an ordinary deployment of that version, which renders the settings
 * again.
 * <p>
 * The door takes the {@code <environmentId>:<name>} id; this command also takes the name and the
 * environment, the way {@code settings} does, and looks the id up in the application listing.
 */
@CommandLine.Command(name = "redeploy", mixinStandardHelpOptions = true,
        description = {"Deploy one application in one environment again at the version it is serving, with its "
                + "current settings: how a `qits deployments settings set` reaches a running application without a "
                + "new release. No build: the deployer queues an ordinary deployment of that version, and only that "
                + "application moves, never the rest of its release. It prints the version and the deployment it "
                + "replaces.",
                "POST /deployments/api/applications/{applicationId}/redeploy (HTTP 202 {applicationId, "
                        + "applicationName, environmentId, deploymentId, version}). With --environment the id is "
                        + "looked up in GET /deployments/api/applications first."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits deployments redeploy --application qits-ci --environment dev",
                "  qits deployments redeploy --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-ci",
                "",
                "- HTTP 400: not an application id. HTTP 404: the id names no environment, or nothing was ever "
                        + "deployed for it. HTTP 409: a deployment or a database move of it is still in flight, "
                        + "nothing of it is ACTIVE, or it is the deployer itself. Each is exit 1, and nothing was "
                        + "queued.",
                "- Takes qits:admin, qits:admin-agent, qits:desk-admin or qits:desk; qits:agent is refused."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
public class RedeployCommand extends PlatformCommand {

    @CommandLine.Option(names = "--deployments-url", paramLabel = "<url>",
            description = "The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, "
                    + "else the session's idp address with `idp` swapped for `deployments`.")
    String deploymentsUrl;

    @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json",
            description = "table (the default): one line. json: the service's answer, pretty-printed.")
    String output;

    @CommandLine.Option(names = "--application", paramLabel = "<application>", required = true,
            description = "The application, as qits-deployments names it (qits-ci) together with --environment, "
                    + "or its id alone, <environmentId>:<name>.")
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
            id = idOf(api.applications(), app.strip(), shownEnvironment);
        } else if (app.contains(":")) {
            id = app.strip();
        } else {
            throw new CliFailure("Name the environment: --environment <environment>, or give the id "
                    + "<environmentId>:<name> as --application.", CliFailure.USAGE);
        }
        JsonNode answer = api.redeployApplication(id);
        if (json) {
            ProjectsApi.printJson(context.out(), answer);
            return 0;
        }
        printQueued(context.out(), answer, shownEnvironment);
        return 0;
    }

    /** The {@code <environmentId>:<name>} id of the one listed application with that name in that environment. */
    static String idOf(JsonNode listing, String name, String environment) throws CliFailure {
        for (JsonNode entry : listing.path("applications")) {
            if (name.equals(text(entry, "name")) && environment.equals(text(entry, "environmentName"))) {
                String id = text(entry, "id");
                if (id != null && !id.isBlank()) {
                    return id;
                }
            }
        }
        throw new CliFailure("qits-deployments lists no application " + name + " in " + environment + ".",
                CliFailure.FAILED);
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
     * {@code Redeploying <name>@<version> in <environment> (queued; replaces deployment <id>)}: the
     * environment's name when it was given, else the id the answer carries.
     */
    static void printQueued(PrintStream out, JsonNode answer, String environment) {
        String where = environment != null ? environment : text(answer, "environmentId");
        out.println("Redeploying " + SafeText.line(text(answer, "applicationName"))
                + "@" + SafeText.line(text(answer, "version"))
                + " in " + SafeText.line(where)
                + " (queued; replaces deployment " + SafeText.line(text(answer, "deploymentId")) + ")");
    }
}
