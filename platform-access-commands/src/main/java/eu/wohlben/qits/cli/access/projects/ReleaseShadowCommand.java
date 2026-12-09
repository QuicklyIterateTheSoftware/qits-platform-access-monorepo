package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.PrintStream;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.regex.Pattern;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits release-request shadow} (qits-3548, epic qits-3367): the reads of qits-release, the release
 * service that runs every release request of the Java flow again on a standing checkout of its own while
 * its toggle is off (the shadow run, qits-3380). {@code list} and {@code summary} are the comparison, per
 * request and in sum; {@code show} is one of its requests with the volume, the target, the worktrees, the
 * steps and the verdict; {@code step-log} is one page of a step's log. The same four doors the landing
 * app's shadow pages call, so qits-ci's pact parity between the two holds.
 */
@CommandLine.Command(name = "shadow", mixinStandardHelpOptions = true,
        subcommands = {ReleaseShadowCommand.ListCommand.class, ReleaseShadowCommand.SummaryCommand.class,
                ReleaseShadowCommand.ShowCommand.class, ReleaseShadowCommand.StepLogCommand.class},
        description = {"The shadow run of qits-release, the new release service (epic qits-3367): it opens a "
                + "request of its own for every release request of this flow, builds the same fold on a standing "
                + "checkout, and stops before the tag. list compares each pair (the verdict of each side and the "
                + "seconds to it), summary sums them, show is one qits-release request with its volume, target, "
                + "worktrees, steps and verdict, and step-log is a page of one step's log.",
                "A qits-release request is named <short slug>-rr-<n> (csa-rr-1); list shows it beside this flow's "
                        + "request. show and step-log take either name, or the qits-release request's uuid."},
        footerHeading = "%nNotes:%n",
        footer = {"- Nothing here changes anything: the shadow run never tags, publishes, deploys or merges.",
                "- list and summary take no --project; list --repository and show and step-log need --project "
                        + "and --repository, which may come before or after the command."})
public class ReleaseShadowCommand implements Runnable {

    /** A whole uuid: show and step-log then skip the lookup in the pairs. */
    private static final Pattern UUID = Pattern.compile(
            "(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}");

    /** The most pairs the service answers. */
    static final int ALL_PAIRS = 1000;

    @CommandLine.ParentCommand
    ReleaseRequestCommand parent;

    @CommandLine.Option(names = "--release-url", paramLabel = "<url>", scope = CommandLine.ScopeType.INHERIT,
            description = "The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the "
                    + "session's idp address with `idp` swapped for `release`.")
    String releaseUrl;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    ReleaseApi api(CliContext context) throws CliFailure, InterruptedException {
        return new ReleaseApi(new PlatformClient(context.credential()),
                PlatformUrls.release(releaseUrl, context.env(), context.idpUrl()));
    }

    String output() {
        return parent.options.output;
    }

    /** The repository's id and name, through the same lookup as every other release-request command. */
    ReleaseRequestCommand.Target target(CliContext context) throws CliFailure, InterruptedException {
        return parent.target(context);
    }

