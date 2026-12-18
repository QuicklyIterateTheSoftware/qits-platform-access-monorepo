package eu.wohlben.qits.cli.access.maintenance;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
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
 * {@code qits maintenance adoption} (qits-3741): how far the libraries' releases got adopted, as the
 * landing app shows it. {@code latest} is qits-maintenance's {@code listLatestAdoption}, each
 * library's newest release with how many of its downstream repositories adopted it; {@code release}
 * is {@code getAdoptionByRelease}, one release's journey through every downstream repository.
 */
@CommandLine.Command(name = "adoption", mixinStandardHelpOptions = true,
        subcommands = {AdoptionCommand.LatestCommand.class, AdoptionCommand.ReleaseCommand.class},
        description = "How far the libraries' releases got adopted. `latest` lists each library's newest release "
                + "and how many downstream repositories adopted it; `release` follows one release through every "
                + "downstream repository.")
public class AdoptionCommand implements Runnable {

    @CommandLine.ParentCommand
    MaintenanceCommand parent;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    @CommandLine.Command(name = "latest", mixinStandardHelpOptions = true,
            description = {"List each library's newest release and how far it got: how many of the repositories "
                    + "downstream of it adopted it, of how many there are.",
                    "GET /maintenance/api/adoption/latest (HTTP 200, {repositories:[{repository, catalogId, "
                            + "version, adopted, adopters}]}). --project narrows it to that project's libraries; "
                            + "-o json is the whole answer."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits maintenance adoption latest",
                    "  qits maintenance adoption latest --project qits",
                    "  qits maintenance adoption latest -o json",
                    "",
                    "- A library no repository consumes is not listed.",
                    "- `qits maintenance adoption release <repository> <version>` shows who has not adopted it yet.",
                    "- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk, qits:system or qits:agent."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(effect = Effect.READ)
    public static class LatestCommand extends PlatformCommand {

        static final List<String> HEADERS = List.of("REPOSITORY", "VERSION", "ADOPTED", "ADOPTERS");

        @CommandLine.ParentCommand
        AdoptionCommand parent;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            MaintenanceCommand maintenance = parent.parent;
            boolean json = maintenance.json();
            if (given(maintenance.repository)) {
                throw new CliFailure("latest lists every library: leave --repository out, or follow one release "
                        + "with `qits maintenance adoption release <repository> <version>`.", CliFailure.USAGE);
            }
            String projectId = null;
            String label = null;
            if (maintenance.project != null && !maintenance.project.isBlank()) {
                JsonNode project = ProjectsApi.connect(context, null).project(maintenance.project.strip());
                projectId = text(project, "id");
                label = ProjectsApi.projectLabel(project);
            }
            JsonNode answer = maintenance.maintenance(context).latestAdoption(projectId);
            if (json) {
                ProjectsApi.printJson(context.out(), answer);
                return 0;
            }
            print(context.out(), answer, label);
            return 0;
        }

        /** One row per library, in the service's order; a line when no library is consumed. */
        static void print(PrintStream out, JsonNode latest, String project) {
            List<List<String>> rows = rows(latest);
            if (rows.isEmpty()) {
                out.println(project == null ? "No released library is consumed by another repository."
                        : "No released library of project " + SafeText.line(project)
                        + " is consumed by another repository.");
                return;
            }
            Table.print(out, "", HEADERS, rows);
        }

        static List<List<String>> rows(JsonNode latest) {
            List<List<String>> rows = new ArrayList<>();
            for (JsonNode entry : latest.path("repositories")) {
                rows.add(List.of(cell(text(entry, "repository"), 60), cell(text(entry, "version"), 24),
                        Long.toString(entry.path("adopted").asLong()),
                        Long.toString(entry.path("adopters").asLong())));
            }
            return rows;
        }
    }

    @CommandLine.Command(name = "release",
            // Not mixinStandardHelpOptions: the <version> parameter is an MCP argument named "version",
            // which the mixin's -V/--version would claim too, as on `sbom reread`. See AGENTS.md.
            description = {"Follow one release through every repository downstream of it: whether each one "
                    + "adopted it, how far downstream it is, which repositories it reaches it through, and the "
                    + "version of it that adopted the release.",
                    "GET /maintenance/api/adoption/by-release (HTTP 200, {repository, catalogId, version, "
                            + "packages:[{ecosystem, name}], adopters:[{repository, catalogId, repositoryStatus, "
                            + "archetype, depth, via, state, adoptedVersion, adoptedAt}]}). -o json is the whole "
                            + "answer."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits maintenance adoption release qits-eventstream-javalib 2026.1217.120000",
                    "  qits maintenance adoption release qits-ui-components-jslib 2026.1216.90000 -o json",
                    "",
                    "- STATE is ADOPTED or PENDING. DEPTH 1 consumes the release itself; deeper ones reach it "
                            + "through the repositories VIA names.",
                    "- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk, qits:system or qits:agent."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(effect = Effect.READ)
    public static class ReleaseCommand extends PlatformCommand {

        static final List<String> HEADERS = List.of("REPOSITORY", "STATE", "DEPTH", "ADOPTED IN", "ADOPTED AT",
                "ARCHETYPE", "VIA");

        @CommandLine.Option(names = {"-h", "--help"}, usageHelp = true, description = "Show this help message and exit.")
        boolean help;

        @CommandLine.ParentCommand
        AdoptionCommand parent;

        @CommandLine.Parameters(index = "0", paramLabel = "<repository>",
                description = "The repository that released it, by name (qits-eventstream-javalib).")
        String repository;

        @CommandLine.Parameters(index = "1", paramLabel = "<version>", description = "The released version.")
        String version;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            MaintenanceCommand maintenance = parent.parent;
            boolean json = maintenance.json();
            String usage = "Name the release: qits maintenance adoption release <repository> <version>.";
            if (given(maintenance.project) || given(maintenance.repository)) {
                throw new CliFailure("release follows one release into every project: leave --project and "
                        + "--repository out and name the repository as the first parameter.", CliFailure.USAGE);
            }
            JsonNode answer = maintenance.maintenance(context).adoptionByRelease(
                    MaintenanceCommand.required(repository, usage), MaintenanceCommand.required(version, usage));
            if (json) {
                ProjectsApi.printJson(context.out(), answer);
                return 0;
            }
            print(context.out(), answer);
            return 0;
        }

        /** The release and its packages, how many adopted it, then one row per downstream repository. */
        static void print(PrintStream out, JsonNode journey) {
            String release = SafeText.line(text(journey, "repository")) + " " + SafeText.line(text(journey, "version"));
            List<String> packages = new ArrayList<>();
            journey.path("packages").forEach(p -> packages.add(SafeText.line(text(p, "ecosystem")) + " "
                    + SafeText.line(text(p, "name"))));
            out.println(packages.isEmpty() ? release : release + " (" + String.join(", ", packages) + ")");
            List<List<String>> rows = rows(journey);
            if (rows.isEmpty()) {
                out.println("No repository consumes it.");
                return;
            }
            long adopted = 0;
            for (JsonNode adopter : journey.path("adopters")) {
                if ("ADOPTED".equals(text(adopter, "state"))) {
                    adopted++;
                }
            }
            out.println(adopted + " of " + rows.size() + " downstream repositories adopted it");
            Table.print(out, "", HEADERS, rows);
        }

        /** One row per downstream repository, in the service's order (by depth, then name). */
        static List<List<String>> rows(JsonNode journey) {
            List<List<String>> rows = new ArrayList<>();
            for (JsonNode adopter : journey.path("adopters")) {
                List<String> via = new ArrayList<>();
                adopter.path("via").forEach(name -> via.add(SafeText.line(name.asText())));
                rows.add(List.of(cell(text(adopter, "repository"), 60), cell(text(adopter, "state"), 10),
                        Long.toString(adopter.path("depth").asLong()), cell(text(adopter, "adoptedVersion"), 24),
                        Table.time(SafeText.line(text(adopter, "adoptedAt"))), cell(text(adopter, "archetype"), 12),
                        via.isEmpty() ? "-" : Table.cell(String.join(", ", via), 80)));
            }
            return rows;
        }
    }

    private static boolean given(String option) {
        return option != null && !option.isBlank();
    }

    private static String cell(String value, int max) {
        String line = SafeText.line(value);
        return line.isEmpty() ? "-" : Table.cell(line, max);
    }
}
