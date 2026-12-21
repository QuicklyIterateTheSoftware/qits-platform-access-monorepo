package eu.wohlben.qits.cli.access.maintenance;

import eu.wohlben.qits.cli.access.complete.ProjectSource;
import eu.wohlben.qits.cli.access.complete.RepositorySource;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;
import eu.wohlben.qits.cli.tui.api.Completes;
import picocli.CommandLine;

@CommandLine.Command(name = "maintenance", mixinStandardHelpOptions = true,
        subcommands = {BumpsCommand.class, SbomCommand.class,
                ArtifactsCommand.class, AdoptionCommand.class},
        description = {"Jobs of qits-maintenance: bumps lists every owed version "
                        + "bump and where it stands, sbom lists an artifact's released versions and their SBOM "
                        + "ingestion, artifacts lists every released artifact at its newest version, and adoption shows "
                        + "how far the libraries' releases got adopted."},
        footerHeading = "%nNotes:%n",
        footer = {"- --project, --repository, --output and --maintenance-url may come before or after the command."})
public class MaintenanceCommand implements Runnable {

    @Completes(ProjectSource.class)
    @CommandLine.Option(names = "--project", paramLabel = "<project>", scope = CommandLine.ScopeType.INHERIT,
            description = "The project: its id, slug or name.")
    String project;

    @Completes(RepositorySource.class)
    @CommandLine.Option(names = "--repository", paramLabel = "<repository>", scope = CommandLine.ScopeType.INHERIT,
            description = "The repository: its id or name.")
    String repository;

    @CommandLine.Option(names = "--maintenance-url", paramLabel = "<url>", scope = CommandLine.ScopeType.INHERIT,
            description = "The maintenance service's base URL, without /maintenance. Default: QITS_MAINTENANCE_URL, "
                    + "else the session's idp address with `idp` swapped for `maintenance`.")
    String maintenanceUrl;

    @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json", scope = CommandLine.ScopeType.INHERIT,
            description = "table (the default): one line per field. json: the service's answer, pretty-printed.")
    String output;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    MaintenanceApi maintenance(CliContext context) throws CliFailure, InterruptedException {
        PlatformClient client = new PlatformClient(context.credential());
        return new MaintenanceApi(client, PlatformUrls.maintenance(maintenanceUrl, context.env(), context.idpUrl()));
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

    static String required(String value, String message) throws CliFailure {
        if (value == null || value.isBlank()) {
            throw new CliFailure(message, CliFailure.USAGE);
        }
        return value.strip();
    }
}
