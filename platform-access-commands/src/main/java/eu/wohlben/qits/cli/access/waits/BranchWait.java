package eu.wohlben.qits.cli.access.waits;

import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import picocli.CommandLine;

import java.util.List;
import java.util.Locale;

/**
 * {@code qits wait branch}: wait on one's own work by the branch it is on, not by the release
 * request that happens to carry it now (epic qits-1676). A request id goes stale when the request
 * refolds or is superseded; the branch does not.
 * <p>
 * The wait is declared by qits-workspaces' own door (qits-3651): the body names the branch, the
 * repository and the target, and the service composes the selection, looks the branch up and
 * answers OPEN, MATCHED or BROKEN, the same way for this command, the MCP tool and the platform's
 * own membership wait. The command composes nothing and reads nothing first.
 */
@CommandLine.Command(name = "branch", mixinStandardHelpOptions = true,
        description = {"Wait until a branch is joined, released or live, or fails, in one repository or in every "
                + "repository that knows it. Prefer this to `wait release-request` for your own work: a request "
                + "id goes stale when the request refolds or is superseded, the branch does not.",
                "The platform composes the wait from the branch, --repository and --until, the same way for this "
                        + "command, the MCP tool and the wait it declares itself when a branch joins a request. "
                        + "With --repository the target is the repository's step: joined is JOINED or MOVED, "
                        + "released is RELEASED or LIVE, live is LIVE. Without it the target is everywhere, the "
                        + "least advanced step across the branch's repositories: joined is JOINED, RELEASED or "
                        + "LIVE, released is RELEASED or LIVE, live is LIVE. Every target also fires early on a "
                        + "step FAILED, CONFLICTED or WITHDRAWN, so a broken delivery wakes you. failed waits for "
                        + "a step FAILED or CONFLICTED.",
                "The platform looks the branch up as it declares. A target already reached answers at once: it "
                        + "says so and exits 0, with nothing to wait for. A branch already FAILED or CONFLICTED "
                        + "is old news: the wait stays open for the next outcome, after your fix is pushed and "
                        + "folded. A wait that can never fire (a withdrawn delivery, say) comes back BROKEN and "
                        + "exits 1. It prints where the branch stands now."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits wait branch ticket/qits-123 --until released",
                "  qits wait branch ticket/qits-123 --until joined --repository qits-ci-service",
                "  qits wait branch ticket/qits-123 --until live --timeout 1d",
                "  qits wait branch ticket/qits-123 --until failed --repository qits-ci-service",
                "",
                "- Give the branch's whole name, as you pushed it: the wait matches it exactly.",
                "- --repository takes the repository's name, as the event carries it.",
                "- A branch can carry on into a new request when its request releases without it or is "
                        + "superseded (MOVED): the wait does not care which request it is on.",
                "- For a project's long-running agent the wait is held for the item ticket/<id> or epic/<id> "
                        + "names, unless --work names another.",
                "- --project and --projects-url are deprecated and ignored: the platform's door does not scope a "
                        + "branch wait by project. Narrow it with --repository."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {"0:The wait is declared and printed (OPEN), or the branch already reached the target "
                + "(MATCHED: nothing to wait for); it says which.",
                "1:The platform refused (the message names the status), cannot be reached, or the wait came back "
                        + "BROKEN already (the message says why).",
                "2:Used wrongly (no holder, no branch, an --until that is not joined, released, live or failed), "
                        + "not signed in, or the session ended."})
public class BranchWait extends PlatformCommand {

    static final List<String> UNTIL = List.of("joined", "released", "live", "failed");

    @CommandLine.ParentCommand
    WaitCommand parent;

    @CommandLine.Parameters(paramLabel = "<branch>", description = "The branch, by its whole name: ticket/qits-123.")
    String branch;

    @CommandLine.Option(names = "--until", paramLabel = "joined|released|live|failed", required = true,
            description = "What to wait for: joined (in a release request), released (tagged), live (deployed, or "
                    + "released for a library) or failed (a red fold or a conflict).")
    String until;

    @CommandLine.Option(names = "--repository", paramLabel = "<name>",
            description = "Only this repository's delivery, by name. Default: every repository that knows the "
                    + "branch, by their least advanced step.")
    String repository;

    /** Deprecated (qits-3651): the door does not scope by project; kept so a documented call still runs. */
    @CommandLine.Option(names = "--project", paramLabel = "<project>",
            description = "Deprecated, ignored: the platform's door does not scope a branch wait by project. "
                    + "Narrow it with --repository.")
    String project;

    /** Deprecated with --project: nothing is read from the projects service any more. */
    @CommandLine.Option(names = "--projects-url", paramLabel = "<url>",
            description = "Deprecated, ignored: nothing is read from the projects service any more.")
    String projectsUrl;

    @CommandLine.Mixin
    WaitCommand.Declaration declaration;

    /** {@code {branch, repository?, until}}: the door's branch preset, label and timeout added by the caller. */
    static ObjectNode preset(String branch, String repository, String until) {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        body.put("branch", branch);
        if (repository != null) {
            body.put("repository", repository);
        }
        body.put("until", until);
        return body;
    }

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = json(parent.output);
        String name = branch == null ? "" : branch.strip();
        if (name.isEmpty()) {
            throw new CliFailure("Name the branch: its whole name, like ticket/qits-123.", CliFailure.USAGE);
        }
        if (name.length() > WhenGrammar.MAX_VALUE_LENGTH) {
            throw new CliFailure("The branch's name is longer than " + WhenGrammar.MAX_VALUE_LENGTH
                    + " characters.", CliFailure.USAGE);
        }
        String wanted = until == null ? "" : until.strip().toLowerCase(Locale.ROOT);
        if (!UNTIL.contains(wanted)) {
            throw new CliFailure("--until must be joined, released, live or failed, not '"
                    + SafeText.line(until == null ? "" : until.strip()) + "'.", CliFailure.USAGE);
        }
        String repo = repository == null || repository.isBlank() ? null : repository.strip();
        if ((project != null && !project.isBlank()) || (projectsUrl != null && !projectsUrl.isBlank())) {
            context.err().println("--project and --projects-url are deprecated and ignored: the platform does not "
                    + "scope a branch wait by project; narrow it with --repository");
        }
        String subject = "branch " + SafeText.line(name) + (repo == null ? "" : " in " + SafeText.line(repo));
        return parent.declarePreset(context, json, preset(name, repo, wanted), declaration, workOf(name), subject,
                "until " + wanted);
    }

    /**
     * The work item a branch is for, by the platform's naming: {@code ticket/<id>} or {@code
     * epic/<id>} is {@code <id>}; null for any other branch. A project agent's wait is held for it
     * when --work is not given (epic qits-2520), as the door itself defaults it.
     */
    static String workOf(String branch) {
        for (String prefix : List.of("ticket/", "epic/")) {
            if (branch.startsWith(prefix)) {
                String id = branch.substring(prefix.length());
                return id.isEmpty() || id.contains("/") ? null : id;
            }
        }
        return null;
    }
}
