package eu.wohlben.qits.cli.access.projects;

import eu.wohlben.qits.cli.tui.api.TuiCommand;
import eu.wohlben.qits.cli.tui.api.Effect;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.ArrayNode;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.githost.GithostApi;
import eu.wohlben.qits.cli.access.githost.GithostOption;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.access.complete.ProjectSource;
import eu.wohlben.qits.cli.access.complete.RepositorySource;
import eu.wohlben.qits.cli.tui.api.Completes;
import picocli.CommandLine;

import java.util.ArrayList;
import java.util.List;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

@CommandLine.Command(name = "repositories", mixinStandardHelpOptions = true,
        subcommands = {RepositoriesCommand.ListCommand.class, RepositoriesCommand.CreateCommand.class,
                RepositoriesCommand.DeleteCommand.class, RepositoriesCommand.ReconcileCommand.class,
                RepositoriesCommand.ArchiveCommand.class, RepositoriesCommand.UnarchiveCommand.class,
                RepositoriesCommand.RestoreCommand.class,
                RepositoryGitCommands.BranchesCommand.class, RepositoryGitCommands.CommitsCommand.class,
                RepositoryGitCommands.CommitChangesCommand.class, RepositoryGitCommands.CommitDiffCommand.class,
                RepositoryGitCommands.CommitSubjectsCommand.class, RemoteLoginCommand.class,
                RepositoriesCommand.BackupCommand.class, RepositoryLocCommand.class},
        description = {"The repositories of one project: list shows them, create stands a new one up, archive retires "
                + "one, delete removes an archived one (or one with no history) for good, reconcile brings the "
                + "rows in line with the wrapper. "
                + "Release requests take a repository's id or name as --repository.",
                "reconcile here is the repository rows alone; the project's own configuration (project.yml) and "
                        + "its dns record are `qits projects reconcile`.",
                "branches, commits, commit-changes, commit-diff and commit-subjects read one repository's git "
                        + "history; each takes the repository as --repository <id or name>.",
                "Every repository read and write (list, create, delete, reconcile, archive, unarchive, restore, the "
                        + "history reads, backup reset, remote-login and every lookup of --repository) asks the "
                        + "githost (qits-githost-goservice). The project itself is still looked up on the projects "
                        + "service.",
                "archive runs safety pre-checks, renames the repository to archived_<name> in the catalog (and "
                        + "its GitHub backup twin, when it has one), opens a wrapper release request to remove "
                        + "the submodule when declared, and with --purge also removes its published packages "
                        + "from qits-artifacts. unarchive strips archived_ and restores it in the catalog "
                        + "without touching the wrapper. restore brings back a repository that is gone from the "
                        + "git host, from its GitHub backup twin, straight into the archive as archived_<name>.",
                "To retire a repository, archive it. delete refuses a repository that has history and is "
                        + "not archived (HTTP 409, archive-first), and on an archived one it destroys the "
                        + "history for good.",
                "remote-login attaches this terminal to a repository's backup-remote sign-in, where git asks for "
                        + "the credentials the project's backups push with.",
                "The backups push to GitHub through qits-egress-goservice with the project's token, the "
                        + "setting QITS_EGRESS_SECRET_PROJECT_<SLUG>_GITHUB_BACKUP. When it is missing or "
                        + "rejected, list prints a prefilled link to GitHub's fine-grained token form for the "
                        + "backup organisation and the qits deployments settings set command that stores it.",
                "loc lists every repository's lines of code per language, as the githost counts them at its "
                        + "main branch's tip.",
                "backup reset makes a repository's backup twin ours when its main shares no history with ours "
                        + "(a forge's seed commit).",
                "A repository's name says the role it plays to a reader, but it decides nothing (owner ruling "
                        + "2026-11-03): state the kind with create's --archetype, or declare it in the "
                        + "repository's own .config/qits/repository.yml (repository.archetype), which the wrapper "
                        + "reconcile applies. With neither, the repository simply has no archetype yet."})
public class RepositoriesCommand implements Runnable {

    @CommandLine.Mixin
    ProjectsOptions options;

    @CommandLine.Mixin
    GithostOption githost;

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

    /** The projects service, with the githost where repositories are looked up. */
    ProjectsApi api(CliContext context) throws CliFailure, InterruptedException {
        return ProjectsApi.connect(context, options.projectsUrl, githost.githostUrl);
    }

