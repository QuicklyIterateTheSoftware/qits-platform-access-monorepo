package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.complete.ReleaseRequestSource;
import eu.wohlben.qits.cli.access.complete.StepSource;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.release.ReleaseApi;
import eu.wohlben.qits.cli.tui.api.Completes;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.PrintStream;
import java.time.Duration;
import java.time.Instant;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Objects;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * The steps of release requests on qits-release-service (qits-3953): what runs, what runs next and
 * what waits, across a project; one step with its log; cancel one; run one again. They replace
 * {@code qits ci runs|run|cancel|retry}, which went with qits-ci (qits-3382).
 * <p>
 * A step is found through its project ({@code getProjectReleaseStep}), which names its repository
 * and request: the log, cancel and rerun doors sit under those.
 */
final class ReleaseStepCommands {

    /** How often --follow asks for more of the log and for the step's state. */
    static final Duration POLL = Duration.ofSeconds(2);

    /** A guard against a service that keeps saying "more" for one log: 1 MiB a page. */
    static final int MAX_PAGES = 2000;

    private ReleaseStepCommands() {
    }

    /** The step's id as a number, as `steps` shows it. */
    static long stepId(String value) throws CliFailure {
        String wanted = value == null ? "" : value.strip();
        try {
            long id = Long.parseLong(wanted);
            if (id > 0) {
                return id;
            }
        } catch (NumberFormatException notANumber) {
            // said below
        }
        throw new CliFailure("A step id is a whole number, as `steps` shows it in its ID column; '"
                + SafeText.line(wanted) + "' is not one.", CliFailure.USAGE);
    }

    /** The project, its release service, and the step {@code id} names in it. */
    record Found(ReleaseApi api, String projectId, String projectLabel, long id, JsonNode answer) {

        JsonNode step() {
            return answer.path("step");
        }

        String repoId() {
            return text(step(), "repoId");
        }

        String requestId() {
            return text(step(), "requestId");
        }

        /** The command that shows this step, for a hint. */
        String show() {
            return "qits release-request --project " + projectLabel + " step " + id;
        }
    }

    static Found find(ReleaseRequestCommand parent, CliContext context, String wanted)
            throws CliFailure, InterruptedException {
        long id = stepId(wanted);
        ReleaseRequestCommand.InProject in = parent.inProject(context);
        ReleaseApi api = in.api().release();
        String projectId = text(in.project(), "id");
        JsonNode answer;
        try {
            answer = api.projectStep(projectId, id);
        } catch (CliFailure refused) {
            if (refused.status() == 404) {
                throw new CliFailure("Project " + in.label() + " has no step " + id + " (HTTP 404). `qits "
                        + "release-request --project " + in.label() + " steps` lists them.", CliFailure.FAILED);
            }
            throw refused;
        }
        return new Found(api, projectId, in.label(), id, answer);
    }

    /** The whole log, page after page, as the service has it now. */
    record Log(String text, String source, boolean cut) {
    }

    static Log readLog(Found found, PageSink sink) throws CliFailure, InterruptedException {
        StringBuilder all = new StringBuilder();
        String after = null;
        String source = "";
        boolean cut = false;
        for (int page = 0; page < MAX_PAGES; page++) {
            JsonNode answer = found.api().stepLog(found.repoId(), found.requestId(), found.id(), after);
            String text = text(answer, "text");
            source = text(answer, "source");
            sink.accept(text);
            if (sink.keeps()) {
                all.append(text);
            }
            String next = text(answer, "next");
            if (!answer.path("truncated").asBoolean(false) || next.isEmpty() || next.equals(after)) {
                return new Log(all.toString(), source, false);
            }
            after = next;
            cut = page + 1 == MAX_PAGES;
        }
        return new Log(all.toString(), source, cut);
    }

    /** Where the pages of a log go as they arrive. */
    interface PageSink {

        void accept(String text);

        /** Whether the log is also kept whole, for -o json. */
        default boolean keeps() {
            return false;
        }
    }

    // --- steps ---------------------------------------------------------------------------------------

