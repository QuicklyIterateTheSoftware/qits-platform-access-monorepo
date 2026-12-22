package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.Table;

import java.io.PrintStream;
import java.time.Duration;
import java.time.Instant;
import java.time.format.DateTimeParseException;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.Deque;
import java.util.List;
import java.util.Locale;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * How release steps and the queue look in a terminal (qits-3953). A step's log is written by the
 * code the step builds, so it is untrusted text: every line goes through {@link SafeText}, and every
 * cell through {@link Table#cell}, which does the same.
 */
final class ReleaseStepView {

    static final String RUNNING = "RUNNING";
    static final String NEXT = "NEXT";
    static final String WAITING = "WAITING";
    static final String FINISHED = "FINISHED";

    /** The lines of a failed step's log shown without --logs: enough to see why it failed. */
    static final int TAIL_LINES = 20;

    private ReleaseStepView() {
    }

    /** RUNNING, NEXT #2, WAITING, STOPPED or FINISHED, as the service names it; a dash when it sent no queue. */
    static String queue(JsonNode queue) {
        String group = text(queue, "group").toUpperCase(Locale.ROOT);
        if (group.isEmpty()) {
            return "-";
        }
        JsonNode position = queue.path("position");
        return NEXT.equals(group) && position.isNumber() ? NEXT + " #" + position.asInt() : group;
    }

    /** The queue with its wait reason, for the release request lists: WAITING: approval by a person. */
    static String queueWithReason(JsonNode queue) {
        String reason = text(queue, "reason");
        return reason.isEmpty() ? queue(queue) : queue(queue) + ": " + reason;
    }

    /**
     * Where a request runs (qits-3961): the node holding its work volume, with the release memory its
     * container holds and, when it waits for more, {@code 1000->6000 MB}. A dash when it runs nowhere yet
     * or the service sent no placement.
     */
    static String node(JsonNode request) {
        JsonNode placement = request.path("placement");
        String node = text(placement, "node");
        if (node.isEmpty()) {
            node = text(placement, "targetId");
        }
        JsonNode held = placement.path("memoryMb");
        JsonNode asked = placement.path("requestedMb");
        String memory = "";
        if (held.isNumber()) {
            memory = asked.isNumber() && asked.asInt() > held.asInt()
                    ? held.asInt() + "->" + asked.asInt() + " MB" : held.asInt() + " MB";
        } else if (asked.isNumber()) {
            memory = "0->" + asked.asInt() + " MB";
        }
        if (node.isEmpty()) {
            return memory.isEmpty() ? "-" : memory;
        }
        return memory.isEmpty() ? node : node + " " + memory;
    }

    /**
     * What a request does now (qits-3961): the step it runs, {@code build/npm test since 12:00}, or what
     * it waits for, {@code MEMORY on laptop: build/npm test: …}. From an older service with no placement,
     * the queue's reason; a dash when there is none.
     */
    static String now(JsonNode request) {
        JsonNode placement = request.path("placement");
        String wait = text(placement, "wait");
        if (!wait.isEmpty()) {
            String node = text(placement, "waitNode");
            String detail = text(placement, "detail");
            String kind = wait + (node.isEmpty() ? "" : " on " + node);
            return detail.isEmpty() ? kind : kind + ": " + detail;
        }
        String step = phaseStep(placement);
        if (!step.isEmpty()) {
            String since = text(placement, "since");
            return step + (since.isEmpty() ? "" : " since " + Table.time(since));
        }
        String reason = text(request.path("queue"), "reason");
        return reason.isEmpty() ? "-" : reason;
    }

    /** The predicted end of what has not ended yet, with a tilde; a dash when there is none. */
    static String predictedFinish(JsonNode queue) {
        String at = text(queue, "predictedFinishAt");
        return at.isEmpty() ? "-" : "~" + Table.time(at);
    }

    /** Whether the step has ended: its queue says FINISHED, or, from an older service, it has an end. */
    static boolean ended(JsonNode step) {
        String group = text(step.path("queue"), "group");
        return group.isEmpty() ? !text(step, "finishedAt").isEmpty() : FINISHED.equalsIgnoreCase(group);
    }

    static void printSteps(PrintStream out, List<JsonNode> steps) {
        Table.print(out, "", List.of("QUEUE", "ID", "REQUEST", "REPOSITORY", "STEP", "STATE", "EXIT", "TARGET",
                        "MEMORY MB", "SINCE", "TOOK", "ENDS", "REASON", "JOB"),
                steps.stream().map(s -> List.of(
                        Table.cell(queue(s.path("queue")), 12),
                        Table.cell(text(s, "id"), 12),
                        Table.cell(text(s, "requestQualifiedId"), 40),
                        Table.cell(text(s, "repository"), 40),
                        Table.cell(phaseStep(s), 40),
                        Table.cell(state(s), 14),
                        Table.cell(exit(s), 6),
                        Table.cell(text(s, "targetName").isEmpty() ? text(s, "targetId") : text(s, "targetName"), 24),
                        memory(s),
                        Table.time(since(s)),
                        took(s),
                        ends(s),
                        Table.cell(reason(s), 80),
                        job(s))).toList());
    }

    /**
     * {@code 42474 fold in container} (qits-4253): the job that runs the step, its worktree and its place.
     * A fold and a release are named by their kind, since the request says the rest; an automation by its
     * name and a source branch by its own. A dash for a step from before jobs.
     */
    static String job(JsonNode step) {
        String id = text(step, "jobId");
        if (id.isEmpty()) {
            return "-";
        }
        String worktree = switch (text(step, "worktreeKind")) {
            case "FOLD" -> "fold";
            case "RELEASE" -> "release";
            case "RELEASE_COMMIT" -> "release commit";
            default -> text(step, "worktree");
        };
        String place = text(step, "place").toLowerCase(Locale.ROOT);
        return Table.cell(id, 12) + (worktree.isEmpty() ? "" : " " + Table.cell(worktree, 40))
                + (place.isEmpty() ? "" : " in " + Table.cell(place, 20));
    }

    /** One row per release preparer (qits-4253), in the service's order. */
    static void printPreparers(PrintStream out, List<JsonNode> preparers, Instant now) {
        Table.print(out, "", List.of("TARGET", "STATE", "MEMORY MB", "LIMIT MB", "RUNNING", "WAITING", "NOW / LAST"),
                preparers.stream().map(p -> List.of(
                        Table.cell(preparerTarget(p), 24),
                        Table.cell(text(p, "state"), 14),
                        p.path("memoryHeldMb").asInt() + "/" + p.path("memoryAskedMb").asInt(),
                        Table.cell(text(p, "memoryLimitMb"), 12),
                        String.valueOf(commands(p, RUNNING).size()),
                        String.valueOf(commands(p, WAITING).size()),
                        Table.cell(preparerNow(p, now), 160))).toList());
    }

    /** The target's name; the start of its id once the target is gone. */
    private static String preparerTarget(JsonNode preparer) {
        String name = text(preparer, "targetName");
        String id = text(preparer, "targetId");
        return name.isEmpty() ? id.substring(0, Math.min(8, id.length())) : name;
    }

    private static List<JsonNode> commands(JsonNode preparer, String state) {
        List<JsonNode> found = new ArrayList<>();
        preparer.path("commands").forEach(c -> {
            if (state.equals(text(c, "state"))) {
                found.add(c);
            }
        });
        return found;
    }

    /**
     * What a preparer does: the commands it runs, else the first one that waits and why. With none, memory
     * it still holds is work the service does not list (an image push runs there unlisted), never idleness;
     * else what its lease says, such as a target that is gone, else the last command that ended.
     */
    private static String preparerNow(JsonNode preparer, Instant now) {
        List<JsonNode> running = commands(preparer, RUNNING);
        if (!running.isEmpty()) {
            return "now: " + String.join("; ", running.stream()
                    .map(c -> command(c) + between(text(c, "startedAt"), now)).toList());
        }
        String detail = text(preparer, "detail");
        List<JsonNode> waiting = commands(preparer, WAITING);
        if (!waiting.isEmpty()) {
            String why = detail.isEmpty() ? text(waiting.getFirst(), "detail") : detail;
            return "waiting: " + command(waiting.getFirst()) + (why.isEmpty() ? "" : ": " + why);
        }
        int held = preparer.path("memoryHeldMb").asInt();
        if (held > 0) {
            return "busy: holds " + held + " MB for work not listed here, such as an image push";
        }
        if (!detail.isEmpty()) {
            return detail;
        }
        JsonNode last = preparer.path("lastCommand");
        if (!last.isObject()) {
            return "";
        }
        Instant ended = stamp(text(last, "finishedAt"));
        String state = text(last, "state");
        return "last: " + command(last) + (ended == null ? "" : between(text(last, "startedAt"), ended))
                + (state.isEmpty() || "SUCCEEDED".equals(state) ? "" : ", " + state);
    }

    private static String command(JsonNode command) {
        return text(command, "requestQualifiedId") + " " + phaseStep(command);
    }

    private static String between(String started, Instant end) {
        Instant start = stamp(started);
        return start == null ? "" : ", " + duration(Duration.between(start, end).toSeconds());
    }

    /**
     * The counts line under the table: what the filters match, of each group. STOPPED (qits-3973), the
     * waiting steps of a request that does not move by itself, is counted apart when the service sends it.
     */
    static String counts(JsonNode counts) {
        String stopped = counts.path("stopped").isNumber() ? counts.path("stopped").asInt() + " stopped, " : "";
        return counts.path("running").asInt() + " running, " + counts.path("next").asInt() + " next, "
                + counts.path("waiting").asInt() + " waiting, " + stopped + counts.path("finished").asInt()
                + " finished shown.";
    }

    /** One step with every field, as rows of name and value. */
    static void printStep(PrintStream out, JsonNode step) {
        out.println("Step " + SafeText.line(text(step, "id")) + "  " + SafeText.line(phaseStep(step)));
        JsonNode queue = step.path("queue");
        String target = text(step, "targetName");
        String targetId = text(step, "targetId");
        Table.print(out, "  ", null, List.of(
                row("queue", queue(queue)),
                row("waits for", text(queue, "reason")),
                row("state", state(step)),
                row("exit code", exit(step)),
                row("killed for memory", step.path("oomKilled").isBoolean() && step.path("oomKilled").asBoolean()
                        ? "yes" : ""),
                row("failure", text(step, "failure")),
                row("detail", text(step, "detail")),
                row("request", text(step, "requestQualifiedId") + " " + text(step, "requestState")
                        + " (" + text(step, "requestId") + ")"),
                row("repository", text(step, "repository")),
                row("worktree", (text(step, "worktreeKind") + " " + text(step, "worktree")).strip()
                        + generation(step)),
                row("job", job(step)),
                row("position", text(step, "position")),
                row("owner", text(step, "owner")),
                row("commit", text(step, "sha")),
                row("target", target.isEmpty() ? targetId
                        : targetId.isEmpty() ? target : target + " (" + targetId + ")"),
                row("memory MB", memory(step) + " (held/asked)"),
                List.of("queued", Table.time(text(step, "queuedAt"))),
                List.of("started", Table.time(text(step, "startedAt"))),
                List.of("finished", Table.time(text(step, "finishedAt"))),
                row("took", took(step)),
                List.of("predicted start", Table.time(text(queue, "predictedStartAt"))),
                List.of("predicted end", Table.time(text(queue, "predictedFinishAt"))),
                row("log", text(step, "logPath"))));
    }

    /** {@code QA/build}: the phase and the step. */
    static String phaseStep(JsonNode step) {
        String phase = text(step, "phase");
        String name = text(step, "step");
        return phase.isEmpty() ? name : name.isEmpty() ? phase : phase + "/" + name;
    }

    /** The state, with the attempt when it is not the first. */
    static String state(JsonNode step) {
        int attempt = step.path("attempt").asInt(1);
        return text(step, "state") + (attempt > 1 ? " #" + attempt : "");
    }

    static String exit(JsonNode step) {
        JsonNode exit = step.path("exitCode");
        return exit.isNumber() ? exit.asText() : "-";
    }

    /** {@code 0/4000}: the release memory the step holds now, and what its lease asks for. */
    static String memory(JsonNode step) {
        JsonNode asked = step.path("memoryMb");
        if (!asked.isNumber()) {
            return "-";
        }
        return step.path("memoryHeldMb").asInt() + "/" + asked.asInt();
    }

    /** When it started; when it was queued, while it has not. */
    private static String since(JsonNode step) {
        String started = text(step, "startedAt");
        return started.isEmpty() ? text(step, "queuedAt") : started;
    }

    /** How long it took or runs so far, and how long it usually takes: {@code 1m20s / ~3m00s}. */
    static String took(JsonNode step) {
        JsonNode seconds = step.path("durationSeconds");
        JsonNode expected = step.path("expectedSeconds");
        String usual = expected.isNumber() ? "~" + duration(expected.asLong()) : "";
        if (!seconds.isNumber()) {
            return usual.isEmpty() ? "-" : usual + " usually";
        }
        String took = duration(seconds.asLong()) + (ended(step) ? "" : " so far");
        return usual.isEmpty() ? took : took + " / " + usual;
    }

    /** When it ended, or the predicted end with a tilde. */
    private static String ends(JsonNode step) {
        return ended(step) ? Table.time(text(step, "finishedAt")) : predictedFinish(step.path("queue"));
    }

    /** What it waits for while it has not ended; why it failed or was skipped once it has. */
    private static String reason(JsonNode step) {
        String waits = text(step.path("queue"), "reason");
        if (!waits.isEmpty()) {
            return waits;
        }
        if ("SKIPPED".equals(text(step, "state"))) {
            return text(step, "detail");
        }
        String failure = text(step, "failure");
        boolean oom = step.path("oomKilled").asBoolean(false);
        return failure.isEmpty() ? (oom ? "killed for memory" : "")
                : failure + (oom && !"MEMORY".equals(failure) ? ", killed for memory" : "");
    }

    private static String generation(JsonNode step) {
        String generation = text(step, "generation");
        return generation.isEmpty() ? "" : " (move " + generation + ")";
    }

    static String duration(long seconds) {
        long s = Math.max(0, seconds);
        if (s < 60) {
            return s + "s";
        }
        if (s < 3600) {
            return String.format(Locale.ROOT, "%dm%02ds", s / 60, s % 60);
        }
        return String.format(Locale.ROOT, "%dh%02dm", s / 3600, s % 3600 / 60);
    }

    private static List<String> row(String name, String value) {
        return List.of(name, Table.cell(value, 200));
    }

    /** The text, a line at a time, each with terminal control characters taken out. */
    static void lines(PrintStream out, String text) {
        for (String line : split(text)) {
            out.println(SafeText.line(line));
        }
    }

    /** The lines of a log page; a last line with no break is a line too, and nothing is no line. */
    static List<String> split(String text) {
        List<String> lines = new ArrayList<>();
        int start = 0;
        while (start < text.length()) {
            int end = text.indexOf('\n', start);
            if (end < 0) {
                end = text.length();
            }
            int stop = end > start && text.charAt(end - 1) == '\r' ? end - 1 : end;
            lines.add(text.substring(start, stop));
            start = end + 1;
        }
        return lines;
    }

    /** The last {@code max} lines that are not blank at the end, kept as pages arrive. */
    static final class Tail {

        private final int max;
        private final Deque<String> kept = new ArrayDeque<>();

        Tail(int max) {
            this.max = max;
        }

        void add(String text) {
            for (String line : split(text)) {
                kept.addLast(line);
                if (kept.size() > max * 2) {
                    kept.removeFirst();
                }
            }
        }

        List<String> lines() {
            List<String> all = new ArrayList<>(kept);
            int end = all.size();
            while (end > 0 && all.get(end - 1).isBlank()) {
                end--;
            }
            return List.copyOf(all.subList(Math.max(0, end - max), end));
        }
    }

    /**
     * The instant a log line starts with (docker's RFC 3339 stamp); null for a line without one.
     * Following a log, the stored tail of an ended step is printed only after the last leased line.
     */
    static Instant stamp(String line) {
        int space = line.indexOf(' ');
        String first = space < 0 ? line : line.substring(0, space);
        try {
            return Instant.parse(first);
        } catch (DateTimeParseException notAStamp) {
            return null;
        }
    }
}
