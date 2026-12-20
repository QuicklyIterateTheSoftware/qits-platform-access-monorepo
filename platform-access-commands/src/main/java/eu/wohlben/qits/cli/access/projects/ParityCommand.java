package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.complete.ProjectSource;
import eu.wohlben.qits.cli.access.complete.RepositorySource;
import eu.wohlben.qits.cli.access.githost.GithostOption;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.release.ReleaseOption;
import eu.wohlben.qits.cli.tui.api.Completes;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.PrintStream;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

import static eu.wohlben.qits.cli.access.projects.ParityTables.text;

/**
 * {@code qits parity} (qits-3721): CLI/landing feature parity on qits-release-service, the same
 * view and actions as the landing app's Feature parity route. {@code list} reads each mirrored
 * app's report at its newest release (getProjectParity); {@code ticket} files an add or remove
 * ticket (fileParityTicket); {@code ignore} asks for the exclusion (ignoreParityEntry), which only a
 * person holding qits:admin may do. One request's own report is {@code qits release-request parity}.
 */
@CommandLine.Command(name = "parity", mixinStandardHelpOptions = true,
        subcommands = {ParityCommand.ListCommand.class, ParityCommand.TicketCommand.class,
                ParityCommand.IgnoreCommand.class},
        description = {"CLI/landing feature parity: the operations one of the two mirrored apps "
                + "(qits-platform-access-monorepo and qits-landing-app) makes and the other does not, from each "
                + "app's parity report at its newest release. list shows them, ticket files a ticket to add the "
                + "operation to the app that lacks it or to remove it from the app that makes it, and ignore "
                + "excludes it from the parity check with a reason.",
                "Parity is reported, never a gate: a release request's own report is `qits release-request "
                        + "parity`."},
        footerHeading = "%nNotes:%n",
        footer = {"- An entry is named by --provider, --operation and --made-by, as list shows them.",
                "- ticket is open to people and agents. ignore is for a person holding qits:admin: it commits the "
                        + "exclusion to the lacking app's .config/qits/release.yml on a maintenance branch and puts "
                        + "that on the app's release request; any other caller is refused (HTTP 403).",
                "- Asking again for an action already done answers what the first call did, and does nothing.",
                "- --project, --output and the *-url options may come before or after the command."})
public class ParityCommand implements Runnable {

    @CommandLine.Mixin
    ProjectsOptions options;

    @CommandLine.Mixin
    GithostOption githost;

    @CommandLine.Mixin
    ReleaseOption release;

    @Completes(ProjectSource.class)
    @CommandLine.Option(names = "--project", paramLabel = "<project>", scope = CommandLine.ScopeType.INHERIT,
            description = "The project: its id, slug or name.")
    String project;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    /** Checks --project, then finds the project: the parity doors take its id. */
    InProject inProject(CliContext context) throws CliFailure, InterruptedException {
        String wanted = RepositoriesCommand.required(project, RepositoriesCommand.NAME_THE_PROJECT);
        ProjectsApi api = ProjectsApi.connect(context, options.projectsUrl, githost.githostUrl, release.releaseUrl);
        JsonNode found = api.project(wanted);
        return new InProject(api, ProjectsApi.text(found, "id"));
    }

    record InProject(ProjectsApi api, String projectId) {
    }

    /** The entry options every action takes. */
    public static class EntryOptions {

        @CommandLine.Option(names = "--provider", paramLabel = "<service>", required = true,
                description = "The provider service of the operation, as list shows it (qits-observability-goservice).")
        String provider;

        @CommandLine.Option(names = "--operation", paramLabel = "<operationId>", required = true,
                description = "The operation's operationId, as list shows it (getMemoryReport).")
        String operation;

        @CommandLine.Option(names = "--made-by", paramLabel = "<repository>", required = true,
                description = "The app that makes the operation, by repository name, as list's MADE BY shows it.")
        String madeBy;

        void check() throws CliFailure {
            provider = RepositoriesCommand.required(provider, "--provider must not be empty.");
            operation = RepositoriesCommand.required(operation, "--operation must not be empty.");
            madeBy = RepositoriesCommand.required(madeBy, "--made-by must not be empty.");
        }

