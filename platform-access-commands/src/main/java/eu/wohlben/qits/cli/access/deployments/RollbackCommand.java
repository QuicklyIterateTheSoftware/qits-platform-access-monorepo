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
 * {@code qits deployments rollback}: one application in one environment put back on an earlier
 * version that already served there (qits-2779). No build: the deployer queues a deployment of that
 * version, start-first, and the serving one stays until the new one is healthy.
 * <p>
 * The leaf has its own {@code --version} (the version to go back to), so it cannot take
 * {@code mixinStandardHelpOptions}, whose {@code -V/--version} would collide with it and leave
 * picocli recognising neither (AGENTS.md, Conventions); it declares {@code -h/--help} alone.
 */
@CommandLine.Command(name = "rollback",
        description = {"Put one application in one environment back on an earlier version that already served "
                + "there. No build: the deployer queues a deployment of that version, and the serving one stays "
                + "until the new one passes its health check, so a rollback that fails changes nothing. Only that "
                + "application moves, never the rest of its release. It prints the versions it moves between and "
                + "the deployment it replaces.",
                "POST /deployments/api/applications/{applicationId}/rollback with {version, reason} (HTTP 202 "
                        + "{applicationId, applicationName, environmentId, fromVersion, toVersion, deploymentId}). "
                        + "The application id is <environmentId>:<name>, the id the deployer lists each "
                        + "application by (GET /deployments/api/applications)."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits deployments rollback --application 6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f:qits-ci "
                        + "--version 2026.1120.90000 --reason \"the newer version answers 500\"",
                "",
                "- HTTP 400: no version or reason, or a reason over 500 characters. HTTP 404: the id names no "
                        + "environment, or nothing was ever deployed for it. HTTP 409: the version never served "
                        + "there or is the one serving now (the answer names the versions that did serve), it "
                        + "updates stop-first or declares no deployment at that version, it is the deployer itself, "
                        + "a deployment or a database move of it is still in flight, or nothing of it is ACTIVE. "
                        + "HTTP 502: the git host could not be read. Each is exit 1, and nothing was queued.",
                "- Takes qits:admin, qits:admin-agent, qits:desk-admin or qits:desk; qits:agent is refused."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
public class RollbackCommand extends PlatformCommand {

    @CommandLine.Option(names = {"-h", "--help"}, usageHelp = true, description = "Show this help message and exit.")
    boolean help;

    @CommandLine.Option(names = "--deployments-url", paramLabel = "<url>",
            description = "The deployments service's base URL, without /deployments. Default: QITS_DEPLOYMENTS_URL, "
                    + "else the session's idp address with `idp` swapped for `deployments`.")
    String deploymentsUrl;

    @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json",
            description = "table (the default): one line. json: the service's answer, pretty-printed.")
    String output;

    @CommandLine.Option(names = "--application", paramLabel = "<applicationId>", required = true,
            description = "The application's id, <environmentId>:<name>, as the deployer lists it.")
    String application;

    @CommandLine.Option(names = "--version", paramLabel = "<version>", required = true,
            description = "The version to put back. It must have served this application in this environment "
                    + "before, and must not be the one serving now.")
    String version;

    @CommandLine.Option(names = "--reason", paramLabel = "<text>", required = true,
            description = "Why, in at most 500 characters. The deployer writes it to its audit log and its rollback event.")
    String reason;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = json();
        String id = SettingsCommand.required(application,
                "Name the application: --application <environmentId>:<name>.");
        String wanted = SettingsCommand.required(version, "Name the version to put back: --version <version>.");
        String why = SettingsCommand.required(reason, "Say why: --reason <text>.");
        JsonNode answer = new DeploymentsApi(new PlatformClient(context.credential()),
                PlatformUrls.deployments(deploymentsUrl, context.env(), context.idpUrl()))
                .rollbackApplication(id, wanted, why);
        if (json) {
            ProjectsApi.printJson(context.out(), answer);
            return 0;
        }
        printQueued(context.out(), answer);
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

    /** {@code Rolling <name> in <env> back from <from> to <to> (queued; replaces deployment <id>)}. */
    static void printQueued(PrintStream out, JsonNode answer) {
        out.println("Rolling " + SafeText.line(text(answer, "applicationName"))
                + " in " + SafeText.line(text(answer, "environmentId"))
                + " back from " + SafeText.line(text(answer, "fromVersion"))
                + " to " + SafeText.line(text(answer, "toVersion"))
                + " (queued; replaces deployment " + SafeText.line(text(answer, "deploymentId")) + ")");
    }
}
