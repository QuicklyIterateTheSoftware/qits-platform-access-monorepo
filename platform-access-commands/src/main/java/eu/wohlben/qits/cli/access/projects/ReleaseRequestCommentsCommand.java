package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.complete.ReleaseRequestSource;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.access.release.ReleaseApi;
import eu.wohlben.qits.cli.tui.api.Completes;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.Input;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.PrintStream;
import java.util.List;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits release-request comments}: a release request's review threads, on qits-release-service
 * (qits-3639). A thread may be anchored to lines of a file, and an unresolved one holds the
 * request's approval back. Bare, it lists the threads with comments the caller has not read, and the
 * service marks what it lists read; under it, create starts a thread or replies, update edits a
 * comment, resolve and unresolve close and reopen a thread.
 * <p>
 * Comments are written by people and agents, so every value goes through {@link SafeText} in the
 * table and through {@link SafeJson} in the JSON form.
 * <p>
 * The request is found on qits-release itself: among the repository's requests with --repository,
 * else through the project's door, which takes the request's id alone.
 */
@TuiCommand(effect = Effect.READ)
@CommandLine.Command(name = "comments", mixinStandardHelpOptions = true,
        subcommands = {ReleaseRequestCommentsCommand.CreateCommand.class,
                ReleaseRequestCommentsCommand.UpdateCommand.class,
                ReleaseRequestCommentsCommand.ResolveCommand.class,
                ReleaseRequestCommentsCommand.UnresolveCommand.class},
        description = {"A release request's review threads: comments on the request, each thread either on the "
                        + "request as a whole or anchored to lines of one file. An unresolved thread holds the "
                        + "request's approval back (HTTP 409 THREADS_UNRESOLVED on approve).",
                "Bare, it lists the threads that have comments you have not read yet, with those comments; "
                        + "--include-read lists every thread with every comment. Listing marks every comment it "
                        + "shows as read for you, so the next bare call shows only what is new since. create "
                        + "starts a thread or replies to one, update edits your own comment, resolve and "
                        + "unresolve close and reopen a thread.",
                "Each thread prints its id, whether it is open or resolved, and its anchor (path:start-end, "
                        + "with (outdated) when the lines have changed since), then each comment's author, time, "
                        + "an (edited) mark when it was edited, and its body. -o json prints the service's answer."},
        footerHeading = HelpText.EXAMPLES,
        footer = {
                "  qits release-request --project qits comments --request qits-ci-service-rr-12",
                "  qits release-request --project qits --repository qits-ci-service comments --include-read",
                "",
                "- Listing is not a pure read: every comment it shows is marked read for you, at the revision "
                        + "it shows. An edit makes the comment unread again.",
                "- Without --repository, --request is needed; with --repository and no --request it takes the "
                        + "repository's one open request.",
                "- The threads live on qits-release (https://release.qits.<QITS_DOMAIN>/release/api)."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE, HelpText.REFUSED,
                "2:Used wrongly (for example neither --repository nor --request, no --request when the "
                        + "repository has no open request or more than one, or a --request that fits no request), "
                        + "not signed in, or the session ended."})
public class ReleaseRequestCommentsCommand extends PlatformCommand {

    @CommandLine.ParentCommand
    ReleaseRequestCommand parent;

    @CommandLine.Option(names = "--release-url", paramLabel = "<url>", scope = CommandLine.ScopeType.INHERIT,
            description = "The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the "
                    + "session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp "
                    + "gives https://release.qits.<QITS_DOMAIN>).")
    String releaseUrl;

    @Completes(ReleaseRequestSource.class)
    @CommandLine.Option(names = "--request", paramLabel = "<id>", scope = CommandLine.ScopeType.INHERIT,
            description = "The request: its id as list shows it (qits-ci-service-rr-12), in any case, or its uuid "
                    + "(with --repository also the start of the uuid). Default, with --repository: the "
                    + "repository's one open request.")
    String request;

