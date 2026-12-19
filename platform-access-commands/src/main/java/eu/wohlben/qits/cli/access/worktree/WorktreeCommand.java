package eu.wohlben.qits.cli.access.worktree;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.workspaces.WorkspacesApi;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.projects.ProjectsApi;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits worktree} (qits-2982): an item's worktrees in a long-running agent's container, made,
 * found and removed by one command each, so an agent never writes the shell that does it (and never
 * waits on a permission prompt for that shell). Local git state only, plus the assignment {@code
 * take} makes, which is the same write as {@code qits work update}.
 * <p>
 * {@code LOCAL}: it works on the caller's own checkout, so the MCP service does not serve it. On
 * unless {@value #SWITCH} turns it off: the delivery desk's container sets it, for the desk and every
 * refinement room in it.
 */
@TuiCommand(interaction = Interaction.LOCAL)
@CommandLine.Command(name = "worktree", mixinStandardHelpOptions = true,
        subcommands = {WorktreeCommand.TakeCommand.class, WorktreeCommand.CreateCommand.class,
                WorktreeCommand.RemoveCommand.class, WorktreeCommand.FinishCommand.class,
                WorktreeCommand.ShowCommand.class, WorktreeCommand.DropArtifactCommand.class},
        description = {
                "An item's worktrees, for a project's long-running agent: take assigns the item to you and makes "
                        + "its worktrees, create and remove add or drop one, finish removes them all once the work "
                        + "is pushed, released and resolved, show prints them, and drop-artifact deletes a stale "
                        + "version from the item's own Maven repository.",
                "Each worktree is <checkout parent>/worktrees/<qualified id>/<repository> on ticket/<qualified id> "
                        + "(epic/<qualified id> for an epic), made through the clone it belongs to: the checkout for "
                        + "the wrapper, the submodule .gitmodules names for any other repository. The checkout's "
                        + "working tree is never written.",
                "Off when QITS_WORKTREE_COMMANDS is false, 0, off or no: then every command here refuses with "
                        + "exit 2. The delivery desk and its refinement rooms run with it off."},
        footerHeading = HelpText.EXAMPLES,
        footer = {
                "  qits worktree take qits-123",
                "  qits worktree create qits-123 --repo qits-ci-service",
                "  qits worktree show qits-123",
                "  qits worktree finish qits-123",
                "",
                "- The checkout is --checkout, else QITS_WORKTREE_CHECKOUT, else /workspace/<QITS_WORKTREE_WRAPPER> "
                        + "(falling back to QITS_AGENTS_DAEMON_WRAPPER).",
                "- qits work update and qits work status never touch a worktree: these commands are the only ones "
                        + "that do."})
public class WorktreeCommand implements Runnable {

    /** The variable that turns the group off. */
    public static final String SWITCH = "QITS_WORKTREE_COMMANDS";
    private static final Set<String> OFF = Set.of("false", "0", "off", "no");

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    /** Refuses, before anything is read or written, where {@value #SWITCH} turns the group off. */
    static void refuseWhenOff(Map<String, String> env) throws CliFailure {
        String value = env.get(SWITCH);
        if (value != null && OFF.contains(value.strip().toLowerCase(Locale.ROOT))) {
            throw new CliFailure("qits worktree is turned off here: " + SWITCH + "=" + SafeText.line(value.strip())
                    + ". This container works items in per-ticket workspaces (the delivery desk, a refinement "
                    + "room); nothing was read or changed.", CliFailure.USAGE);
        }
    }

    /** What every command here shares: the off switch, the checkout and the step lines. */
    abstract static class Leaf extends PlatformCommand {

        @CommandLine.Option(names = "--checkout", paramLabel = "<dir>",
                description = "The wrapper clone the worktrees are made from. Default: QITS_WORKTREE_CHECKOUT, "
                        + "else /workspace/<QITS_WORKTREE_WRAPPER> (falling back to QITS_AGENTS_DAEMON_WRAPPER).")
        String checkout;

        private int failed;

        @Override
        protected final int execute(CliContext context) throws CliFailure, InterruptedException {
            refuseWhenOff(context.env());
            Layout layout = Layout.of(checkout, context.env());
            int exit = run(context, layout, new Worktrees(layout, context.env()));
            if (failed > 0) {
                context.err().println(failed == 1 ? "One step failed; every other step was still done."
                        : failed + " steps failed; every other step was still done.");
                return Math.max(exit, CliFailure.FAILED);
            }
            return exit;
        }

        abstract int run(CliContext context, Layout layout, Worktrees worktrees) throws CliFailure, InterruptedException;

        /** One step's line: a word for what the step is about, then what happened. */
        static void step(CliContext context, String what, String line) {
            context.out().printf("%-9s %s%n", what, line);
        }

        /** One worktree's step: made, found, removed, or the reason it was not. */
        void worktreeStep(CliContext context, String repository, Path path, Step step) throws InterruptedException {
            try {
                step(context, "worktree", repository + "  " + path + "  " + step.run());
            } catch (CliFailure failure) {
                failed++;
                step(context, "worktree", repository + "  " + path + "  failed: " + failure.getMessage());
            }
        }

        /** Counts a failed step that printed its own line. */
        void failedStep() {
            failed++;
        }

        static ProjectsApi projects(CliContext context) throws CliFailure, InterruptedException {
            return ProjectsApi.connect(context, null);
        }
    }

    @FunctionalInterface
    interface Step {
        String run() throws CliFailure, InterruptedException;
    }

    /** The wrapper first, then the named repositories, each once. */
    static List<String> withWrapper(Layout layout, Set<String> named) {
        Set<String> all = new LinkedHashSet<>();
        all.add(layout.wrapper);
        all.addAll(named);
        return new ArrayList<>(all);
    }

    static List<String> names(List<String> repos) throws CliFailure {
        List<String> names = new ArrayList<>();
        for (String repo : repos == null ? List.<String>of() : repos) {
            names.add(Layout.repositoryName(repo));
        }
        return names;
    }

    // --- take ---

    @CommandLine.Command(name = "take", mixinStandardHelpOptions = true,
            description = {
                    "Take an item: assign it to you (the same write as qits work update with {\"assignee\": <your "
                            + "name>}), then make its worktrees and its own Maven repository.",
                    "The worktrees are the wrapper's, plus one for each repository the item names: its repository "
                            + "field, every repository its branch is already delivered in (a release request), and "
                            + "each --repo. A worktree that is already there on the item's branch is reused, so "
                            + "taking an item twice is harmless.",
                    "stdout has one line per step: the assignment, each worktree with its path, and the Maven flags "
                            + "the item's builds take. A worktree that cannot be made is named with the reason and "
                            + "the others are still made."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  qits worktree take qits-123",
                    "  qits worktree take qits-123 --repo qits-ci-service --repo qits-ci-frontend",
                    "",
                    "- Your name is what GET /workspaces/api/agents/me answers, so take is for a project's long-running agent.",
                    "- An item somebody else holds is refused before anything is made.",
                    "- A new branch starts at origin/main, fetched first; a branch that is on origin already is "
                            + "tracked, and a local one is checked out as it is."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The item is yours and every worktree is there.",
                    "1:The platform refused or cannot be reached, somebody else holds the item, or a worktree could "
                            + "not be made (every other one was still made).",
                    "2:Used wrongly (an item that is not a ticket or an epic, a caller GET /workspaces/api/agents/me "
                            + "does not know, no checkout), or turned off by QITS_WORKTREE_COMMANDS."})
    public static class TakeCommand extends Leaf {

        @CommandLine.Parameters(index = "0", paramLabel = "<item>", description = "The item: its qualified id, like qits-123.")
        String item;

        @CommandLine.Option(names = "--repo", paramLabel = "<repository>",
                description = "Another repository to make a worktree of, by name. Repeatable.")
        List<String> repos;

        @Override
        int run(CliContext context, Layout layout, Worktrees worktrees) throws CliFailure, InterruptedException {
            List<String> extra = names(repos);
            ProjectsApi api = projects(context);
            Platform.Item it = Platform.item(api, item);
            String me = me(context);
            if (!it.assignee().isBlank() && !it.assignee().equals(me)) {
                throw new CliFailure(it.qid() + " is assigned to " + SafeText.line(it.assignee()) + ", not to "
                        + SafeText.line(me) + ": leave it to them; nothing was changed.", CliFailure.FAILED);
            }
            if (it.assignee().equals(me)) {
                step(context, "assignee", it.qid() + " is already assigned to " + SafeText.line(me));
            } else {
                ObjectNode patch = JsonNodeFactory.instance.objectNode().put("assignee", me);
                JsonNode after = api.patchWork(it.id().isBlank() ? it.qid() : it.id(), patch);
                String now = text(after, "assignee");
                if (!now.isBlank() && !now.equals(me)) {
                    throw new CliFailure(it.qid() + " went to " + SafeText.line(now) + " first; nothing was made.",
                            CliFailure.FAILED);
                }
                step(context, "assignee", it.qid() + " is now assigned to " + SafeText.line(me));
            }
            return makeAll(context, layout, worktrees, api, it, extra, this);
        }

        private static String me(CliContext context) throws CliFailure, InterruptedException {
            WorkspacesApi.Me me;
            try {
                me = WorkspacesApi.connect(context, null).me();
            } catch (CliFailure refused) {
                if (refused.status() == 404) {
                    throw new CliFailure("take assigns the item to a project's long-running agent, and GET "
                            + "/workspaces/api/agents/me does not know this caller. `qits worktree create` makes the "
                            + "worktrees without the assignment.", CliFailure.USAGE);
                }
                throw refused;
            }
            String name = me.name();
            if (name.isBlank()) {
                throw new CliFailure("GET /workspaces/api/agents/me answered without the agent's name.", CliFailure.FAILED);
            }
            return name;
        }
    }

    /** The wrapper's and every named repository's worktree, then the item's Maven repository. */
    static int makeAll(CliContext context, Layout layout, Worktrees worktrees, ProjectsApi api, Platform.Item it,
                       List<String> extra, Leaf leaf) throws CliFailure, InterruptedException {
        Platform platform = new Platform(api, it.projectId());
        for (String repository : withWrapper(layout, platform.named(it, extra))) {
            leaf.worktreeStep(context, repository, layout.worktree(it.qid(), repository),
                    () -> worktrees.create(it.qid(), repository, it.branch()));
        }
        try {
            Leaf.step(context, "maven", worktrees.setUpMaven(it.qid()));
        } catch (CliFailure failure) {
            leaf.failedStep();
            Leaf.step(context, "maven", "failed: " + failure.getMessage());
        }
        return 0;
    }

    // --- create ---

    @CommandLine.Command(name = "create", mixinStandardHelpOptions = true,
            description = {
                    "Make an item's worktrees without taking it: the same worktrees and Maven repository as take, "
                            + "for an item you hold already or a repository it needs later. With --repo, only those "
                            + "repositories (and the wrapper's, when it is not there yet).",
                    "stdout has one line per worktree and one for the Maven flags."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  qits worktree create qits-123",
                    "  qits worktree create qits-123 --repo qits-projects-service"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:Every worktree is there.",
                    "1:The platform refused or cannot be reached, or a worktree could not be made (every other one "
                            + "was still made).",
                    "2:Used wrongly (an item that is not a ticket or an epic, no checkout), or turned off by "
                            + "QITS_WORKTREE_COMMANDS."})
    public static class CreateCommand extends Leaf {

        @CommandLine.Parameters(index = "0", paramLabel = "<item>", description = "The item: its qualified id, like qits-123.")
        String item;

        @CommandLine.Option(names = "--repo", paramLabel = "<repository>",
                description = "Only this repository (and the wrapper), by name. Repeatable.")
        List<String> repos;

        @Override
        int run(CliContext context, Layout layout, Worktrees worktrees) throws CliFailure, InterruptedException {
            List<String> only = names(repos);
            ProjectsApi api = projects(context);
            Platform.Item it = Platform.item(api, item);
            if (only.isEmpty()) {
                return makeAll(context, layout, worktrees, api, it, List.of(), this);
            }
            for (String repository : withWrapper(layout, new LinkedHashSet<>(only))) {
                worktreeStep(context, repository, layout.worktree(it.qid(), repository),
                        () -> worktrees.create(it.qid(), repository, it.branch()));
            }
            step(context, "maven", worktrees.setUpMaven(it.qid()));
            return 0;
        }
    }

    // --- remove ---

    @CommandLine.Command(name = "remove", mixinStandardHelpOptions = true,
            description = {
                    "Remove an item's worktrees, each through the clone that made it (git worktree remove), which "
                            + "refuses one with changes. With --repo, only those; without, every worktree the item "
                            + "has. The branches stay, and so does the item's Maven repository.",
                    "Local only: it asks the platform nothing. finish is the one that checks pushes and releases."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  qits worktree remove qits-123 --repo qits-ci-service",
                    "  qits worktree remove qits-123"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:Every named worktree is gone.",
                    "1:A worktree could not be removed (git refused it, for example over changes); every other one "
                            + "was still removed.",
                    "2:Used wrongly (an item that is not a qualified id, no checkout), or turned off by "
                            + "QITS_WORKTREE_COMMANDS."})
    public static class RemoveCommand extends Leaf {

        @CommandLine.Parameters(index = "0", paramLabel = "<item>", description = "The item: its qualified id, like qits-123.")
        String item;

        @CommandLine.Option(names = "--repo", paramLabel = "<repository>",
                description = "Only this repository's worktree, by name. Repeatable.")
        List<String> repos;

        @Override
        int run(CliContext context, Layout layout, Worktrees worktrees) throws CliFailure, InterruptedException {
            String qid = Layout.qualifiedId(item);
            List<String> named = names(repos);
            List<String> targets = named.isEmpty() ? layout.existing(qid) : named;
            if (targets.isEmpty()) {
                step(context, "worktree", "none for " + qid + " under " + layout.root);
                return 0;
            }
            for (String repository : targets) {
                worktreeStep(context, repository, layout.worktree(qid, repository),
                        () -> worktrees.remove(qid, repository));
            }
            return 0;
        }
    }

    // --- finish ---

    @CommandLine.Command(name = "finish", mixinStandardHelpOptions = true,
            description = {
                    "Finish an item: remove every worktree it has and its Maven repository, once nothing would be "
                            + "lost and the work is done.",
                    "It refuses, removing nothing, while a worktree has uncommitted changes or untracked files, "
                            + "while a worktree has commits the platform does not hold (on the branch, or in the "
                            + "release request that carried it once the release deleted the branch), while the "
                            + "item is not VERIFIED, DONE or DROPPED, or while a repository its branch is delivered in "
                            + "is not LIVE. A DROPPED item skips the delivery check, never the other two.",
                    "Each repository is judged by the branch's latest delivery there. One whose latest request "
                            + "was withdrawn or moved the branch on counts as done when nothing of the branch is "
                            + "off that repository's main: the worktree has no commit main lacks, and the branch "
                            + "on the git host is gone or holds none (its work went out another way).",
                    "stdout has one line per worktree removed; a refusal names every reason on stderr."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  qits worktree finish qits-123",
                    "",
                    "- What is pushed is asked of the platform (GET /githost/api/repositories/{id}/commits), never "
                            + "of the worktree's remote-tracking refs, which may lag the git host.",
                    "- There is no --force: commit, wait for the push, or drop the item."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:Every worktree is gone, or the item had none.",
                    "1:Refused (the reasons are named, nothing was removed), the platform refused or cannot be "
                            + "reached, or a worktree could not be removed.",
                    "2:Used wrongly (an item that is not a ticket or an epic, no checkout), or turned off by "
                            + "QITS_WORKTREE_COMMANDS."})
    public static class FinishCommand extends Leaf {

        @CommandLine.Parameters(index = "0", paramLabel = "<item>", description = "The item: its qualified id, like qits-123.")
        String item;

        @Override
        int run(CliContext context, Layout layout, Worktrees worktrees) throws CliFailure, InterruptedException {
            ProjectsApi api = projects(context);
            Platform.Item it = Platform.item(api, item);
            String branch = it.branch();
            List<String> existing = layout.existing(it.qid());
            Platform platform = new Platform(api, it.projectId());
            List<String> reasons = new ArrayList<>();
            boolean dropped = it.status().equals("DROPPED");
            if (!Platform.RESOLVED.contains(it.status())) {
                reasons.add(it.qid() + " is " + SafeText.line(it.status()) + ", not VERIFIED, DONE or DROPPED");
            }
            // One delivery per repository, the latest: a later LIVE outranks an earlier WITHDRAWN.
            Map<String, JsonNode> deliveries = Platform.latest(platform.deliveries(branch));
            // Withdrawn or moved on: done only if nothing of the branch is off main (checked below).
            Map<String, JsonNode> left = new LinkedHashMap<>();
            for (JsonNode delivery : deliveries.values()) {
                String step = text(delivery, "step");
                if (dropped || step.equals("LIVE")) {
                    continue;
                }
                if (Platform.LEFT.contains(step)) {
                    left.put(text(delivery, "repository"), delivery);
                } else {
                    reasons.add(notLive(branch, delivery));
                }
            }
            for (String repository : existing) {
                Path path = layout.worktree(it.qid(), repository);
                if (worktrees.branchOf(path) == null) {
                    reasons.add(repository + ": " + path + " is not a worktree");
                    continue;
                }
                List<String> changes = worktrees.changes(path);
                if (!changes.isEmpty()) {
                    reasons.add(repository + ": uncommitted changes or untracked files: " + summary(changes));
                }
                List<String> local = worktrees.localCommits(path);
                if (local.isEmpty()) {
                    continue;
                }
                JsonNode gone = left.remove(repository);
                if (gone != null) {
                    reasons.add(notLive(branch, gone) + ", and the worktree has " + local.size()
                            + " commit(s) main lacks: " + summary(abbreviated(local)));
                    continue;
                }
                String repoId = platform.repositoryId(repository);
                if (repoId == null) {
                    reasons.add(repository + ": the project has no repository by that name, so its " + local.size()
                            + " commit(s) cannot be checked against the platform");
                    continue;
                }
                JsonNode delivery = deliveries.get(repository);
                Set<String> held = platform.held(repoId, branch, delivery);
                if (!held.contains(worktrees.head(path))) {
                    List<String> missing = abbreviated(local.stream().filter(c -> !held.contains(c)).toList());
                    reasons.add(repository + ": " + missing.size() + " commit(s) the platform does not hold on "
                            + branch + ": " + summary(missing));
                } else if (!dropped && delivery == null) {
                    reasons.add(repository + ": " + branch + " carries commits and was never released (no release "
                            + "request knows it)");
                }
            }
            for (JsonNode delivery : left.values()) {
                String repoId = text(delivery, "repoId");
                if (repoId.isBlank()) {
                    repoId = platform.repositoryId(text(delivery, "repository"));
                }
                if (repoId == null) {
                    reasons.add(notLive(branch, delivery) + ", and the project has no repository by that name to "
                            + "check the branch against");
                    continue;
                }
                List<String> unmerged = platform.unmerged(repoId, branch);
                if (!unmerged.isEmpty()) {
                    reasons.add(notLive(branch, delivery) + ", and the branch still holds " + unmerged.size()
                            + " commit(s) main lacks: " + summary(abbreviated(unmerged)));
                }
            }
            if (!reasons.isEmpty()) {
                context.err().println("Not finished, nothing was removed:");
                reasons.forEach(reason -> context.err().println("- " + reason));
                return CliFailure.FAILED;
            }
            if (existing.isEmpty()) {
                step(context, "worktree", "none for " + it.qid() + " under " + layout.root);
            }
            for (String repository : existing) {
                worktreeStep(context, repository, layout.worktree(it.qid(), repository),
                        () -> worktrees.remove(it.qid(), repository));
            }
            Path maven = layout.maven(it.qid()).getParent();
            boolean hadMaven = Files.isDirectory(maven);
            try {
                worktrees.dropItemDirectory(it.qid());
                if (hadMaven) {
                    step(context, "maven", "removed " + maven);
                }
            } catch (CliFailure failure) {
                failedStep();
                step(context, "maven", "failed: " + failure.getMessage());
            }
            return 0;
        }

        private static String notLive(String branch, JsonNode delivery) {
            return branch + " is " + SafeText.line(text(delivery, "step")) + " in "
                    + SafeText.line(text(delivery, "repository")) + " ("
                    + SafeText.line(text(delivery, "qualifiedId")) + "), not LIVE";
        }

        private static List<String> abbreviated(List<String> commits) {
            return commits.stream().map(c -> c.substring(0, Math.min(8, c.length()))).toList();
        }

        private static String summary(List<String> items) {
            int named = Math.min(3, items.size());
            String shown = String.join(", ", items.subList(0, named));
            return items.size() > named ? shown + " and " + (items.size() - named) + " more" : shown;
        }
    }

    // --- show ---

    @CommandLine.Command(name = "show", mixinStandardHelpOptions = true,
            description = {
                    "Print an item's worktrees, one line each with its path, its branch and its commit, and the "
                            + "Maven flags its builds take. Local only: it asks the platform nothing."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits worktree show qits-123"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE,
                    "2:Used wrongly (an item that is not a qualified id, no checkout), or turned off by "
                            + "QITS_WORKTREE_COMMANDS."})
    public static class ShowCommand extends Leaf {

        @CommandLine.Parameters(index = "0", paramLabel = "<item>", description = "The item: its qualified id, like qits-123.")
        String item;

        @Override
        int run(CliContext context, Layout layout, Worktrees worktrees) throws CliFailure, InterruptedException {
            String qid = Layout.qualifiedId(item);
            List<String> existing = layout.existing(qid);
            if (existing.isEmpty()) {
                step(context, "worktree", "none for " + qid + " under " + layout.root);
            }
            for (String repository : existing) {
                Path path = layout.worktree(qid, repository);
                String branch = worktrees.branchOf(path);
                String head = branch == null ? null : worktrees.head(path);
                step(context, "worktree", repository + "  " + path + "  "
                        + (branch == null ? "not a worktree" : SafeText.line(branch)
                        + (head == null ? "" : " at " + head.substring(0, Math.min(8, head.length())))));
            }
            if (Files.isDirectory(layout.maven(qid))) {
                step(context, "maven", worktrees.mavenFlags(qid));
            }
            return 0;
        }
    }

    // --- drop-artifact ---

    @CommandLine.Command(name = "drop-artifact", mixinStandardHelpOptions = true,
            description = {
                    "Delete a stale artifact from an item's own Maven repository: one version, or every version of "
                            + "it when the coordinate names none, so the next build resolves it again. The shared "
                            + "Maven repository is never touched."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  qits worktree drop-artifact qits-123 eu.wohlben.qits:qits-agents-contract:2026.1130.222625",
                    "  qits worktree drop-artifact qits-123 eu.wohlben.qits:qits-agents-contract"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:Deleted, or it was not there.",
                    "1:It could not be deleted.",
                    "2:Used wrongly (an item that is not a qualified id, a coordinate that is not "
                            + "<groupId>:<artifactId>[:<version>]), or turned off by QITS_WORKTREE_COMMANDS."})
    public static class DropArtifactCommand extends Leaf {

        @CommandLine.Parameters(index = "0", paramLabel = "<item>", description = "The item: its qualified id, like qits-123.")
        String item;

        @CommandLine.Parameters(index = "1", paramLabel = "<coordinate>",
                description = "<groupId>:<artifactId>[:<version>], as Maven names it.")
        String coordinate;

        @Override
        int run(CliContext context, Layout layout, Worktrees worktrees) throws CliFailure, InterruptedException {
            String qid = Layout.qualifiedId(item);
            Path dropped = worktrees.drop(qid, coordinate);
            step(context, "maven", dropped == null
                    ? "nothing to drop: " + SafeText.line(coordinate.strip()) + " is not in " + layout.maven(qid)
                    : "dropped " + dropped);
            return 0;
        }
    }
}
