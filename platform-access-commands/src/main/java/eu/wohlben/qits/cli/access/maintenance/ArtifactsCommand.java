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

import java.util.ArrayList;
import java.util.List;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits maintenance artifacts} (qits-3659): every artifact the platform publishes, at its
 * newest released version, qits-maintenance's {@code listArtifacts}, as the landing app's Components
 * page reads it. {@code --repository} narrows the table to one repository's artifacts here, by the
 * name the answer carries; the door itself takes no filter.
 */
@CommandLine.Command(name = "artifacts", mixinStandardHelpOptions = true,
        description = {"List the released artifacts: every package, image and daemon the platform's "
                + "repositories publish, at its newest released version, with the repository that releases "
                + "it, when, how far its SBOM got, how many repositories pin it and how many of those are "
                + "behind.",
                "GET /maintenance/api/artifacts (HTTP 200, a list of {ecosystem, name, repository, version, "
                        + "latest, occurredAt, sbomStatus, dependentCount, behindCount}). With --repository "
                        + "the table keeps that repository's artifacts only; -o json is the whole answer. "
                        + "`qits maintenance sbom versions` lists one artifact's older versions."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits maintenance artifacts",
                "  qits maintenance artifacts --repository qits-eventstream-javalib",
                "  qits maintenance artifacts -o json",
                "",
                "- SBOM is PENDING, INGESTED, MISSING or FAILED.",
                "- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:desk, qits:system or qits:agent."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
@TuiCommand(effect = Effect.READ)
public class ArtifactsCommand extends PlatformCommand {

    static final List<String> HEADERS = List.of("NAME", "ECOSYSTEM", "REPOSITORY", "VERSION", "LATEST", "RELEASED",
            "SBOM", "DEPENDENTS", "BEHIND");

    @CommandLine.ParentCommand
    MaintenanceCommand parent;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = parent.json();
        if (parent.project != null && !parent.project.isBlank()) {
            throw new CliFailure("artifacts lists every project's artifacts: leave --project out, or narrow it "
                    + "with --repository.", CliFailure.USAGE);
        }
        JsonNode answer = parent.maintenance(context).listArtifacts();
        if (json) {
            ProjectsApi.printJson(context.out(), answer);
            return 0;
        }
        String repository = parent.repository == null || parent.repository.isBlank() ? null : parent.repository.strip();
        List<List<String>> rows = rows(answer, repository);
        if (rows.isEmpty()) {
            context.out().println(repository == null ? "No artifact is released."
                    : "No artifact of " + SafeText.line(repository) + " is released.");
            return 0;
        }
        Table.print(context.out(), "", HEADERS, rows);
        return 0;
    }

    /** One row per artifact, in the order the service lists them; only {@code repository}'s when it is given. */
    static List<List<String>> rows(JsonNode artifacts, String repository) {
        List<List<String>> rows = new ArrayList<>();
        for (JsonNode artifact : artifacts) {
            if (repository != null && !repository.equals(text(artifact, "repository"))) {
                continue;
            }
            rows.add(List.of(cell(artifact, "name", 80), cell(artifact, "ecosystem", 10),
                    cell(artifact, "repository", 60), cell(artifact, "version", 24), cell(artifact, "latest", 24),
                    Table.time(SafeText.line(text(artifact, "occurredAt"))), cell(artifact, "sbomStatus", 10),
                    Long.toString(artifact.path("dependentCount").asLong()),
                    Long.toString(artifact.path("behindCount").asLong())));
        }
        return rows;
    }

    private static String cell(JsonNode node, String field, int max) {
        String value = SafeText.line(text(node, field));
        return value.isEmpty() ? "-" : Table.cell(value, max);
    }
}