    @CommandLine.Option(names = "--include-read",
            description = "List every thread with every comment, read or not. Default: only the threads with "
                    + "comments you have not read, and only those comments.")
    boolean includeRead;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = json(parent.options.output);
        Found found = find(context);
        JsonNode answer = found.api().threads(found.repoId(), found.requestId(), includeRead);
        if (json) {
            SafeJson.print(context.out(), answer);
            return 0;
        }
        PrintStream out = context.out();
        JsonNode threads = answer.path("threads");
        String name = SafeText.line(found.name());
        if (threads.isEmpty()) {
            out.println(includeRead ? name + " has no review threads." : "No unread comments on " + name + ".");
            return 0;
        }
        out.println(includeRead
                ? "Review threads of " + name + " (" + threads.size() + "):"
                : "Review threads of " + name + " with comments you had not read (" + threads.size()
                        + "); they are marked read now:");
        threads.forEach(thread -> {
            out.println();
            printThread(out, thread);
        });
        return 0;
    }

    /** The request {@code --request} names, or the repository's one open request, with its repository. */
    record Found(ReleaseApi api, String repoId, String requestId, String name) {
    }

    Found find(CliContext context) throws CliFailure, InterruptedException {
        if (request != null && request.isBlank()) {
            throw new CliFailure("--request must not be empty.", CliFailure.USAGE);
        }
        if (parent.repository == null && request == null) {
            throw new CliFailure("Name the request: --request <id>, or its repository: --repository <id or name>.",
                    CliFailure.USAGE);
        }
        if (parent.repository == null) {
            ReleaseRequestCommand.InProject in = parent.inProject(context);
            ReleaseApi api = ReleaseApi.connect(context, releaseUrl);
            JsonNode found = api.projectReleaseRequest(text(in.project(), "id"), request.strip()).path("request");
            return new Found(api, text(found, "repoId"), text(found, "id"), ReleaseRequestRefs.name(found));
        }
        ReleaseRequestCommand.Target target = parent.target(context);
        ReleaseApi api = ReleaseApi.connect(context, releaseUrl);
        JsonNode found = request == null
                ? ReleaseRequestCommand.onlyOpen(api.releaseRequests(target.repoId(), null).path("requests"),
                        target.repoName())
                : ReleaseRequestRefs.find(api.releaseRequests(target.repoId(), ReleaseRequestCommand.ALL)
                        .path("requests"), request.strip(), target.repoName(), "`qits release-request --project "
                        + target.projectLabel() + " --repository " + target.repoName()
                        + " list --state all` shows them.");
        return new Found(api, target.repoId(), text(found, "id"), ReleaseRequestRefs.name(found));
    }

    // --- create --------------------------------------------------------------------------------

    @CommandLine.Command(name = "create", mixinStandardHelpOptions = true,
            description = {"Start a review thread on a release request, or reply to one with --thread.",
                    "Reads the payload, a JSON object such as {\"body\":\"...\"}, on stdin and sends it to POST "
                            + "/release/api/repositories/{repoId}/release-requests/{requestId}/threads (a new "
                            + "thread) or to .../threads/{threadId}/comments (a reply). The body is Markdown, and "
                            + "an @name in it tells that principal. You are its author.",
                    "--anchor ties a new thread to lines of a file in the request's change; it adds "
                            + "{\"anchor\":{\"path\",\"lineStart\",\"lineEnd\"}} to the payload. Without it the "
                            + "thread is on the request as a whole.",
                    "With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema "
                            + "from the service's OpenAPI document (/release/q/openapi) with the required fields "
                            + "named, and exits with 0."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  echo '{\"body\":\"Why is the timeout 30s here?\"}' | qits release-request --project qits "
                            + "comments create --request qits-ci-service-rr-12 --anchor src/main/App.java:40:44",
                    "  echo '{\"body\":\"Fixed in the next push.\"}' | qits release-request --project qits comments "
                            + "create --request qits-ci-service-rr-12 --thread 0193a1b2-0000-7000-8000-000000000001",
                    "  qits release-request comments create </dev/null",
                    "",
                    "- The last one prints the schema: nothing is sent.",
                    "- --anchor is path:line or path:start:end, lines counted from 1; it only starts a thread, "
                            + "so it cannot go with --thread.",
                    "- -o json prints the service's answer; the table names the thread and the comment."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The thread is started or the reply filed, or nothing was put in and the schema is "
                            + "printed.",
                    "1:The platform refused (for example your roles, HTTP 403, a request or thread it does not "
                            + "know, HTTP 404, or a payload it does not take, HTTP 400), cannot be reached, or its "
                            + "OpenAPI document does not describe the payload.",
                    "2:Used wrongly (for example a payload that is not a JSON object, --anchor with --thread, or "
                            + "an anchor that is not path:start[:end]), not signed in, or the session ended."})
    @TuiCommand(input = Input.PAYLOAD)
    public static class CreateCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ReleaseRequestCommentsCommand comments;

        @CommandLine.Option(names = "--thread", paramLabel = "<thread>",
                description = "Reply to this thread (its id) instead of starting a new one.")
        String thread;

        @CommandLine.Option(names = "--anchor", paramLabel = "<path:start[:end]>",
                description = "Anchor the new thread to these lines of a file: path:line or path:start:end. "
                        + "Only without --thread. Default: the request as a whole.")
        String anchor;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(comments.parent.options.output);
            if (thread != null && thread.isBlank()) {
                throw new CliFailure("--thread must not be empty.", CliFailure.USAGE);
            }
            if (thread != null && anchor != null) {
                throw new CliFailure("--anchor starts an anchored thread, so it cannot go with --thread, which "
                        + "replies to one. Nothing was sent.", CliFailure.USAGE);
            }
            ObjectNode anchored = anchor == null ? null : anchor(anchor);
            ObjectNode payload = WorkPayload.read(context);
            if (payload == null) {
                comments.printSchema(context, json, thread == null ? ReleaseApi.THREADS : ReleaseApi.THREAD_COMMENTS);
                return 0;
            }
            if (anchored != null) {
                if (payload.has("anchor")) {
                    throw new CliFailure("The payload has an anchor already; give it there or with --anchor, not "
                            + "both. Nothing was sent.", CliFailure.USAGE);
                }
                payload.set("anchor", anchored);
            }
            Found found = comments.find(context);
            if (thread == null) {
                JsonNode answer = found.api().startThread(found.repoId(), found.requestId(), payload);
                if (json) {
                    SafeJson.print(context.out(), answer);
                    return 0;
                }
                JsonNode started = unwrap(answer, "thread");
                context.out().println("Started thread " + SafeText.line(text(started, "id")) + " on "
                        + SafeText.line(found.name()) + ".");
                printThread(context.out(), started);
                return 0;
            }
            JsonNode answer = found.api().addThreadComment(found.repoId(), found.requestId(), thread.strip(), payload);
            if (json) {
                SafeJson.print(context.out(), answer);
                return 0;
            }
            JsonNode comment = unwrap(answer, "comment");
            context.out().println("Replied on thread " + SafeText.line(thread.strip()) + " of "
                    + SafeText.line(found.name()) + ": comment " + SafeText.line(text(comment, "id")) + ".");
            return 0;
        }

        private static final Pattern RANGE = Pattern.compile("(.+):(\\d{1,9}):(\\d{1,9})");
        private static final Pattern LINE = Pattern.compile("(.+):(\\d{1,9})");

        /** {@code path:start[:end]} as the payload's anchor; the path may hold colons of its own. */
        static ObjectNode anchor(String given) throws CliFailure {
            String value = given.strip();
            Matcher range = RANGE.matcher(value);
            Matcher line = LINE.matcher(value);
            String path;
            int start;
            Integer end = null;
            if (range.matches()) {
                path = range.group(1);
                start = Integer.parseInt(range.group(2));
                end = Integer.parseInt(range.group(3));
            } else if (line.matches()) {
                path = line.group(1);
                start = Integer.parseInt(line.group(2));
            } else {
                throw new CliFailure("--anchor is path:line or path:start:end (src/App.java:40:44), not '"
                        + SafeText.line(value) + "'. Nothing was sent.", CliFailure.USAGE);
            }
            if (path.isBlank() || start < 1 || (end != null && end < start)) {
                throw new CliFailure("--anchor needs a path and lines counted from 1, the end not before the start: '"
                        + SafeText.line(value) + "'. Nothing was sent.", CliFailure.USAGE);
            }
            ObjectNode node = SafeText.JSON.createObjectNode();
            node.put("path", path);
            node.put("lineStart", start);
            if (end != null) {
                node.put("lineEnd", end);
            }
            return node;
        }
    }

    // --- update --------------------------------------------------------------------------------

    @CommandLine.Command(name = "update", mixinStandardHelpOptions = true,
            description = {"Edit one of your comments in a release request's review thread.",
                    "Reads the payload, a JSON object such as {\"body\":\"...\"}, on stdin and sends it unchanged to "
                            + "PATCH /release/api/repositories/{repoId}/release-requests/{requestId}/threads/"
                            + "{threadId}/comments/{commentId}. Only the comment's author may edit it; anybody "
                            + "else gets HTTP 403. The edit counts as a new revision, which the others see as "
                            + "unread.",
                    "With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON schema "
                            + "from the service's OpenAPI document (/release/q/openapi) with the required fields "
                            + "named, and exits with 0."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  echo '{\"body\":\"Why is the timeout 60s here?\"}' | qits release-request --project qits "
                            + "comments update --request qits-ci-service-rr-12 --thread "
                            + "0193a1b2-0000-7000-8000-000000000001 --comment 0193a1b2-0000-7000-8000-000000000002",
                    "",
                    "- --thread and --comment are the full ids, as `comments --include-read -o json` shows them."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The comment is edited, or nothing was put in and the schema is printed.",
                    "1:The platform refused (for example not your comment, HTTP 403, a thread or comment it does "
                            + "not know, HTTP 404, or a payload it does not take, HTTP 400), cannot be reached, or "
                            + "its OpenAPI document does not describe the payload.",
                    "2:Used wrongly (for example a payload that is not a JSON object, or no --thread or "
                            + "--comment), not signed in, or the session ended."})
    @TuiCommand(input = Input.PAYLOAD)
    public static class UpdateCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ReleaseRequestCommentsCommand comments;

        @CommandLine.Option(names = "--thread", paramLabel = "<thread>",
                description = "The thread the comment is in (required unless nothing is put in): its id.")
        String thread;

        @CommandLine.Option(names = "--comment", paramLabel = "<comment>",
                description = "The comment to edit (required unless nothing is put in): its id.")
        String comment;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(comments.parent.options.output);
            ObjectNode payload = WorkPayload.read(context);
            if (payload == null) {
                comments.printSchema(context, json, ReleaseApi.THREAD_COMMENT);
                return 0;
            }
            String threadId = RepositoriesCommand.required(thread, "Name the thread: --thread <id>.");
            String commentId = RepositoriesCommand.required(comment, "Name the comment: --comment <id>.");
            Found found = comments.find(context);
            JsonNode answer = found.api().editThreadComment(found.repoId(), found.requestId(), threadId, commentId,
                    payload);
            if (json) {
                SafeJson.print(context.out(), answer);
                return 0;
            }
            JsonNode edited = unwrap(answer, "comment");
            String revision = text(edited, "revision");
            context.out().println("Edited comment " + SafeText.line(commentId) + " on thread "
                    + SafeText.line(threadId) + " of " + SafeText.line(found.name())
                    + (revision.isBlank() ? "" : " (revision " + SafeText.line(revision) + ")") + ".");
            return 0;
        }
    }

    // --- resolve, unresolve --------------------------------------------------------------------

    /** What resolve and unresolve share: the thread, and the one PUT. */
    abstract static class ResolvedCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        ReleaseRequestCommentsCommand comments;

        @CommandLine.Option(names = "--thread", paramLabel = "<thread>", required = true,
                description = "The thread: its id.")
        String thread;

        abstract boolean resolved();

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(comments.parent.options.output);
            if (thread.isBlank()) {
                throw new CliFailure("--thread must not be empty.", CliFailure.USAGE);
            }
            Found found = comments.find(context);
            JsonNode answer = found.api().setThreadResolved(found.repoId(), found.requestId(), thread.strip(),
                    resolved());
            if (json) {
                SafeJson.print(context.out(), answer);
                return 0;
            }
            context.out().println((resolved() ? "Resolved" : "Reopened") + " thread " + SafeText.line(thread.strip())
                    + " of " + SafeText.line(found.name()) + ".");
            printThread(context.out(), unwrap(answer, "thread"));
            return 0;
        }
    }

    @CommandLine.Command(name = "resolve", mixinStandardHelpOptions = true,
            description = {"Resolve a review thread of a release request, so it no longer holds the approval back.",
                    "Sends PUT /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/"
                            + "resolved with {\"resolved\":true} and prints the thread that comes back."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  qits release-request --project qits comments resolve --request qits-ci-service-rr-12 "
                            + "--thread 0193a1b2-0000-7000-8000-000000000001",
                    "",
                    "- A person, the request's project desk, or whoever started the thread may resolve it; "
                            + "anybody else gets HTTP 403."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand
    public static class ResolveCommand extends ResolvedCommand {

        @Override
        boolean resolved() {
            return true;
        }
    }

    @CommandLine.Command(name = "unresolve", mixinStandardHelpOptions = true,
            description = {"Reopen a resolved review thread of a release request; it holds the approval back again.",
                    "Sends PUT /release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/"
                            + "resolved with {\"resolved\":false} and prints the thread that comes back."},
            footerHeading = HelpText.EXAMPLES,
            footer = {
                    "  qits release-request --project qits comments unresolve --request qits-ci-service-rr-12 "
                            + "--thread 0193a1b2-0000-7000-8000-000000000001",
                    "",
                    "- A person, the request's project desk, or whoever started the thread may reopen it; "
                            + "anybody else gets HTTP 403."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand
    public static class UnresolveCommand extends ResolvedCommand {

        @Override
        boolean resolved() {
            return false;
        }
    }

    // --- printing ------------------------------------------------------------------------------

    /** The schema of the payload {@code POST}/{@code PATCH} {@code path} takes, from qits-release's document. */
    void printSchema(CliContext context, boolean json, String path) throws CliFailure, InterruptedException {
        String method = path.equals(ReleaseApi.THREAD_COMMENT) ? "PATCH" : "POST";
        ReleaseApi api = ReleaseApi.connect(context, releaseUrl);
        WorkPayload.printSchema(context, api::openApi, ReleaseApi.OPENAPI, "release service", json, method, path,
                List.of("application/json"));
    }

    /** {@code answer.<field>} when the service wraps it so, else the answer itself. */
    static JsonNode unwrap(JsonNode answer, String field) {
        return answer.has(field) && answer.get(field).isObject() ? answer.get(field) : answer;
    }

    /** One thread: its id, state and anchor on a line, then each comment, its body indented under it. */
    static void printThread(PrintStream out, JsonNode thread) {
        boolean resolved = thread.path("resolved").asBoolean(false);
        String by = text(thread, "resolvedBy");
        out.println("Thread " + SafeText.line(text(thread, "id")) + "  "
                + (resolved ? "resolved" + (by.isBlank() ? "" : " by " + SafeText.line(by)) : "open") + "  "
                + anchorText(thread.path("anchor")));
        thread.path("comments").forEach(comment -> {
            boolean edited = !text(comment, "editedAt").isBlank() || comment.path("revision").asInt(1) > 1;
            out.println("  " + Table.cell(text(comment, "author"), 80) + "  " + Table.time(text(comment, "createdAt"))
                    + (edited ? "  (edited)" : ""));
            WorkEntities.lines(out, "    ", text(comment, "body"));
        });
    }

    /** {@code path:start-end}, {@code (outdated)} after it when the lines changed since; or the request as a whole. */
    static String anchorText(JsonNode anchor) {
        if (anchor == null || !anchor.isObject()) {
            return "on the whole request";
        }
        String start = text(anchor, "lineStart");
        String end = text(anchor, "lineEnd");
        String lines = end.isBlank() || end.equals(start) ? start : start + "-" + end;
        return SafeText.line(text(anchor, "path")) + ":" + SafeText.line(lines)
                + (anchor.path("outdated").asBoolean(false) ? " (outdated)" : "");
    }
}