    @CommandLine.Command(name = "steps", mixinStandardHelpOptions = true,
            description = {"List the steps of the project's release requests in the order the platform runs them: "
                    + "what runs now, what runs next, what waits, then the ended ones, newest first.",
                    "Every repository of the project by default; --repository, --request and --state narrow it. "
                            + "Live steps are always all listed; --limit caps the ended ones.",
                    "Columns: QUEUE (RUNNING; NEXT #n, its place in the scheduler's order, which waits for a target "
                            + "or release memory; WAITING, which waits for something else; STOPPED, which waits on a request that "
                            + "does not move by itself, REJECTED for one; FINISHED), the step's "
                            + "ID (what `step`, `cancel-step` and `rerun-step` take), its REQUEST and REPOSITORY, "
                            + "STEP (phase/step), STATE (with the attempt after a retry: FAILED #2), EXIT (the exit "
                            + "code), TARGET (where it runs), MEMORY MB (release memory held now / asked for), "
                            + "SINCE (when it started, or was queued), TOOK (so far, while it runs; after the "
                            + "slash how long it usually takes), ENDS (when it ended, or ~ the predicted end), "
                            + "REASON (what it waits for; why it failed or was skipped) and JOB (the job that "
                            + "runs it, its worktree and its place: 42474 fold in container; a dash for a step "
                            + "from before jobs).",
                    "The last line counts the steps of each group the filters match."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  qits release-request --project qits steps",
                    "  qits release-request --project qits steps --state LIVE",
                    "  qits release-request --project qits steps --state NEXT,WAITING",
                    "  qits release-request --project qits --repository qits-ci-service steps --state FAILED --limit 5",
                    "  qits release-request --project qits steps --request qits-ci-service-rr-12 -o json",
                    "",
                    "- --state takes groups (RUNNING, NEXT, WAITING, STOPPED, FINISHED, and LIVE for the first three) or step "
                            + "states (QUEUED, STARTING, LEASED, RUNNING, ENDING, SUCCEEDED, FAILED, SKIPPED, "
                            + "SUPERSEDED, OWED), comma separated.",
                    "- The order is the service's, kept as it came: nothing here sorts the rows again.",
                    "- `qits release-request --project <p> step <id> --logs` shows a step's log; --follow follows "
                            + "a running one."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE,
                    "1:The platform refused (for example a --state it does not know, HTTP 400), or cannot be "
                            + "reached.",
                    "2:Used wrongly (for example a --limit outside 1 to 500), not signed in, or the session ended."})
    @TuiCommand(effect = Effect.READ)
    public static class StepsCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ReleaseRequestCommand parent;

        @CommandLine.Option(names = "--state", paramLabel = "<STATE,...>",
                description = "Only these groups or step states, comma separated: RUNNING, NEXT, WAITING, "
                        + "STOPPED, FINISHED, LIVE, or QUEUED, LEASED, FAILED and the other step states. Default: every "
                        + "live step and the newest ended ones.")
        String state;

        @Completes(ReleaseRequestSource.class)
        @CommandLine.Option(names = "--request", paramLabel = "<id>",
                description = "Only the steps of this release request: its id as list shows it "
                        + "(qits-ci-service-rr-12), or its uuid.")
        String request;