    static String required(String value, String message) throws CliFailure {
        if (value == null || value.isBlank()) {
            throw new CliFailure(message, CliFailure.USAGE);
        }
        return value.strip();
    }

    static final String NAME_THE_PROJECT = "Name the project: --project <id, slug or name>.";

    @CommandLine.Command(name = "list", mixinStandardHelpOptions = true,
            description = {"List the project's repositories: name, archetype, component and id. --project may come "
                    + "before or after list. Reads GET /githost/api/projects/{id}/repositories.",
                    "With --all instead of --project it lists every project's repositories, as the platform's "
                            + "Repositories page does: name, archetype, whether its wrapper declares it, project id "
                            + "and id (GET /githost/api/repository-records).",
                    "Archived repositories are hidden unless --archived is given, which includes them alongside "
                            + "live ones and adds an ARCHIVED column to the table.",
                    "The githost follows the projects service's rows: a repository made a moment ago shows up "
                            + "within about a minute.",
                    "When a repository's last backup says the project's GitHub backup token is missing or "
                            + "rejected (AUTH_REQUIRED, or the egress answering 502 for a secret it does not hold), "
                            + "the table is followed by GitHub's fine-grained token form prefilled for the backup "
                            + "organisation (https://github.com/settings/personal-access-tokens/new?name=qits-backup-"
                            + "<org>&description=...&target_name=<org>&contents=write&administration=write&"
                            + "expires_in=365) and the command that stores it: qits deployments settings set "
                            + "--application qits-egress-goservice --environment dev --key "
                            + "QITS_EGRESS_SECRET_PROJECT_<SLUG>_GITHUB_BACKUP --secret. Select All repositories on "
                            + "the form, and redeploy qits-egress-goservice after storing the token."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits repositories --project qits list", "  qits repositories list --project qits --archived",
                    "  qits repositories list --project qits -o json", "  qits repositories list --all"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(effect = Effect.READ)
    public static class ListCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        RepositoriesCommand parent;

        @CommandLine.Option(names = "--all", description = "Every project's repositories, not one project's.")
        boolean all;

        @CommandLine.Option(names = "--archived",
                description = "Include archived repositories alongside live ones.")
        boolean archived;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.options.output);
            if (all) {
                if (parent.project != null && !parent.project.isBlank()) {
                    throw new CliFailure("Name a project or --all, not both.", CliFailure.USAGE);
                }
                JsonNode answer = GithostApi.connect(context, parent.githost.githostUrl).repositoryRecords();
                JsonNode view = archived ? answer : filterArchived(answer);
                if (json) {
                    ProjectsApi.printJson(context.out(), view);
                    return 0;
                }
                List<List<String>> rows = new ArrayList<>();
                for (JsonNode r : view.path("repositories")) {
                    if (archived) {
                        rows.add(List.of(Table.cell(text(r, "name"), 60), Table.cell(text(r, "archetype"), 30),
                                r.path("declared").asBoolean() ? "yes" : "no",
                                r.path("archived").asBoolean(false) ? "yes" : "no",
                                Table.cell(text(r, "projectId"), 64), Table.cell(text(r, "id"), 64)));
                    } else {
                        rows.add(List.of(Table.cell(text(r, "name"), 60), Table.cell(text(r, "archetype"), 30),
                                r.path("declared").asBoolean() ? "yes" : "no", Table.cell(text(r, "projectId"), 64),
                                Table.cell(text(r, "id"), 64)));
                    }
                }
                if (rows.isEmpty()) {
                    context.out().println("There are no repositories.");
                    return 0;
                }
                List<String> headers = archived
                        ? List.of("NAME", "ARCHETYPE", "DECLARED", "ARCHIVED", "PROJECT", "ID")
                        : List.of("NAME", "ARCHETYPE", "DECLARED", "PROJECT", "ID");
                Table.print(context.out(), "", headers, rows);
                return 0;
            }
            String wanted = required(parent.project, NAME_THE_PROJECT);
            ProjectsApi api = parent.api(context);
            JsonNode project = api.project(wanted);
            JsonNode answer = api.githost().projectRepositories(text(project, "id"));
            JsonNode view = archived ? answer : filterArchived(answer);
            if (json) {
                ProjectsApi.printJson(context.out(), view);
                return 0;
            }
            List<JsonNode> repositories = ProjectsApi.entries(view, "repository");
            if (repositories.isEmpty()) {
                context.out().println("Project " + ProjectsApi.projectLabel(project) + " has no repositories.");
                return 0;
            }
            List<String> headers = archived
                    ? List.of("NAME", "ARCHETYPE", "COMPONENT", "ARCHIVED", "ID")
                    : List.of("NAME", "ARCHETYPE", "COMPONENT", "ID");
            Table.print(context.out(), "", headers, repositories.stream()
                    .map(r -> archived
                            ? List.of(Table.cell(text(r, "name"), 60), Table.cell(text(r, "archetype"), 30),
                                    Table.cell(text(r, "component"), 40),
                                    r.path("archived").asBoolean(false) ? "yes" : "no", Table.cell(text(r, "id"), 64))
                            : List.of(Table.cell(text(r, "name"), 60), Table.cell(text(r, "archetype"), 30),
                                    Table.cell(text(r, "component"), 40), Table.cell(text(r, "id"), 64)))
                    .toList());
            BackupToken.hint(answer, SafeText.line(text(project, "slug"))).forEach(context.out()::println);
            return 0;
        }