    /**
     * The qits-release request {@code ref} names in the repository: its uuid as it is, else the pair whose
     * qits-release or Java request has that name (any case), or whose qits-release uuid starts with it,
     * among the repository's pairs as `list` reads them (the newest 100). An older request takes its uuid.
     */
    static String requestId(ReleaseApi api, ReleaseRequestCommand.Target target, String ref)
            throws CliFailure, InterruptedException {
        String given = ref.strip();
        if (UUID.matcher(given).matches()) {
            return given;
        }
        JsonNode pairs = api.shadowPairs(target.repoId(), null).path("pairs");
        String start = given.toLowerCase(Locale.ROOT);
        List<JsonNode> matches = new ArrayList<>();
        for (JsonNode pair : pairs) {
            JsonNode release = pair.path("release");
            if (given.equalsIgnoreCase(text(release, "qualifiedId")) || given.equalsIgnoreCase(text(pair.path("java"), "qualifiedId"))) {
                matches = List.of(pair);
                break;
            }
            if (!text(release, "id").isEmpty() && text(release, "id").toLowerCase(Locale.ROOT).startsWith(start)) {
                matches.add(pair);
            }
        }
        if (matches.isEmpty()) {
            throw new CliFailure("The shadow run has no request '" + given + "' of " + target.repoName() + ". Give the "
                    + "qits-release request's name (<short slug>-rr-<n>), the name of the request it mirrors, or its "
                    + "uuid; a name finds only the newest 100. `qits release-request shadow list --project <project> --repository " + target.repoName()
                    + "` shows them.", CliFailure.USAGE);
        }
        if (matches.size() > 1) {
            throw new CliFailure("'" + given + "' is the start of more than one qits-release request of "
                    + target.repoName() + ". Give its name or more of the uuid.", CliFailure.USAGE);
        }
        JsonNode pair = matches.getFirst();
        String id = text(pair.path("release"), "id");
        if (id.isEmpty()) {
            String detail = text(pair, "detail");
            throw new CliFailure("The shadow run did not mirror " + text(pair.path("java"), "qualifiedId")
                    + (detail.isEmpty() ? "." : ": " + SafeText.line(detail)), CliFailure.FAILED);
        }
        return id;
    }

    /** One side's verdict cell: GREEN, RED, or a dash while it has none. */
    private static String verdict(JsonNode side) {
        return Table.cell(text(side, "verdict"), 8);
    }

    /** Seconds to the verdict, whole; a dash while there is none. */
    static String seconds(JsonNode value) {
        if (value == null || value.isNull() || !value.isNumber()) {
            return "-";
        }
        return Math.round(value.asDouble()) + "s";
    }

    /**
     * The pairs: the repository, the Java request and its verdict and time, the qits-release request with
     * its build state, verdict and time, whether the verdicts agree, and why a mirror is not whole.
     */
    static void printPairs(PrintStream out, JsonNode pairs) {
        List<List<String>> rows = new ArrayList<>();
        pairs.forEach(p -> {
            JsonNode java = p.path("java");
            JsonNode release = p.path("release");
            JsonNode same = p.path("same");
            rows.add(List.of(
                    Table.cell(text(p, "repoName").isEmpty() ? text(p, "repoId") : text(p, "repoName"), 40),
                    Table.cell(text(java, "qualifiedId"), 40),
                    verdict(java),
                    seconds(java.get("secondsToVerdict")),
                    Table.cell(text(release, "qualifiedId"), 24),
                    Table.cell(text(release, "state"), 12),
                    Table.cell(text(release, "buildState"), 10),
                    verdict(release),
                    seconds(release.get("secondsToVerdict")),
                    same == null || same.isNull() ? "-" : same.asBoolean() ? "yes" : "NO",
                    Table.time(text(p, "openedAt")),
                    Table.cell(text(p, "detail"), 80)));
        });
        Table.print(out, "", List.of("REPOSITORY", "REQUEST", "VERDICT", "TIME", "QITS-RELEASE", "STATE", "BUILD",
                "VERDICT", "TIME", "SAME", "OPENED", "DETAIL"), rows);
    }

    /** The sum: the counts, then each side's median and mean seconds to verdict. */
    static void printSummary(PrintStream out, JsonNode summary) {
        field(out, "pairs", text(summary, "pairs"));
        field(out, "bothVerdicts", text(summary, "bothVerdicts"));
        field(out, "sameVerdict", text(summary, "sameVerdict"));
        field(out, "differentVerdict", text(summary, "differentVerdict"));
        field(out, "releaseFirst", text(summary, "releaseFirst"));
        out.println();
        Table.print(out, "", List.of("FLOW", "MEDIAN", "MEAN"), List.of(
                times("java", summary.path("java")),
                times("qits-release", summary.path("release"))));
    }