        @CommandLine.Option(names = "--limit", paramLabel = "<n>",
                description = "At most this many ended steps, the newest, from 1 to 500. Live steps are always "
                        + "all listed. Default: the service's, 50.")
        Integer limit;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.options.output);
            if (limit != null && (limit < 1 || limit > 500)) {
                throw new CliFailure("--limit must be from 1 to 500.", CliFailure.USAGE);
            }
            if (request != null && request.isBlank()) {
                throw new CliFailure("--request must not be empty.", CliFailure.USAGE);
            }
            ReleaseRequestCommand.InProject in = parent.inProject(context);
            String state = this.state == null || this.state.isBlank() ? null
                    : this.state.strip().replace(" ", "").toUpperCase(Locale.ROOT);
            String repository = parent.repository == null || parent.repository.isBlank() ? null
                    : parent.repository.strip();
            JsonNode answer;
            try {
                answer = in.api().release().projectSteps(text(in.project(), "id"), state, repository,
                        request == null ? null : request.strip(), limit);
            } catch (CliFailure refused) {
                if (refused.status() == 400) {
                    throw new CliFailure("The release service does not know that --state or --limit (HTTP 400). "
                            + refused.getMessage(), CliFailure.FAILED);
                }
                throw refused;
            }
            if (json) {
                SafeJson.print(context.out(), answer);
                return 0;
            }
            List<JsonNode> steps = new ArrayList<>();
            answer.path("steps").forEach(steps::add);
            PrintStream out = context.out();
            if (steps.isEmpty()) {
                out.println("No steps of project " + in.label() + " match.");
                return 0;
            }
            ReleaseStepView.printSteps(out, steps);
            if (answer.path("counts").isObject()) {
                out.println();
                out.println(ReleaseStepView.counts(answer.path("counts")));
            }
            return 0;
        }
    }

    // --- step ----------------------------------------------------------------------------------------

    @CommandLine.Command(name = "step", mixinStandardHelpOptions = true,
            description = {"Show one release step with every field: its place in the queue and what it waits "
                    + "for, its state, exit code and failure, its request, repository, worktree, job and commit, the "
                    + "target and memory, its times and how long it usually takes.",
                    "A FAILED step also shows the last lines of its log, enough to see why. --logs prints the "
                            + "whole log instead. --follow prints the log as it is written, until the step ends; "
                            + "a step that waits is followed from its start. Terminal control characters are "
                            + "taken out of every line.",
                    "While the step runs, its log comes from its container, page after page. Once the "
                            + "container is gone, the log kept when the step ended is read instead: every step "
                            + "that ended, cancelled ones too, keeps its whole log up to 8 MiB; past that its "
                            + "head, its error lines and its end, a line marking each cut. A step from before "
                            + "qits-4008 keeps only the end of a failed one. --follow prints the kept log once "
                            + "the container is gone, under a line that says so, from after the lines it "
                            + "already printed where it can tell."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  qits release-request --project qits step 104",
                    "  qits release-request --project qits step 104 --logs",
                    "  qits release-request --project qits step 104 --follow",
                    "  qits release-request --project qits step 104 -o json | jq -r .step.state",
                    "",
                    "- The exit code says whether the read worked, not whether the step passed. Read its state.",
                    "- -o json prints the service's answer; with --logs it adds `log`: the whole text and where "
                            + "it came from (LEASE or STORED).",
                    "- --follow runs until the step ends or you stop it (Ctrl-C), and the MCP service refuses "
                            + "it: a tool call cannot stream. Use --logs there."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:Done, whatever the step's state. With --follow: the step ended, or the command "
                    + "was stopped.",
                    "1:The platform refused (for example no such step in the project, HTTP 404), or cannot be "
                            + "reached.",
                    "2:Used wrongly (for example a step id that is no number, or --follow with -o json), not "
                            + "signed in, or the session ended."})
    @TuiCommand(effect = Effect.READ)
    public static class StepCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ReleaseRequestCommand parent;

        @Completes(StepSource.class)
        @CommandLine.Parameters(index = "0", paramLabel = "<step id>",
                description = "The step: its id, as `steps` shows it.")
        String stepId;

        @CommandLine.Option(names = "--logs", description = "Also print the step's whole log.")
        boolean logs;

        @CommandLine.Option(names = "--follow",
                description = "Print the step's log as it is written, until the step ends. Not with -o json.")
        boolean follow;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.options.output);
            if (follow && json) {
                throw new CliFailure("--follow prints log lines; it takes no -o json. Use --logs -o json.",
                        CliFailure.USAGE);
            }
            if (follow && CliContext.inMcpService()) {
                throw new CliFailure("--follow runs until the step ends, and a tool call cannot stream: use "
                        + "--logs, or run --follow in a terminal.", CliFailure.USAGE);
            }
            Found found = find(parent, context, stepId);
            PrintStream out = context.out();
            if (json) {
                if (!logs) {
                    SafeJson.print(out, found.answer());
                    return 0;
                }
                Log log = readLog(found, new PageSink() {
                    @Override
                    public void accept(String text) {
                    }

                    @Override
                    public boolean keeps() {
                        return true;
                    }
                });
                ObjectNode copy = ((ObjectNode) found.answer()).deepCopy();
                ObjectNode node = copy.putObject("log");
                node.put("source", log.source());
                node.put("text", log.text());
                node.put("cut", log.cut());
                SafeJson.print(out, copy);
                return 0;
            }
            ReleaseStepView.printStep(out, found.step());
            if (follow) {
                return new Follower(found, context).run();
            }
            if (logs) {
                out.println();
                out.println("--- log of step " + found.id() + " ---");
                boolean[] any = {false};
                Log log = readLog(found, text -> {
                    any[0] |= !text.isEmpty();
                    ReleaseStepView.lines(out, text);
                });
                if (!any[0]) {
                    out.println(noLog(found.step()));
                } else if ("STORED".equals(log.source())) {
                    out.println("--- the log, as kept when the step ended ---");
                }
                if (log.cut()) {
                    out.println("--- stopped after " + MAX_PAGES + " pages ---");
                }
                out.flush();
                return 0;
            }
            if ("FAILED".equalsIgnoreCase(text(found.step(), "state"))) {
                printTail(found, context);
            }
            return 0;
        }

        /** Why there is nothing to show. */
        private static String noLog(JsonNode step) {
            if (!ReleaseStepView.ended(step)) {
                return "(no output yet)";
            }
            return "(no output kept)";
        }

        /** The last lines of a failed step's log; a log that cannot be read is a note, not a failure. */
        private static void printTail(Found found, CliContext context) throws InterruptedException {
            ReleaseStepView.Tail tail = new ReleaseStepView.Tail(ReleaseStepView.TAIL_LINES);
            try {
                readLog(found, tail::add);
            } catch (CliFailure unread) {
                context.err().println("The log of step " + found.id() + " could not be read: " + unread.getMessage());
                return;
            }
            List<String> lines = tail.lines();
            if (lines.isEmpty()) {
                return;
            }
            PrintStream out = context.out();
            out.println();
            out.println("--- its last " + lines.size() + (lines.size() == 1 ? " line" : " lines") + " ---");
            lines.forEach(line -> out.println(SafeText.line(line)));
            out.println("All of it: " + found.show() + " --logs");
        }
    }

    /**
     * {@code step --follow}: asks for the step's state, then for every page of the log written since
     * the last one, every {@link #POLL}, until a read after the step ended has printed the rest.
     * Reading the state first is what makes that last read complete. Once the container is gone the
     * service answers the log kept when the step ended, from its start, not the page after the cursor
     * asked (qits-4003): it is read to its last page and printed once, under a line that says so. A log
     * whose lines carry timestamps (a lease's own) from after the last line already printed, so no line
     * comes twice; a command's log, whose lines carry none, from after as many lines as were printed
     * when it holds them there (qits-4038), else from after the last lines printed when it holds them,
     * else whole. A step from before qits-4008 keeps only the end of a failed one.
     */
    static final class Follower {

        /** How many of the last lines printed a stored log with no timestamps holds to pick up after them. */
        static final int OVERLAP = 20;

        /** The line before what a stored log adds to the lines already printed. */
        static final String REST =
                "--- the container is gone; the rest of the log, as kept when the step ended ---";

        private final Found found;
        private final CliContext context;
        private final PrintStream out;
        private volatile boolean stopped;
        private String after;
        private Instant lastStamp;
        private boolean printed;
        /** How many lines were printed: where a whole stored log with no timestamps picks up. */
        private int count;
        private boolean storedShown;
        /** The last {@link #OVERLAP} lines printed, raw: where a stored log with no timestamps picks up. */
        private final ArrayDeque<String> recent = new ArrayDeque<>();

        Follower(Found found, CliContext context) {
            this.found = found;
            this.context = context;
            this.out = context.out();
        }

        int run() throws CliFailure, InterruptedException {
            context.onStop().accept(() -> {
                stopped = true;
                context.sleeper().wake();
            });
            out.println();
            out.println("--- following the log of step " + found.id() + "; Ctrl-C stops ---");
            out.flush();
            String lastState = text(found.step(), "state");
            JsonNode step = found.step();
            while (!stopped) {
                boolean ended = ReleaseStepView.ended(step);
                drain();
                if (ended) {
                    out.println("--- step " + found.id() + " ended: " + SafeText.line(ReleaseStepView.state(step))
                            + exitPart(step) + ", took " + ReleaseStepView.took(step) + " ---");
                    out.flush();
                    return 0;
                }
                context.sleeper().sleep(POLL);
                if (stopped) {
                    break;
                }
                step = found.api().projectStep(found.projectId(), found.id()).path("step");
                String state = text(step, "state");
                if (!Objects.equals(state, lastState) && !ReleaseStepView.ended(step)) {
                    out.println("--- step " + found.id() + " is " + SafeText.line(ReleaseStepView.state(step))
                            + target(step) + " ---");
                    lastState = state;
                }
            }
            out.flush();
            return 0;
        }

        /** Every page there is now. */
        private void drain() throws CliFailure, InterruptedException {
            for (int page = 0; page < MAX_PAGES && !stopped; page++) {
                JsonNode answer = found.api().stepLog(found.repoId(), found.requestId(), found.id(), after);
                String text = text(answer, "text");
                if ("STORED".equals(text(answer, "source"))) {
                    if (!storedShown) {
                        storedShown = true;
                        printNew(stored(answer));
                    }
                    return;
                }
                if (!text.isEmpty()) {
                    print(text);
                }
                String next = text(answer, "next");
                boolean more = answer.path("truncated").asBoolean(false) && !next.isEmpty() && !next.equals(after);
                if (!next.isEmpty()) {
                    after = next;
                }
                if (!more) {
                    return;
                }
            }
        }

        /** The stored log whole: its first page, then each next one while a page says truncated. */
        private String stored(JsonNode answer) throws CliFailure, InterruptedException {
            StringBuilder all = new StringBuilder(text(answer, "text"));
            String at = after;
            for (int page = 1; page < MAX_PAGES && !stopped; page++) {
                String next = text(answer, "next");
                if (!answer.path("truncated").asBoolean(false) || next.isEmpty() || next.equals(at)) {
                    break;
                }
                at = next;
                answer = found.api().stepLog(found.repoId(), found.requestId(), found.id(), at);
                all.append(text(answer, "text"));
            }
            return all.toString();
        }

        private void print(String text) {
            for (String line : ReleaseStepView.split(text)) {
                Instant stamp = ReleaseStepView.stamp(line);
                if (stamp != null) {
                    lastStamp = stamp;
                }
                out.println(SafeText.line(line));
                printed = true;
                count++;
                recent.addLast(line);
                if (recent.size() > OVERLAP) {
                    recent.removeFirst();
                }
            }
            out.flush();
        }

        /** The stored log: every line once nothing was printed, else only the lines after the last one. */
        private void printNew(String text) {
            if (!printed) {
                print(text);
                return;
            }
            if (lastStamp == null) {
                printUnstamped(ReleaseStepView.split(text));
                return;
            }
            boolean past = false;
            for (String line : ReleaseStepView.split(text)) {
                Instant stamp = ReleaseStepView.stamp(line);
                boolean first = !past;
                past |= stamp != null && stamp.isAfter(lastStamp);
                if (past) {
                    if (first) {
                        out.println(REST);
                    }
                    out.println(SafeText.line(line));
                    if (stamp != null) {
                        lastStamp = stamp;
                    }
                }
            }
            out.flush();
        }

        /**
         * A stored log with no timestamps (a command's log) after lines were printed: where it picks
         * up cannot be read from a cursor, so it is found by content. A whole log holds the lines
         * printed at its start: it is printed from after as many lines (qits-4038). Else it is printed
         * from after the first place that ends with the last lines printed (all {@link #OVERLAP} of
         * them, or the log's start onwards); with no such place it is printed whole, saying it may
         * repeat lines.
         */
        private void printUnstamped(List<String> tail) {
            int from = holdsPrinted(tail) ? count : overlapEnd(tail);
            if (from == tail.size()) {
                return;
            }
            out.println(from < 0
                    ? "--- the container is gone; the log, as kept when the step ended (it may repeat "
                            + "lines above) ---"
                    : REST);
            for (String line : tail.subList(Math.max(from, 0), tail.size())) {
                out.println(SafeText.line(line));
            }
            out.flush();
        }

        /** Whether the log's first lines are the ones printed: the last {@link #OVERLAP} of them end there. */
        private boolean holdsPrinted(List<String> log) {
            if (count > log.size()) {
                return false;
            }
            List<String> last = new ArrayList<>(recent);
            return log.subList(count - last.size(), count).equals(last);
        }

        /** The index after the first place in tail that ends with the lines printed last, or -1. */
        private int overlapEnd(List<String> tail) {
            List<String> last = new ArrayList<>(recent);
            for (int p = 0; p < tail.size(); p++) {
                int want = Math.min(p + 1, last.size());
                int m = 0;
                while (m < want && tail.get(p - m).equals(last.get(last.size() - 1 - m))) {
                    m++;
                }
                if (m > 0 && m == want) {
                    return p + 1;
                }
            }
            return -1;
        }

        private static String exitPart(JsonNode step) {
            JsonNode exit = step.path("exitCode");
            return exit.isNumber() ? ", exit " + exit.asText() : "";
        }

        private static String target(JsonNode step) {
            String name = text(step, "targetName").isEmpty() ? text(step, "targetId") : text(step, "targetName");
            return name.isEmpty() ? "" : " on " + SafeText.line(name);
        }
    }

    // --- preparers -----------------------------------------------------------------------------------

    @CommandLine.Command(name = "preparers", mixinStandardHelpOptions = true,
            description = {"List the release preparers: the one container on each target that runs the short steps "
                    + "of every release request there, such as checkouts, checks and publishes.",
                    "Columns: TARGET (the start of its id once the target is gone), STATE (its lease's), MEMORY MB "
                            + "(release memory held now / asked for), LIMIT MB (its container's memory limit), "
                            + "RUNNING and WAITING (how many commands), and NOW / LAST: what it runs, else what "
                            + "waits and why, else what its lease says, else the last command that ended."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  qits release-request preparers",
                    "  qits release-request preparers -o json | jq '.preparers[].commands'",
                    "",
                    "- It is platform-wide: --project and --repository do not narrow it.",
                    "- Most commands take about a second, so a list with none running is usual.",
                    "- Pushing an image runs in a preparer without being listed as a command. One that holds "
                            + "memory with no command is busy with such work."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE,
                    "1:The preparers cannot be read now (HTTP 503), the platform refused, or it cannot be reached.",
                    "2:Used wrongly, not signed in, or the session ended."})
    @TuiCommand(effect = Effect.READ)
    public static class PreparersCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ReleaseRequestCommand parent;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.options.output);
            JsonNode answer;
            try {
                answer = ReleaseApi.connect(context, parent.release.releaseUrl).preparers();
            } catch (CliFailure refused) {
                if (refused.status() == 503) {
                    throw new CliFailure("The release service cannot read the preparers now; ask again in a moment "
                            + "(HTTP 503). " + refused.getMessage(), CliFailure.FAILED);
                }
                throw refused;
            }
            if (json) {
                SafeJson.print(context.out(), answer);
                return 0;
            }
            List<JsonNode> preparers = new ArrayList<>();
            answer.path("preparers").forEach(preparers::add);
            if (preparers.isEmpty()) {
                context.out().println("No release preparers.");
                return 0;
            }
            ReleaseStepView.printPreparers(context.out(), preparers, context.clock().instant());
            return 0;
        }
    }

    // --- cancel-step ---------------------------------------------------------------------------------

    @CommandLine.Command(name = "cancel-step", mixinStandardHelpOptions = true,
            description = {"Stop a release step that is queued or running, then show it.",
                    "Its lease or command ends, the step FAILS with the failure CANCELLED and your name and "
                            + "--reason in its detail, and the rest of its pipeline is skipped, as for any failed "
                            + "step. The fold's build turns red; `rerun-step` starts it again."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  qits release-request --project qits cancel-step 104",
                    "  qits release-request --project qits cancel-step 104 --reason \"superseded by a fix\"",
                    "",
                    "- A step that has ended answers HTTP 409, and so does a publish step (staging or publishing "
                            + "artifacts, an automation's publish): it may have pushed part of its output, so it is "
                            + "left to finish.",
                    "- HTTP 503 means the request's checkout was busy for longer than 15 seconds. Ask again.",
                    "- -o json prints the step as the service answers it after the cancel."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The step is cancelled; it is printed.",
                    "1:The platform refused: the step has ended or is a publish step (HTTP 409), the checkout is "
                            + "busy (HTTP 503), there is no such step (HTTP 404), or your roles do not allow it "
                            + "(HTTP 403). Or it cannot be reached.",
                    "2:Used wrongly (for example a step id that is no number), not signed in, or the session "
                            + "ended."})
    public static class CancelStepCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ReleaseRequestCommand parent;

        @Completes(StepSource.class)
        @CommandLine.Parameters(index = "0", paramLabel = "<step id>",
                description = "The step to stop: its id, as `steps` shows it.")
        String stepId;

        @CommandLine.Option(names = "--reason", paramLabel = "<text>",
                description = "Why it is stopped, kept in the step's detail. Default: only who stopped it.")
        String reason;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.options.output);
            if (reason != null && reason.isBlank()) {
                throw new CliFailure("--reason must not be empty.", CliFailure.USAGE);
            }
            Found found = find(parent, context, stepId);
            JsonNode answer;
            try {
                answer = found.api().cancelStep(found.repoId(), found.requestId(), found.id(), reason);
            } catch (CliFailure refused) {
                throw switch (refused.status()) {
                    case 409 -> new CliFailure("Step " + found.id() + " has ended, or is a publish step, which is "
                            + "left to finish (HTTP 409). " + refused.getMessage(), CliFailure.FAILED);
                    case 503 -> new CliFailure("The checkout of step " + found.id() + "'s request is busy; ask "
                            + "again in a moment (HTTP 503).", CliFailure.FAILED);
                    case 404 -> new CliFailure("No such step " + found.id() + " (HTTP 404). " + refused.getMessage(),
                            CliFailure.FAILED);
                    default -> refused;
                };
            }
            if (json) {
                SafeJson.print(context.out(), answer);
                return 0;
            }
            context.out().println("Step " + found.id() + " is cancelled.");
            ReleaseStepView.printStep(context.out(), answer.path("step"));
            return 0;
        }
    }

    // --- rerun-step ----------------------------------------------------------------------------------

    @CommandLine.Command(name = "rerun-step", mixinStandardHelpOptions = true,
            description = {"Run a release step again, at the same commit, then show it.",
                    "A step never runs alone, since the steps before it make what it reads: the pipeline that "
                            + "holds it runs again, and every dependency step whose key files did not change is "
                            + "skipped. A fold's step runs the QA phase again (scope QA), an automation's step its "
                            + "automation (AUTOMATION), a release's step its publish phase (PUBLISH), a source "
                            + "branch's step that branch's pipeline (SOURCE). The first line names the scope.",
                    "For a red step that was the platform's fault, not the code's: a flaked container, a registry "
                            + "that was down, a target that ran out of memory. To fix the code, push the branch "
                            + "instead: the request folds again and builds the new commit.",
                    "On a FAILED request that has not released, its failed `checkout/release commit` step tries "
                            + "the release again at the same fold, as `rerun --phase PUBLISH` does: the request goes "
                            + "back to READY, and no version is stamped twice."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  qits release-request --project qits rerun-step 104",
                    "  qits release-request --project qits steps --request qits-ci-service-rr-12 --state FAILED",
                    "",
                    "- HTTP 409 means the step's pipeline still runs, the step is of an older move of its "
                            + "worktree, or the request is queued or has ended.",
                    "- The rerun's steps are new steps: `steps --request <id>` lists them."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The pipeline runs again; the step is printed.",
                    "1:The platform refused: its pipeline still runs, the step is of an older move, or the request "
                            + "is queued or ended (HTTP 409), there is no such step (HTTP 404), or your roles do "
                            + "not allow it (HTTP 403). Or it cannot be reached.",
                    "2:Used wrongly (for example a step id that is no number), not signed in, or the session "
                            + "ended."})
    public static class RerunStepCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ReleaseRequestCommand parent;

        @Completes(StepSource.class)
        @CommandLine.Parameters(index = "0", paramLabel = "<step id>",
                description = "The step to run again: its id, as `steps` shows it.")
        String stepId;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(parent.options.output);
            Found found = find(parent, context, stepId);
            JsonNode answer;
            try {
                answer = found.api().rerunStep(found.repoId(), found.requestId(), found.id());
            } catch (CliFailure refused) {
                throw switch (refused.status()) {
                    case 409 -> new CliFailure("Step " + found.id() + " cannot run again now (HTTP 409). "
                            + refused.getMessage(), CliFailure.FAILED);
                    case 404 -> new CliFailure("No such step " + found.id() + " (HTTP 404). " + refused.getMessage(),
                            CliFailure.FAILED);
                    default -> refused;
                };
            }
            if (json) {
                SafeJson.print(context.out(), answer);
                return 0;
            }
            PrintStream out = context.out();
            String detail = text(answer, "detail");
            out.println("Step " + found.id() + " runs again: scope " + SafeText.line(text(answer, "scope"))
                    + (detail.isEmpty() ? "." : ". " + SafeText.line(detail)));
            out.println("Follow it:  qits release-request --project " + found.projectLabel() + " steps --request "
                    + SafeText.line(text(found.step(), "requestQualifiedId")));
            ReleaseStepView.printStep(out, answer.path("step"));
            return 0;
        }
    }
}