        /** Copy of {@code answer} with archived rows removed from {@code entries} and {@code repositories}. */
        private static JsonNode filterArchived(JsonNode answer) {
            if (!(answer instanceof ObjectNode)) {
                return answer;
            }
            ObjectNode filtered = answer.deepCopy();
            if (filtered.has("entries") && filtered.get("entries").isArray()) {
                ArrayNode kept = filtered.arrayNode();
                for (JsonNode entry : filtered.get("entries")) {
                    if (!entry.path("repository").path("archived").asBoolean(false)) {
                        kept.add(entry);
                    }
                }
                filtered.set("entries", kept);
            }
            if (filtered.has("repositories") && filtered.get("repositories").isArray()) {
                ArrayNode kept = filtered.arrayNode();
                for (JsonNode repo : filtered.get("repositories")) {
                    if (!repo.path("archived").asBoolean(false)) {
                        kept.add(repo);
                    }
                }
                filtered.set("repositories", kept);
            }
            return filtered;
        }
    }

    /**
     * Stands a repository up: a blank one on the platform's git host, and the entry that mounts it
     * in the project's wrapper.
     *
     * <p><b>--archetype states the kind; the name never did (owner ruling 2026-11-03).</b> The name's
     * role suffix is a convention for a reader, not an input any service reads. A caller states the
     * kind with this flag, or leaves it to the repository's own {@code .config/qits/repository.yml}
     * once a wrapper reconcile applies it; with neither, the row is created with no archetype at
     * all. The archetype is still printed, because it is what the door answered, never what this
     * command derived.
     */
    @CommandLine.Command(name = "create", mixinStandardHelpOptions = true,
            description = {"Create a repository in the project: a blank one on the platform's git host, seeded "
                    + "with the repository template, and mounted in the project's wrapper.",
                    "The NAME says what kind of component it is to a reader; it decides nothing. State the kind "
                            + "with --archetype, or leave it to the repository's own "
                            + ".config/qits/repository.yml (repository.archetype), which a wrapper reconcile "
                            + "applies. With neither, the repository has no archetype until one is declared. "
                            + "Name the repository <component>[-<modifier>]-<role> all the same, so a reader "
                            + "still sees the role.",
                    "--component places the wrapper entry at components/<component>/<name>. Without it the "
                            + "wrapper's own layout decides."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  qits repositories --project qits create qits-docs-app --component qits-docs --archetype app",
                    "  qits repositories create qits-payments-service --project qits --component qits-payments "
                            + "--archetype service",
                    "  qits repositories --project qits create qits-docs-app -o json",
                    "",
                    "- --archetype: SERVICE, DAEMON, LIBRARY, FRONTEND, APP, CLI or IMAGE, any case. Anything "
                            + "else is left for the service to refuse.",
                    "- Creating a repository needs the role qits:admin or qits:agent.",
                    "- The command prints what the service answered: the name, the archetype (if any was "
                            + "declared), the component, the id, and the wrapper path the entry was written at."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The repository exists and the wrapper names it.",
                    "1:The platform refused (the message names the status and what to do next), or cannot be "
                            + "reached.",
                    HelpText.USAGE})
    public static class CreateCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        RepositoriesCommand parent;

        @CommandLine.Parameters(index = "0", paramLabel = "<name>",
                description = "The repository's name. Its role suffix tells a reader what kind of component it "
                        + "is, but decides nothing: state the kind with --archetype. It is also what "
                        + "../<name>.git resolves to.")
        String name;

        @CommandLine.Option(names = "--component", paramLabel = "<component>",
                description = "The technical component to mount the entry under: components/<component>/<name>. "
                        + "Default: the wrapper's own layout decides.")
        String component;

        @CommandLine.Option(names = "--archetype", paramLabel = "<archetype>",
                description = "The kind of component this is: SERVICE, DAEMON, LIBRARY, FRONTEND, APP, CLI or "
                        + "IMAGE, any case. Default: none: the repository has no archetype until this, or its "
                        + ".config/qits/repository.yml, declares one.")
        String archetype;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.options.output);
            String wanted = required(parent.project, NAME_THE_PROJECT);
            String repository = required(name, "Name the repository to create: `qits repositories --project "
                    + "<project> create <name>`.");
            ProjectsApi api = parent.api(context);
            JsonNode project = api.project(wanted);
            JsonNode answer;
            try {
                answer = api.githost().createRepository(text(project, "id"), repository, component, archetype);
            } catch (CliFailure refused) {
                throw explain(refused, repository);
            }
            if (json) {
                ProjectsApi.printJson(context.out(), answer);
                return 0;
            }
            print(context, answer);
            return 0;
        }

        /**
         * What the service answered, the archetype first among equals: it is what the row was
         * declared as, through --archetype or the repository's .config/qits/repository.yml, not
         * what this command guessed from the name. A repository declared as neither prints a dash,
         * the same as any other empty cell (Table.cell). The wrapper path is the proof the wrapper
         * entry was written; the service leaves it out when there is none, and then so does this.
         */
        private static void print(CliContext context, JsonNode answer) {
            JsonNode repository = answer.path("repository");
            context.out().println("Repository " + text(repository, "name"));
            List<List<String>> rows = new ArrayList<>(List.of(
                    List.of("archetype", Table.cell(text(repository, "archetype"), 30)),
                    List.of("component", Table.cell(text(repository, "component"), 40)),
                    List.of("id", Table.cell(text(repository, "id"), 64))));
            String wrapperPath = text(answer, "wrapperPath");
            if (!wrapperPath.isEmpty()) {
                rows.add(List.of("wrapper entry", Table.cell(wrapperPath, 200)));
            }
            Table.print(context.out(), "  ", null, rows);
        }

        /**
         * The one refusal this command meets in the ordinary course of standing a repository up,
         * with the step that follows it. It is the platform's own answer, so it keeps the refusal's
         * exit code; what this adds is the sentence that says what to do next.
         */
        private static CliFailure explain(CliFailure refused, String repository) {
            String said = refused.getMessage() == null ? "" : refused.getMessage();
            if (refused.status() == 403) {
                return new CliFailure(said + System.lineSeparator()
                        + "Creating a repository needs qits:admin or qits:agent. A 403 on an agent credential "
                        + "means the service has not been released with that role on this door yet.",
                        CliFailure.FAILED);
            }
            return refused;
        }
    }

    @CommandLine.Command(name = "delete", mixinStandardHelpOptions = true,
            description = {"Delete a repository for good: its row and its bare repository on the platform's git "
                    + "host. Its history is destroyed and cannot be brought back from the git host.",
                    "Delete is not how a repository is retired. To retire a repository, archive it (`qits "
                            + "repositories archive`): its history stays, and unarchive brings it back.",
                    "The githost deletes only an archived repository or one with no history. A repository that "
                            + "has history and is not archived is refused (HTTP 409, archive-first), and so is "
                            + "one the wrapper still declares (HTTP 409, still-declared); the service's own "
                            + "sentence is printed. Deleting an archived repository destroys its history for good.",
                    "Sends DELETE /githost/api/repositories/{id}."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits repositories --project qits delete --repository archived_qits-old-service",
                    "",
                    "- Needs qits:admin; anybody else gets HTTP 403."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The repository is gone.",
                    "1:The platform refused (for example your roles, HTTP 403, a repository it does not know, HTTP "
                            + "404, one with history that is not archived, HTTP 409 archive-first, or one the "
                            + "wrapper still declares, HTTP 409 still-declared), or cannot be reached.",
                    HelpText.USAGE})
    public static class DeleteCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        RepositoriesCommand parent;

        @Completes(RepositorySource.class)
        @CommandLine.Option(names = "--repository", paramLabel = "<repository>",
                description = "The repository (required): its id or name.")
        String repository;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.options.output);
            String wantedProject = required(parent.project, NAME_THE_PROJECT);
            String wantedRepository = required(repository, "Name the repository: --repository <id or name>.");
            ProjectsApi api = parent.api(context);
            JsonNode repo = api.repository(api.project(wantedProject), wantedRepository);
            JsonNode answer = api.githost().deleteRepository(text(repo, "id"));
            if (json) {
                ProjectsApi.printJson(context.out(), answer);
                return 0;
            }
            context.out().println("Deleted repository " + SafeText.line(text(repo, "name")) + ".");
            return 0;
        }
    }

    @CommandLine.Command(name = "reconcile", mixinStandardHelpOptions = true,
            description = {"Bring the project's repository rows in line with what its wrapper declares on main, as "
                    + "the Repositories page's Reconcile does: an entry with no row gets one, a row's archetype and "
                    + "component follow the repository's own declaration.",
                    "Sends POST /githost/api/projects/{id}/repositories/reconcile and prints each wrapper entry "
                            + "with what was done to it.",
                    "It asks the githost and touches only the repository rows. The project's own configuration "
                            + "(project.yml) and its dns record are `qits projects reconcile`, which asks the "
                            + "projects service."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits repositories --project qits reconcile",
                    "  qits repositories reconcile --project qits -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The rows follow the wrapper.", HelpText.REFUSED, HelpText.USAGE})
    public static class ReconcileCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        RepositoriesCommand parent;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.options.output);
            String wanted = required(parent.project, NAME_THE_PROJECT);
            ProjectsApi api = parent.api(context);
            JsonNode answer = api.githost().reconcileRepositories(text(api.project(wanted), "id"));
            if (json) {
                ProjectsApi.printJson(context.out(), answer);
                return 0;
            }
            List<List<String>> rows = new ArrayList<>();
            for (JsonNode e : answer.path("entries")) {
                rows.add(List.of(Table.cell(text(e, "name"), 60), Table.cell(text(e, "outcome"), 20),
                        Table.cell(text(e, "archetype"), 30), Table.cell(text(e, "path"), 120),
                        Table.cell(text(e, "warning"), 200)));
            }
            if (rows.isEmpty()) {
                context.out().println("The wrapper declares no repositories.");
                return 0;
            }
            Table.print(context.out(), "", List.of("NAME", "OUTCOME", "ARCHETYPE", "PATH", "WARNING"), rows);
            return 0;
        }
    }

    /**
     * Shared by {@link ArchiveCommand} and {@link UnarchiveCommand}: the {@code --repository}
     * option and the resolve-then-call-then-print shape, which is the whole of each command but
     * for which door it calls.
     */
    abstract static class ArchiveAction extends PlatformCommand {

        @CommandLine.ParentCommand
        RepositoriesCommand parent;

        @Completes(RepositorySource.class)
        @CommandLine.Option(names = "--repository", paramLabel = "<repository>",
                description = "The repository (required): its id or name.")
        String repository;

        abstract JsonNode call(ProjectsApi api, String repoId) throws CliFailure, InterruptedException;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.options.output);
            String wantedProject = required(parent.project, NAME_THE_PROJECT);
            String wantedRepository = required(repository, "Name the repository: --repository <id or name>.");
            ProjectsApi api = parent.api(context);
            JsonNode repo = api.repository(api.project(wantedProject), wantedRepository);
            JsonNode answer = call(api, text(repo, "id"));
            if (json) {
                ProjectsApi.printJson(context.out(), answer);
                return 0;
            }
            print(context, answer);
            return 0;
        }

        /** outcome, archived, names, purge result, wrapper branch/release request (if any), and detail. */
        private static void print(CliContext context, JsonNode answer) {
            List<List<String>> rows = new ArrayList<>(List.of(
                    List.of("outcome", Table.cell(text(answer, "outcome"), 20)),
                    List.of("archived", answer.path("archived").asBoolean() ? "yes" : "no")));
            String previousName = text(answer, "previousName");
            if (!previousName.isEmpty()) {
                rows.add(List.of("previous name", Table.cell(previousName, 120)));
            }
            String name = text(answer, "name");
            if (!name.isEmpty()) {
                rows.add(List.of("name", Table.cell(name, 120)));
            }
            JsonNode purged = answer.path("purged");
            if (purged.isBoolean()) {
                rows.add(List.of("purged", purged.asBoolean() ? "yes" : "no"));
            }
            JsonNode removedPackages = answer.path("removedPackages");
            if (!removedPackages.isMissingNode() && !removedPackages.isNull()) {
                rows.add(List.of("removed packages", Table.cell(removedPackages.asText(), 30)));
            }
            String branch = text(answer, "branch");
            if (!branch.isEmpty()) {
                rows.add(List.of("branch", Table.cell(branch, 120)));
            }
            String qualifiedId = text(answer, "qualifiedId");
            if (!qualifiedId.isEmpty()) {
                rows.add(List.of("release request", Table.cell(qualifiedId, 60)));
            }
            String detail = text(answer, "detail");
            if (!detail.isEmpty()) {
                rows.add(List.of("detail", Table.cell(detail, 200)));
            }
            Table.print(context.out(), "  ", null, rows);
        }
    }

    /**
     * Archives a repository in the catalog (epic qits-3743): safety pre-checks, optional package
     * purge ({@code --purge}), GitHub backup twin rename, catalog archive and rename to
     * {@code archived_<name>}, and wrapper submodule removal release request when declared. See
     * {@link GithostApi#archiveRepository(String, boolean)}.
     */
    @CommandLine.Command(name = "archive", mixinStandardHelpOptions = true,
            description = {"Archive a repository in the catalog: rename it to archived_<name> and hide it from "
                    + "default lists.",
                    "Runs safety pre-checks first: wrapper and agent-config repositories cannot be archived, no "
                            + "active deployments, active CI runs, open release requests or live pact or "
                            + "artifact-pin dependents may exist, and archived_<name> must be free. When checks "
                            + "pass, renames any GitHub backup twin to archived_<name>, atomically marks the "
                            + "repository archived and renames it to archived_<name> in the catalog, and opens "
                            + "a wrapper release request on archive/<name> to remove the submodule entry when "
                            + "declared.",
                    "Published packages are kept by default. Pass --purge to also purge the repository's "
                            + "published packages from qits-artifacts (irreversible).",
                    "Idempotent (outcome unchanged) when already archived and --purge is not set.",
                    "POST /githost/api/repositories/{id}/archive."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits repositories --project qits archive --repository qits-ci-service",
                    "  qits repositories --project qits archive --repository qits-ci-service --purge",
                    "",
                    "- Needs qits:admin, qits:admin-agent, qits:desk-admin, or qits:desk bound to its own project; "
                            + "qits:agent alone is refused (HTTP 403)."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The repository is archived (outcome archived) or was already archived (outcome "
                    + "unchanged).",
                    "1:The platform refused (for example a safety pre-check blocker such as active deployments, "
                            + "active CI runs, open release requests, live dependents, target name taken, or "
                            + "--purge on an already-archived repository, HTTP 409), or cannot be reached (HTTP "
                            + "502 or 503).",
                    HelpText.USAGE})
    public static class ArchiveCommand extends ArchiveAction {

        @CommandLine.Option(names = "--purge",
                description = "Also purge the repository's published packages from qits-artifacts (irreversible). "
                        + "Packages are kept by default.")
        boolean purge;

        @Override
        JsonNode call(ProjectsApi api, String repoId) throws CliFailure, InterruptedException {
            return api.githost().archiveRepository(repoId, purge);
        }
    }

    /**
     * {@link ArchiveCommand}'s mirror: strips {@code archived_}, renames any GitHub backup twin
     * back, and restores the repository in the catalog without modifying the project wrapper. See
     * {@link GithostApi#unarchiveRepository}.
     */
    @CommandLine.Command(name = "unarchive", mixinStandardHelpOptions = true,
            description = {"Take a repository out of the archive: strip the archived_ prefix, rename any GitHub "
                    + "backup twin back, and restore it in the catalog so it appears in default lists again.",
                    "Does not modify the project wrapper; re-add the submodule there if needed. Idempotent "
                            + "(outcome unchanged) when the repository is not archived.",
                    "POST /githost/api/repositories/{id}/unarchive."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits repositories --project qits unarchive --repository archived_qits-ci-service",
                    "",
                    "- Needs qits:admin, qits:admin-agent, qits:desk-admin, or qits:desk bound to its own project; "
                            + "qits:agent alone is refused (HTTP 403)."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The repository is active again (outcome unarchived) or was already active (outcome "
                    + "unchanged).",
                    "1:The platform refused (for example the restored name is invalid or already taken, HTTP "
                            + "409), or cannot be reached (HTTP 502).",
                    HelpText.USAGE})
    public static class UnarchiveCommand extends ArchiveAction {

        @Override
        JsonNode call(ProjectsApi api, String repoId) throws CliFailure, InterruptedException {
            return api.githost().unarchiveRepository(repoId);
        }
    }

    /**
     * Brings a repository that is gone from the git host back from its GitHub backup twin, straight
     * into the archive as {@code archived_<name>} (qits-4315). See {@link GithostApi#restoreRepository}.
     */
    @CommandLine.Command(name = "restore", mixinStandardHelpOptions = true,
            description = {"Bring back a repository that is gone from the platform's git host, from its GitHub "
                    + "backup twin, straight into the archive: the repository comes back as archived_<name>, "
                    + "archived in the catalog, and its twin is renamed to archived_<name>.",
                    "--name is the repository's original name, without archived_. Without --url the githost "
                            + "finds the twin by that name; --url names the twin when it lives elsewhere. Take "
                            + "it out of the archive afterwards with unarchive, if it is to live again.",
                    "A live repository with that name is refused (HTTP 409, still-present): archive that one "
                            + "instead. A name with no twin is refused (HTTP 404, no-twin). Restoring again "
                            + "answers the archived_<name> repository already there.",
                    "POST /githost/api/projects/{id}/repositories/restore."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits repositories --project qits restore --name qits-maintenance-service",
                    "  qits repositories --project qits restore --name qits-old-service "
                            + "--url https://github.com/example-org/qits-old-service.git --component qits-old "
                            + "--archetype service",
                    "",
                    "- Needs qits:admin, qits:admin-agent, qits:desk-admin or qits:desk; qits:agent alone is "
                            + "refused (HTTP 403)."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The repository is restored into the archive, or was already restored.",
                    "1:The platform refused (for example your roles, HTTP 403, no backup twin, HTTP 404 no-twin, "
                            + "a live repository with that name, HTTP 409 still-present, or a refused --url, "
                            + "HTTP 400), or cannot be reached.",
                    HelpText.USAGE})
    public static class RestoreCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        RepositoriesCommand parent;

        @CommandLine.Option(names = "--name", paramLabel = "<name>",
                description = "The repository's original name (required), without archived_.")
        String name;

        @CommandLine.Option(names = "--url", paramLabel = "<url>",
                description = "The backup twin's url. Default: the githost finds the twin by --name.")
        String url;

        @CommandLine.Option(names = "--component", paramLabel = "<component>",
                description = "The technical component the repository belongs to. Default: none.")
        String component;

        @CommandLine.Option(names = "--archetype", paramLabel = "<archetype>",
                description = "The kind of component it is: SERVICE, DAEMON, LIBRARY, FRONTEND, APP, CLI or "
                        + "IMAGE, any case. Default: none.")
        String archetype;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.options.output);
            String wantedProject = required(parent.project, NAME_THE_PROJECT);
            String wantedName = required(name, "Name the repository: --name <its original name>.");
            if (wantedName.startsWith("archived_")) {
                throw new CliFailure("Name the repository by its original name, without archived_: --name "
                        + SafeText.line(wantedName.substring("archived_".length())) + ".", CliFailure.USAGE);
            }
            ProjectsApi api = parent.api(context);
            JsonNode answer = api.githost().restoreRepository(text(api.project(wantedProject), "id"), wantedName,
                    url, component, archetype);
            if (json) {
                ProjectsApi.printJson(context.out(), answer);
                return 0;
            }
            JsonNode repository = answer.path("repository").isObject() ? answer.path("repository") : answer;
            context.out().println("Restored repository " + SafeText.line(text(repository, "name"))
                    + " into the archive.");
            List<List<String>> rows = new ArrayList<>(List.of(
                    List.of("archived", repository.path("archived").asBoolean() ? "yes" : "no"),
                    List.of("archetype", Table.cell(text(repository, "archetype"), 30)),
                    List.of("component", Table.cell(text(repository, "component"), 40))));
            String backupUrl = text(repository, "backupUrl");
            if (!backupUrl.isEmpty()) {
                rows.add(List.of("backup", Table.cell(backupUrl, 200)));
            }
            rows.add(List.of("id", Table.cell(text(repository, "id"), 64)));
            Table.print(context.out(), "  ", null, rows);
            return 0;
        }
    }

    /**
     * {@code qits repositories backup}: what a person does about a repository's backup twin, the
     * copy on the forge the project's backups push to. Only {@code reset} so far (qits-1885).
     */
    @CommandLine.Command(name = "backup", mixinStandardHelpOptions = true,
            subcommands = {RepositoriesCommand.BackupCommand.ResetCommand.class},
            description = {"A repository's backup twin, the copy on the forge the project's backups push to: reset "
                    + "makes the twin's main ours when it shares no history with ours (a forge's seed commit)."})
    public static class BackupCommand implements Runnable {

        @CommandLine.ParentCommand
        RepositoriesCommand parent;

        @CommandLine.Spec
        CommandLine.Model.CommandSpec spec;

        @Override
        public void run() {
            throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
        }

        /**
         * Makes the backup twin's main ours (qits-1885): the fix for a twin the forge seeded with a
         * commit of its own, which every ordinary backup push is refused on. The service probes the
         * twin and decides; this command only names the repository and the reason, and prints what
         * was decided. See {@link ProjectsApi#backupReset}.
         */
        @CommandLine.Command(name = "reset", mixinStandardHelpOptions = true,
                description = {"Reset a repository's backup twin whose main shares no history with ours, such "
                        + "as a forge's seed commit (a README the forge created): ordinary backups are refused "
                        + "on such a twin, and this makes its main ours.",
                        "The service probes the twin's main and decides. A twin with no main, at ours or behind "
                                + "ours is fast-forwarded, with no force (kind FAST_FORWARD). A twin whose main "
                                + "shares no commit with ours has its main replaced by ours (kind "
                                + "UNRELATED_RESET); only main is ever forced. A twin that is ahead of ours or "
                                + "diverged from a common base holds work the platform does not have: it is "
                                + "refused (HTTP 409, naming both shas) and nothing is pushed.",
                        "The reset is recorded with who decided it and --reason.",
                        "POST /githost/api/repositories/{id}/backup-reset."},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  qits repositories --project qits backup reset --repository qits-ci-service "
                        + "--reason \"The forge seeded the twin with a README commit.\"",
                        "  qits repositories backup reset --project qits --repository qits-ci-service "
                                + "--reason \"Seed commit\" -o json",
                        "",
                        "- Only a person (qits:admin, signed in as a person) or the project's own delivery desk "
                                + "may reset a twin: the decision is that the forge's copy of main may be "
                                + "discarded. Agents, CI and another project's desk are refused (HTTP 403).",
                        "- The table prints the repository, the kind, the twin's main before and after, who "
                                + "decided and the reason. -o json prints the service's answer."},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {"0:The twin's main is ours now: fast-forwarded, or reset from unrelated history.",
                        "1:The platform refused (for example your roles, HTTP 403, a repository it does not know, "
                                + "HTTP 404, or a twin that is ahead, diverged, moved meanwhile or missing, HTTP "
                                + "409), or cannot be reached.",
                        HelpText.USAGE})
        public static class ResetCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            BackupCommand backup;

            @Completes(RepositorySource.class)
            @CommandLine.Option(names = "--repository", paramLabel = "<repository>",
                    description = "The repository (required): its id or name.")
            String repository;

            @CommandLine.Option(names = "--reason", paramLabel = "<text>",
                    description = "Why the twin's main may be replaced (required). It is recorded with the "
                            + "reset.")
            String reason;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                RepositoriesCommand parent = backup.parent;
                boolean json = json(parent.options.output);
                String wantedProject = required(parent.project, NAME_THE_PROJECT);
                String wantedRepository = required(repository, "Name the repository: --repository <id or name>.");
                String why = required(reason, "Say why the twin's main may be replaced: --reason <text>.");
                ProjectsApi api = parent.api(context);
                JsonNode repo = api.repository(api.project(wantedProject), wantedRepository);
                JsonNode answer = api.githost().backupReset(text(repo, "id"), why);
                if (json) {
                    ProjectsApi.printJson(context.out(), answer);
                    return 0;
                }
                print(context, text(repo, "name").isEmpty() ? wantedRepository : text(repo, "name"), answer);
                return 0;
            }

            /** repository, kind, the twin's main before and after, who decided, and why. */
            private static void print(CliContext context, String name, JsonNode answer) {
                String before = text(answer, "twinShaBefore");
                Table.print(context.out(), "  ", null, List.of(
                        List.of("repository", Table.cell(name, 120)),
                        List.of("kind", Table.cell(text(answer, "kind"), 30)),
                        List.of("twin main", Table.cell((before.isEmpty() ? "(none)" : before) + " -> "
                                + text(answer, "pushedSha"), 100)),
                        List.of("decided by", Table.cell(text(answer, "decidedBy"), 120)),
                        List.of("reason", Table.cell(text(answer, "reason"), 200))));
            }
        }
    }
}
