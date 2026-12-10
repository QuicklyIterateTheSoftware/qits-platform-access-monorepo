package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.githost.GithostApi;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits repositories loc} (qits-3659): every repository's lines of code per language, the
 * githost's {@code listLoc}, as the landing app's Components page reads it. The githost answers each
 * repository by its id only, so the table names it from {@code listRepositoryRecords} where that
 * can be read, and by its id where it cannot.
 */
@CommandLine.Command(name = "loc", mixinStandardHelpOptions = true,
        description = {"List the lines of code of every repository at its main branch's tip, one row per "
                + "repository and language: the language, its category (CODE, DATA, DOCS ...), and its lines in "
                + "main sources and in tests. A repository not counted yet has one row with no language.",
                "STATUS is COUNTED, STALE (counted at an older commit; a new count is on its way) or PENDING "
                        + "(not counted yet). Reads GET /githost/api/loc, and GET /githost/api/repository-records "
                        + "for the repositories' names."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits repositories loc",
                "  qits repositories loc -o json",
                "",
                "- Lists every project's repositories; it takes no --project.",
                "- -o json is the githost's answer as it came, by repository id."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
@TuiCommand(effect = Effect.READ)
public class RepositoryLocCommand extends PlatformCommand {

    static final List<String> HEADERS = List.of("REPOSITORY", "STATUS", "COMMIT", "LANGUAGE", "CATEGORY", "MAIN",
            "TEST");

    @CommandLine.ParentCommand
    RepositoriesCommand parent;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = json(parent.options.output);
        if (parent.project != null && !parent.project.isBlank()) {
            throw new CliFailure("loc lists every project's repositories: leave --project out.", CliFailure.USAGE);
        }
        GithostApi githost = GithostApi.connect(context, parent.githost.githostUrl);
        JsonNode answer = githost.loc();
        if (json) {
            SafeJson.print(context.out(), answer);
            return 0;
        }
        List<List<String>> rows = rows(answer, names(githost));
        if (rows.isEmpty()) {
            context.out().println("The githost counts no repository.");
            return 0;
        }
        Table.print(context.out(), "", HEADERS, rows);
        return 0;
    }

    /**
     * One row per repository and language, in the githost's order; a repository with no language yet
     * has one row of dashes. A repository is named from {@code names} where it knows the id.
     */
    public static List<List<String>> rows(JsonNode answer, Map<String, String> names) {
        List<List<String>> rows = new ArrayList<>();
        for (JsonNode entry : answer.path("entries")) {
            String id = text(entry, "repositoryId");
            String repository = Table.cell(SafeText.line(names.getOrDefault(id, id)), 60);
            String status = Table.cell(SafeText.line(text(entry, "status")), 10);
            String sha = SafeText.line(text(entry, "commitSha"));
            String commit = sha.isEmpty() ? "-" : sha.substring(0, Math.min(12, sha.length()));
            JsonNode languages = entry.path("languages");
            if (!languages.isArray() || languages.isEmpty()) {
                rows.add(List.of(repository, status, commit, "-", "-", "-", "-"));
                continue;
            }
            for (JsonNode language : languages) {
                rows.add(List.of(repository, status, commit, Table.cell(SafeText.line(text(language, "language")), 30),
                        Table.cell(SafeText.line(text(language, "category")), 10),
                        Long.toString(language.path("mainLines").asLong()),
                        Long.toString(language.path("testLines").asLong())));
            }
        }
        return rows;
    }

    /** Each repository's name by its id; nothing when the records cannot be read, so the ids show instead. */
    private static Map<String, String> names(GithostApi githost) throws InterruptedException {
        Map<String, String> names = new HashMap<>();
        try {
            for (JsonNode repository : githost.repositoryRecords().path("repositories")) {
                if (!text(repository, "name").isEmpty()) {
                    names.put(text(repository, "id"), text(repository, "name"));
                }
            }
        } catch (CliFailure unreadable) {
            // The ids are still right; a name is only a convenience.
        }
        return names;
    }
}