    private static List<String> times(String flow, JsonNode times) {
        return List.of(flow, seconds(times.get("medianSecondsToVerdict")), seconds(times.get("meanSecondsToVerdict")));
    }

    /**
     * One qits-release request: its fields, its build verdict and newest release, its quality gates, then
     * its standing checkout: the volume and the target it is held on, the worktrees, and every step run,
     * newest first.
     */
    static void printRequest(PrintStream out, JsonNode answer) {
        JsonNode request = answer.path("request");
        JsonNode checkout = answer.path("checkout");
        field(out, "request", ReleaseRequestRefs.name(request));
        field(out, "id", text(request, "id"));
        field(out, "state", text(request, "state"));
        field(out, "detail", text(request, "detail"));
        field(out, "fold", text(request, "mergedSha"));
        JsonNode verdict = request.path("buildVerdict");
        if (verdict.isObject()) {
            String reason = text(verdict, "reason");
            field(out, "verdict", text(verdict, "state") + " on " + text(verdict, "sha")
                    + (reason.isEmpty() ? "" : " (" + reason + ")") + ", " + Table.time(text(verdict, "updatedAt")));
        } else {
            field(out, "verdict", "- (none yet)");
        }
        JsonNode release = request.path("release");
        if (release.isObject()) {
            field(out, "release", text(release, "stage") + " " + text(release, "version") + " (" + text(release, "mode")
                    + ")");
        }
        field(out, "created", Table.time(text(request, "createdAt")));
        field(out, "updated", Table.time(text(request, "updatedAt")));
        JsonNode gates = request.path("qualityGates");
        if (gates.isArray() && !gates.isEmpty()) {
            out.println();
            List<List<String>> rows = new ArrayList<>();
            gates.forEach(g -> rows.add(List.of(Table.cell(text(g, "kind"), 24), Table.cell(text(g, "label"), 40),
                    Table.cell(text(g, "state"), 12), Table.cell(text(g, "detail"), 100))));
            Table.print(out, "", List.of("GATE", "LABEL", "STATE", "DETAIL"), rows);
        }
        out.println();
        JsonNode volume = checkout.path("volume");
        if (volume.isObject()) {
            field(out, "volume", text(volume, "workKey") + " " + text(volume, "state"));
            field(out, "target", text(volume, "targetId").isEmpty() ? "- (not placed yet)" : text(volume, "targetId"));
            field(out, "synced", text(volume, "syncedSha"));
            field(out, "attempts", text(volume, "attempts"));
            field(out, "volumeDetail", text(volume, "detail"));
        } else {
            field(out, "volume", "- (none yet)");
        }
        JsonNode worktrees = checkout.path("worktrees");
        if (worktrees.isArray() && !worktrees.isEmpty()) {
            out.println();
            List<List<String>> rows = new ArrayList<>();
            worktrees.forEach(w -> rows.add(List.of(text(w, "id"), Table.cell(text(w, "kind"), 10),
                    Table.cell(text(w, "name"), 40), Table.cell(text(w, "branch"), 48), text(w, "generation"),
                    Table.cell(text(w, "sha"), 12), Table.cell(text(w, "state"), 12),
                    Table.cell(text(w, "detail"), 80))));
            Table.print(out, "", List.of("WORKTREE", "KIND", "NAME", "BRANCH", "MOVE", "SHA", "STATE", "DETAIL"), rows);
        }
        JsonNode steps = checkout.path("steps");
        if (steps.isArray() && !steps.isEmpty()) {
            out.println();
            List<List<String>> rows = new ArrayList<>();
            steps.forEach(s -> rows.add(List.of(text(s, "id"), text(s, "worktreeId"), text(s, "generation"),
                    Table.cell(text(s, "phase"), 14), Table.cell(text(s, "step"), 40), Table.cell(text(s, "state"), 10),
                    memory(s), Table.cell(text(s, "targetId"), 36), Table.cell(exit(s), 12),
                    Table.time(text(s, "startedAt")), Table.time(text(s, "finishedAt")),
                    Table.cell(text(s, "detail"), 80))));
            Table.print(out, "", List.of("STEP", "WORKTREE", "MOVE", "PHASE", "NAME", "STATE", "MEMORY", "TARGET",
                    "EXIT", "STARTED", "FINISHED", "DETAIL"), rows);
        }
    }

