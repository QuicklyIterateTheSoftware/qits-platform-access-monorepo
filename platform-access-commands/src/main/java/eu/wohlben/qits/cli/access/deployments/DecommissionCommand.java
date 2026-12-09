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
import picocli.CommandLine;

import java.io.PrintStream;
import java.util.ArrayList;
import java.util.List;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits deployments decommission} (qits-3529): the second step after {@code retire}. It
 * retires what is left of one application and deletes the artifacts its repositories published.
 * The application is named the way {@code retire} names it.
 */
@CommandLine.Command(name = "decommission", mixinStandardHelpOptions = true,
        description = {"Retire what is left of one application in one environment and DELETE FOR GOOD the "
                + "packages its repositories published: images, maven, npm and the other artifacts in "
                + "qits-artifacts. Nothing restores them. The deployer marks its deployments DECOMMISSIONED "
                + "and purges the artifacts of every repository its release ledger knows, plus each "
                + "--repository. It prints what it deleted.",
                "POST /deployments/api/applications/{applicationId}/decommission with {\"repositories\": [...]} "
                        + "(HTTP 200 {applicationId, applicationName, environmentId, currentDeploymentId, "
                        + "previousStatus, decommissionedIds, removedArtifacts}). With --environment the id is "
                        + "looked up in GET /deployments/api/applications first; after `retire` that listing no "
                        + "longer has the application, so give its id. `qits deployments decommissions` shows "
                        + "every run."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits deployments decommission --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-edge-overlay "
                        + "--repository qits-edge-overlay-service",
                "  qits deployments decommission --application qits-edge-overlay --environment dev",
                "",
                "- The deleted packages are gone for good. Run it only for an application nothing will deploy again.",
                "- Calling it again retries a purge that failed; it deletes nothing a first run already deleted.",
                "- HTTP 400: not an application id, or not a repository name. HTTP 404: nothing was ever deployed "
                        + "for it. HTTP 409: it is still deployed, or a deployment of it is in flight. HTTP 502: "
                        + "retired, but qits-artifacts could not purge; call it again. Each is exit 1.",
                "- Takes qits:admin, qits:admin-agent, qits:desk-admin or qits:desk; qits:agent is refused."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
public class DecommissionCommand extends PlatformCommand {

    @CommandLine.Option(names = "--deployments-url", paramLabel = "<url>",
            description = "The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, "
                    + "else the session's idp address with `idp` swapped for `deployments`.")
    String deploymentsUrl;

    @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json",
            description = "table (the default): one line and the deleted artifacts. json: the service's answer, "
                    + "pretty-printed.")
    String output;

    @CommandLine.Option(names = "--application", paramLabel = "<application>", required = true,
            description = "The application, as qits-deployments names it (qits-edge-overlay) together with "
                    + "--environment, or its id alone, <environmentId>:<name>.")
    String application;

    @CommandLine.Option(names = "--environment", paramLabel = "<environment>",
            description = "The environment's name: dev. Leave it out when --application is the id.")
    String environment;

    @CommandLine.Option(names = "--repository", paramLabel = "<repository>",
            description = "A repository whose published artifacts are the application's too, by name. Repeat it "
                    + "for more. The repositories the release ledger knows are purged without it.")
    List<String> repositories = new ArrayList<>();

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = json(output);
        for (String repository : repositories) {
            if (repository == null || repository.isBlank()) {
                throw new CliFailure("--repository needs a repository name.", CliFailure.USAGE);
            }
        }
        DeploymentsApi api = new DeploymentsApi(new PlatformClient(context.credential()),
                PlatformUrls.deployments(deploymentsUrl, context.env(), context.idpUrl()));
        String id = idOf(api, application, environment);
        JsonNode answer = api.decommissionApplication(id, repositories);
        if (json) {
            ProjectsApi.printJson(context.out(), answer);
            return 0;
        }
        String shown = environment != null && !environment.isBlank() ? environment.strip() : null;
        print(context.out(), answer, shown);
        return 0;
    }

    /**
     * The {@code <environmentId>:<name>} id: looked up in the listing when an environment is given,
     * else {@code application} itself, which must then be an id. The way {@code retire} resolves it.
     */
    static String idOf(DeploymentsApi api, String application, String environment)
            throws CliFailure, InterruptedException {
        String app = SettingsCommand.required(application,
                "Name the application: --application <application> --environment <environment>.");
        if (environment != null && !environment.isBlank()) {
            return RedeployCommand.idOf(api.applications(), app.strip(), environment.strip());
        }
        if (app.contains(":")) {
            return app.strip();
        }
        throw new CliFailure("Name the environment: --environment <environment>, or give the id "
                + "<environmentId>:<name> as --application.", CliFailure.USAGE);
    }

    /**
     * {@code Decommissioned <name> in <environment> (was <status>)}, then the deleted artifacts as a
     * table, or a line saying none was left.
     */
    static void print(PrintStream out, JsonNode answer, String environment) {
        String where = environment != null ? environment : text(answer, "environmentId");
        out.println("Decommissioned " + SafeText.line(text(answer, "applicationName"))
                + " in " + SafeText.line(where)
                + " (was " + SafeText.line(text(answer, "previousStatus")) + ")");
        List<List<String>> rows = new ArrayList<>();
        for (JsonNode artifact : answer.path("removedArtifacts")) {
            rows.add(artifactRow(artifact));
        }
        if (rows.isEmpty()) {
            out.println("No published artifact was left to delete.");
        } else {
            out.println("Deleted for good:");
            Table.print(out, "", List.of("TYPE", "REPOSITORY", "NAME", "VERSIONS"), rows);
        }
    }

    /** One deleted artifact: its type, its package repository, its name and its versions. */
    static List<String> artifactRow(JsonNode artifact) {
        return List.of(Table.cell(SafeText.line(text(artifact, "type")), 12),
                Table.cell(SafeText.line(text(artifact, "repository")), 24),
                Table.cell(SafeText.line(text(artifact, "name")), 60),
                Table.cell(SafeText.line(versions(artifact.path("versions"))), 80));
    }

    static String versions(JsonNode values) {
        List<String> all = new ArrayList<>();
        values.forEach(v -> all.add(v.asText()));
        return all.isEmpty() ? "-" : String.join(",", all);
    }
}