        String label() {
            return SafeText.line(provider + " " + operation + " (made by " + madeBy + ")");
        }
    }

    @CommandLine.Command(name = "list", mixinStandardHelpOptions = true,
            description = {"List the project's parity: for each mirrored app, its report at its newest release, "
                    + "with the operations it makes that the other app does not.",
                    "A row per entry: its status (unmatched, or ignored with the exclusion's reason), the "
                            + "operation, the app that makes it and the one that lacks it, the commit and tickets "
                            + "that introduced it (a dash when they could not be traced), and the actions already "
                            + "taken on it (add or remove with their ticket, ignore with its release request; "
                            + "pending while it runs).",
                    "--repository shows one app only; --unmatched leaves the ignored entries out. -o json prints "
                            + "the service's answer whole.",
                    "Sends GET /release/api/projects/{projectId}/parity."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits parity --project qits list",
                    "  qits parity --project qits list --repository qits-landing-app --unmatched",
                    "  qits parity --project qits list -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(effect = Effect.READ)
    public static class ListCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ParityCommand parent;

        @Completes(RepositorySource.class)
        @CommandLine.Option(names = "--repository", paramLabel = "<repository>",
                description = "Only this app: its repository name or id. Applied here, not to the json form.")
        String repository;

        @CommandLine.Option(names = "--unmatched",
                description = "Only the unmatched entries; the ignored ones are left out. Not applied to the json form.")
        boolean unmatched;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.options.output);
            InProject in = parent.inProject(context);
            JsonNode answer = in.api().release().projectParity(in.projectId());
            if (json) {
                SafeJson.print(context.out(), answer);
                return 0;
            }
            String wanted = repository == null || repository.isBlank() ? null : repository.strip();
            List<JsonNode> shown = new ArrayList<>();
            answer.path("repositories").forEach(r -> {
                if (wanted == null || wanted.equalsIgnoreCase(ProjectsApi.text(r, "repoName"))
                        || wanted.equalsIgnoreCase(ProjectsApi.text(r, "repoId"))) {
                    shown.add(r);
                }
            });
            PrintStream out = context.out();
            if (shown.isEmpty()) {
                out.println(wanted == null
                        ? "No parity yet: no mirrored app of this project has released a parity report."
                        : "No parity for '" + SafeText.line(wanted) + "'"
                                + ": it is no mirrored app of this project, or has released no parity report.");
                return 0;
            }
            boolean first = true;
            for (JsonNode r : shown) {
                if (!first) {
                    out.println();
                }
                first = false;
                String name = text(r, "repoName").isEmpty() ? text(r, "repoId") : text(r, "repoName");
                out.println(name + " at " + text(r, "version") + ": " + r.path("unmatched").asInt() + " unmatched, "
                        + r.path("ignored").asInt() + " ignored, compared with " + text(r, "counterpart")
                        + (text(r, "counterpartAt").isEmpty() ? "" : " at " + text(r, "counterpartAt")) + ".");
                ParityTables.printEntries(out, "  ", r.path("entries"), true,
                        e -> !unmatched || "unmatched".equals(ProjectsApi.text(e, "status").toLowerCase(Locale.ROOT)));
            }
            return 0;
        }
    }

    @CommandLine.Command(name = "ticket", mixinStandardHelpOptions = true,
            description = {"File a ticket for an unmatched parity entry, through qits-projects, in the project: "
                    + "--kind add asks to make the operation in the app that lacks it, --kind remove asks to stop "
                    + "making it in the app that makes it. The ticket names the commit and tickets that "
                    + "introduced the interaction.",
                    "It prints the ticket's qualified id. Asking again answers the ticket the first call filed, "
                            + "and files nothing.",
                    "Sends POST /release/api/projects/{projectId}/parity/tickets."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits parity --project qits ticket --kind add --provider qits-observability-goservice "
                    + "--operation getMemoryReport --made-by qits-landing-app",
                    "  qits parity --project qits ticket --kind remove --provider qits-artifacts-goservice "
                            + "--operation getApk --made-by qits-platform-access-monorepo -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE,
                    "1:The platform refused (for example no such unmatched entry, HTTP 404, or the same action "
                            + "still running, HTTP 409), or cannot be reached.",
                    HelpText.USAGE})
    public static class TicketCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ParityCommand parent;

        @CommandLine.Option(names = "--kind", paramLabel = "add|remove", required = true,
                description = "add: make the operation in the app that lacks it. remove: stop making it in the app "
                        + "that makes it.")
        String kind;

        @CommandLine.Mixin
        EntryOptions entry;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.options.output);
            String wanted = kind == null ? "" : kind.strip().toLowerCase(Locale.ROOT);
            if (!wanted.equals("add") && !wanted.equals("remove")) {
                throw new CliFailure("--kind is add or remove, not '" + kind + "'.", CliFailure.USAGE);
            }
            entry.check();
            InProject in = parent.inProject(context);
            JsonNode action = in.api().release().fileParityTicket(in.projectId(), entry.provider, entry.operation,
                    entry.madeBy, wanted);
            if (json) {
                SafeJson.print(context.out(), action);
                return 0;
            }
            ParityTables.printAction(context.out(), entry.label(), action);
            return 0;
        }
    }

    @CommandLine.Command(name = "ignore", mixinStandardHelpOptions = true,
            description = {"Ignore an unmatched parity entry, with a reason: the platform commits the exclusion to "
                    + "the release config (.config/qits/release.yml, contracts.mirror.excluded) of the app that "
                    + "lacks the operation, on the maintenance branch maintenance/automations/parity-ignore/"
                    + "<provider>/<operationId>, and puts that branch on the app's release request. The entry "
                    + "reads ignored once that request releases.",
                    "Only a person holding qits:admin may ignore an entry: any other caller, every agent "
                            + "included, is refused with HTTP 403. An agent files a ticket instead, or asks a "
                            + "person.",
                    "Asking again answers the ignore the first call made. An entry already ignored is HTTP 409.",
                    "Sends POST /release/api/projects/{projectId}/parity/ignores."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits parity --project qits ignore --provider qits-observability-goservice "
                    + "--operation getMemoryReport --made-by qits-landing-app --reason \"the CLI shows no memory "
                    + "report yet\""},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE,
                    "1:The platform refused (HTTP 403 for anyone but a person holding qits:admin, HTTP 404 for no "
                            + "such unmatched entry, HTTP 409 when it is already ignored or the same ignore still "
                            + "runs), or cannot be reached.",
                    HelpText.USAGE})
    public static class IgnoreCommand extends PlatformCommand {

        /** What a 403 adds to the platform's refusal: who may ignore, and what to do instead. */
        static final String ADMIN_ONLY = "Ignoring a parity entry is for a person holding qits:admin. File a ticket "
                + "instead (`qits parity ticket --kind add|remove ...`), or ask a person to ignore it.";

        @CommandLine.ParentCommand
        ParityCommand parent;

        @CommandLine.Mixin
        EntryOptions entry;

        @CommandLine.Option(names = "--reason", paramLabel = "<text>", required = true,
                description = "Why the other app does not make the operation: written into the exclusion, at most "
                        + "500 characters.")
        String reason;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.options.output);
            entry.check();
            String why = RepositoriesCommand.required(reason, "--reason must not be empty.");
            if (why.length() > 500) {
                throw new CliFailure("--reason has " + why.length() + " characters; at most 500.", CliFailure.USAGE);
            }
            InProject in = parent.inProject(context);
            JsonNode action;
            try {
                action = in.api().release().ignoreParityEntry(in.projectId(), entry.provider, entry.operation,
                        entry.madeBy, why);
            } catch (CliFailure refused) {
                if (refused.status() == 403) {
                    throw CliFailure.refused(refused.getMessage() + System.lineSeparator() + ADMIN_ONLY, 403);
                }
                throw refused;
            }
            if (json) {
                SafeJson.print(context.out(), action);
                return 0;
            }
            ParityTables.printAction(context.out(), entry.label(), action);
            return 0;
        }
    }
}