    /** The release memory a step leases, in MB; a dash before it asks for its lease. */
    private static String memory(JsonNode step) {
        String mb = text(step, "memoryMb");
        return mb.isEmpty() ? "-" : mb + " MB";
    }

    /** The exit code, with {@code OOM} when the kernel stopped the step. */
    private static String exit(JsonNode step) {
        String code = text(step, "exitCode");
        return step.path("oomKilled").asBoolean(false) ? code + " OOM" : code;
    }

    private static void field(PrintStream out, String name, String value) {
        if (value != null && !value.isEmpty()) {
            out.printf("%-14s %s%n", name, SafeText.line(value));
        }
    }

    @CommandLine.Command(name = "list", mixinStandardHelpOptions = true,
            description = {"List the shadow run's pairs, newest first: each release request of this flow beside the "
                    + "qits-release request that mirrors it, the verdict of each side on its fold (GREEN or RED) "
                    + "and the seconds from the fold to it, qits-release's build state (WAITING, RUNNING, GREEN, "
                    + "RED, BLOCKED or SUPERSEDED), and SAME: yes when both verdicts agree, NO when they differ, "
                    + "a dash while either is missing. DETAIL says why a mirror is not whole.",
                    "Without --repository it lists the whole run's pairs; with it, that repository's (and "
                            + "--project is needed to find it)."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits release-request shadow list",
                    "  qits release-request shadow list --limit 20 -o json",
                    "  qits release-request --project qits --repository qits-ci-service shadow list"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(effect = Effect.READ)
    public static class ListCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ReleaseShadowCommand parent;

        @CommandLine.Option(names = "--limit", paramLabel = "<n>",
                description = "At most this many pairs, from 1 to 1000. Default: the service's, 100.")
        Integer limit;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.output());
            if (limit != null && (limit < 1 || limit > ALL_PAIRS)) {
                throw new CliFailure("--limit is a whole number from 1 to " + ALL_PAIRS + ".", CliFailure.USAGE);
            }
            String repository = parent.parent.repository;
            String repoId = null;
            String scope = "the shadow run";
            if (repository != null && !repository.isBlank()) {
                ReleaseRequestCommand.Target target = parent.target(context);
                repoId = target.repoId();
                scope = target.repoName();
            }
            JsonNode answer = parent.api(context).shadowPairs(repoId, limit);
            if (json) {
                SafeJson.print(context.out(), answer);
                return 0;
            }
            JsonNode pairs = answer.path("pairs");
            if (!pairs.isArray() || pairs.isEmpty()) {
                context.out().println("No mirrored release request in " + scope + " yet.");
                return 0;
            }
            printPairs(context.out(), pairs);
            return 0;
        }
    }

    @CommandLine.Command(name = "summary", mixinStandardHelpOptions = true,
            description = {"The shadow run in sum, over every pair: how many pairs there are, how many have both "
                    + "verdicts, how many of those agree and differ, how many qits-release decided first, and the "
                    + "median and mean seconds to verdict of each flow."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits release-request shadow summary",
                    "  qits release-request shadow summary -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(effect = Effect.READ)
    public static class SummaryCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ReleaseShadowCommand parent;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.output());
            JsonNode summary = parent.api(context).shadowSummary();
            if (json) {
                SafeJson.print(context.out(), summary);
                return 0;
            }
            printSummary(context.out(), summary);
            return 0;
        }
    }

    @CommandLine.Command(name = "show", mixinStandardHelpOptions = true,
            description = {"Show one qits-release request: its state, the fold it is on and the build verdict of "
                    + "that fold, its newest release, its quality gates, and its standing checkout: the volume and "
                    + "the target it is held on, one worktree per source and the fold's, and every step run, newest "
                    + "first, with its state, the release memory it leases, the target it runs on and its exit.",
                    "MOVE is a worktree's generation: each new push or fold moves it, and a step belongs to the move "
                            + "it ran for. EXIT says OOM when the kernel stopped the step."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits release-request --project qits --repository qits-ci-service shadow show --request qits-ci-service-rr-12",
                    "  qits release-request --project qits --repository qits-ci-service shadow show --request qcis-rr-3",
                    "  qits release-request --project qits --repository qits-ci-service shadow show --request qcis-rr-3 -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(effect = Effect.READ)
    public static class ShowCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ReleaseShadowCommand parent;

        @CommandLine.Option(names = "--request", paramLabel = "<request>", required = true,
                description = "The qits-release request: its name (qcis-rr-3), the name of the request it mirrors "
                        + "(qits-ci-service-rr-12), its uuid, or the start of the uuid.")
        String request;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.output());
            String ref = RepositoriesCommand.required(request, "--request must not be empty.");
            ReleaseRequestCommand.Target target = parent.target(context);
            ReleaseApi api = parent.api(context);
            JsonNode answer = api.request(target.repoId(), requestId(api, target, ref));
            if (json) {
                SafeJson.print(context.out(), answer);
                return 0;
            }
            printRequest(context.out(), answer);
            return 0;
        }
    }

    @CommandLine.Command(name = "step-log", mixinStandardHelpOptions = true,
            description = {"Print one page of a step run's log: the lines after --after (from the start without it), "
                    + "at most 1 MiB, each led by its RFC 3339 time, every bearer redacted.",
                    "While the step's lease has a container the page comes from qits-system, and when more is there "
                            + "the last line says so and names the --after of the next page. A step still waiting for "
                            + "its lease prints nothing. Once the container is gone a failed step prints the tail kept "
                            + "when it failed (at most 64 KiB), and any other step nothing.",
                    "`show` lists the step runs: STEP is the id --step takes."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits release-request --project qits --repository qits-ci-service shadow step-log --request qcis-rr-3 --step 104",
                    "  qits release-request --project qits --repository qits-ci-service shadow step-log --request qcis-rr-3 --step 104 --after 2026-12-08T16:55:40Z"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(effect = Effect.READ)
    public static class StepLogCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ReleaseShadowCommand parent;

        @CommandLine.Option(names = "--request", paramLabel = "<request>", required = true,
                description = "The qits-release request, as `show` takes it.")
        String request;

        @CommandLine.Option(names = "--step", paramLabel = "<step run id>", required = true,
                description = "The step run: its id, the STEP column of `show`.")
        long step;

        @CommandLine.Option(names = "--after", paramLabel = "<instant>",
                description = "Only the lines after this RFC 3339 instant: the next page's, as the last page named it.")
        String after;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.output());
            String ref = RepositoriesCommand.required(request, "--request must not be empty.");
            if (after != null && after.isBlank()) {
                throw new CliFailure("--after must not be empty.", CliFailure.USAGE);
            }
            ReleaseRequestCommand.Target target = parent.target(context);
            ReleaseApi api = parent.api(context);
            JsonNode page = api.stepLog(target.repoId(), requestId(api, target, ref), step,
                    after == null ? null : after.strip());
            if (json) {
                SafeJson.print(context.out(), page);
                return 0;
            }
            printLog(context.out(), page);
            return 0;
        }
    }

    /** The page's lines, each made safe for the terminal; then where the next page starts, when there is more. */
    static void printLog(PrintStream out, JsonNode page) {
        String text = text(page, "text");
        text.lines().forEach(line -> out.println(SafeText.line(line)));
        if (page.path("truncated").asBoolean(false)) {
            out.println("(more: --after " + text(page, "next") + ")");
        }
    }
}
