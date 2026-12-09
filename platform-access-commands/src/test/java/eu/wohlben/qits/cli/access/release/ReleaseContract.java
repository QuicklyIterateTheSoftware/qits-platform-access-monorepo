package eu.wohlben.qits.cli.access.release;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.projects.ProjectsApi;
import eu.wohlben.qits.cli.access.projects.ReleaseShadowCommand;
import eu.wohlben.qits.pact.consumer.GoldenMasters;
import eu.wohlben.qits.pact.consumer.GoldenMasters.Operation;

import java.io.ByteArrayOutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.function.Consumer;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * <b>What the commands ask qits-release-service, and why</b> (qits-3639, qits-3548), through {@link
 * ReleaseApi}, written to {@code pacts/qits-platform-access-monorepo_qits-release-service.json}: the
 * rows whose state the golden masters hold, the others once they do.
 * <p>
 * <b>THE SERVICE PUBLISHES NO GOLDEN MASTERS YET</b> (qits-3669): its document is {@code
 * docs/planned/openapi.yml} until its routes have them, and its {@code .config/qits/release.yml}
 * declares no provider. Until it does, {@code src/test/resources/golden-masters-stand-in/qits-release/}
 * ({@link #MASTERS}) stands in for {@code eu.wohlben.qits:qits-release-golden-masters}, written by hand
 * from the service's Go views ({@code internal/requests/view.go}, {@code internal/checkout/views.go},
 * {@code internal/shadow/compare.go}) with the state names, ids and values of qits-landing-app's own
 * stand-in ({@code src/testing/release-golden-masters.ts}), so both consumers name the same provider
 * states. It records the two states of the shadow reads, {@value #GREEN} and {@value #FAILED}, and
 * nothing of the review threads. When the service records its golden masters, pin them in the root
 * pom, replace {@link #MASTERS} with {@code CliPact.of("qits-release-service", "qits-release")},
 * delete the stand-in and let the recordings win.
 * <p>
 * <b>{@code qits release-request shadow}</b> (qits-3548, epic qits-3367): the four reads the landing
 * app's shadow pages make (getReleaseRequest, getReleaseRequestStepLog, listShadowPairs,
 * getShadowSummary), so qits-ci's pact parity between the two consumers holds. These rows are live,
 * on the stand-in. Only what each command prints is bound, and only where the recording holds a value
 * in every element: a step's {@code detail}, a request's {@code release} and a gate's {@code detail}
 * are null there, so the commands read them where they are and no row binds them.
 * <p>
 * <b>{@code qits release-request comments}</b> (qits-3639):
 * it and its create, update, resolve and unresolve: each finds
 * the request on qits-release first, among the repository's requests ({@code
 * listRepositoryReleaseRequests}: of every state for {@code --request}, the open ones without) or
 * through the project ({@code getProjectReleaseRequest}, without {@code --repository}), then calls
 * its one thread door. The project and the repository are found on qits-projects and the githost
 * (their contracts' {@code PROJECT_SCOPED} rows).
 * <p>
 * The stand-in records none of their states, so every one of these rows is pending, in the states
 * it names: {@value #UNREAD} (a request with a thread holding a comment the caller has not read),
 * {@value #THREAD} (a request with an open thread the caller started, with a comment of the
 * caller's) and {@value #RESOLVED}.
 */
public final class ReleaseContract {

    static final String UNREAD = "a release request with an unread review thread";
    static final String THREAD = "a release request with an open review thread";
    static final String RESOLVED = "a release request with a resolved review thread";

    public static final String GREEN = "a mirrored release request with a green build";
    public static final String FAILED = "a mirrored release request whose build failed";

    static final String REQUESTS = "/release/api/repositories/{repoId}/release-requests";
    static final String THREADS = REQUESTS + "/{requestId}/threads";

    /** Every command that finds a request on qits-release before it calls a thread door. */
    static final List<String> COMMANDS = List.of("qits release-request comments",
            "qits release-request comments create", "qits release-request comments update",
            "qits release-request comments resolve", "qits release-request comments unresolve");

    /** The stand-in for qits-release's golden masters: see the class comment. */
    public static final GoldenMasters MASTERS = GoldenMasters.at("golden-masters-stand-in/qits-release/",
            "qits-release-service", "qits-release");

    private static final CliPact BASE = new CliPact(MASTERS, Map.of(), Map.of(), List.of());

    @FunctionalInterface
    interface Call {
        void run(ReleaseApi api, Map<String, String> params, Operation recorded) throws Exception;
    }

    private static CliRow.Call api(Call call) {
        return (url, recorded) -> call.run(new ReleaseApi(new PlatformClient(Reached.CREDENTIAL), url),
                recorded.params(), recorded);
    }

    private static String query(Operation recorded, String name) {
        List<String> values = recorded.query().get(name);
        return values == null || values.isEmpty() ? null : recorded.example(values.getFirst());
    }

    /** The lookup: each request's id, qualified id and state, of every state or the open ones as recorded. */
    private static final Call FIND_IN_REPOSITORY = (api, params, recorded) -> {
        JsonNode requests = api.releaseRequests(params.get("repoId"), query(recorded, "state")).path("requests");
        assertThat(requests).isNotEmpty().allSatisfy(r -> {
            assertThat(ProjectsApi.text(r, "id")).isNotBlank();
            assertThat(ProjectsApi.text(r, "qualifiedId")).isNotBlank();
            assertThat(ProjectsApi.text(r, "state")).isNotBlank();
        });
    };

    /** The lookup without --repository: the request's id, qualified id and repository. */
    private static final Call FIND_IN_PROJECT = (api, params, recorded) -> {
        JsonNode request = api.projectReleaseRequest(params.get("projectId"), params.get("ref")).path("request");
        assertThat(ProjectsApi.text(request, "id")).isNotBlank();
        assertThat(ProjectsApi.text(request, "qualifiedId")).isNotBlank();
        assertThat(ProjectsApi.text(request, "repoId")).isNotBlank();
    };

    /** The listing: each thread's id, state and anchor, each comment's author, time, revision and body. */
    private static final Call THREADS_LIST = (api, params, recorded) -> {
        JsonNode threads = api.threads(params.get("repoId"), params.get("requestId"),
                Boolean.parseBoolean(query(recorded, "includeRead"))).path("threads");
        assertThat(threads).isNotEmpty().allSatisfy(t -> {
            assertThat(ProjectsApi.text(t, "id")).isNotBlank();
            assertThat(t.path("resolved").isBoolean()).isTrue();
            assertThat(t.path("comments")).isNotEmpty().allSatisfy(c -> {
                assertThat(ProjectsApi.text(c, "author")).isNotBlank();
                assertThat(ProjectsApi.text(c, "body")).isNotBlank();
                assertThat(ProjectsApi.text(c, "createdAt")).isNotBlank();
            });
        });
    };

    private static final Call START = (api, params, recorded) ->
            assertThat(ProjectsApi.text(thread(api.startThread(params.get("repoId"), params.get("requestId"),
                    CliRow.exampleBody(recorded))), "id")).isNotBlank();

    private static final Call REPLY = (api, params, recorded) ->
            assertThat(ProjectsApi.text(comment(api.addThreadComment(params.get("repoId"), params.get("requestId"),
                    params.get("threadId"), CliRow.exampleBody(recorded))), "id")).isNotBlank();

    private static final Call EDIT = (api, params, recorded) -> {
        JsonNode comment = comment(api.editThreadComment(params.get("repoId"), params.get("requestId"),
                params.get("threadId"), params.get("commentId"), CliRow.exampleBody(recorded)));
        assertThat(ProjectsApi.text(comment, "id")).isEqualTo(params.get("commentId"));
        assertThat(comment.path("revision").isNumber()).isTrue();
    };

    private static Call resolve(boolean resolved) {
        return (api, params, recorded) -> {
            JsonNode thread = thread(api.setThreadResolved(params.get("repoId"), params.get("requestId"),
                    params.get("threadId"), resolved));
            assertThat(thread.path("resolved").asBoolean(!resolved)).isEqualTo(resolved);
        };
    }

    private static JsonNode thread(JsonNode answer) {
        return answer.has("thread") ? answer.get("thread") : answer;
    }

    private static JsonNode comment(JsonNode answer) {
        return answer.has("comment") ? answer.get("comment") : answer;
    }

    // --- qits release-request shadow (qits-3548) ---------------------------------------------------

    private static String printed(Consumer<PrintStream> print) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        print.accept(new PrintStream(bytes, true, StandardCharsets.UTF_8));
        return bytes.toString(StandardCharsets.UTF_8);
    }

    private static final Call ALL_PAIRS = (api, params, recorded) -> {
        JsonNode pairs = api.shadowPairs(null, null).path("pairs");
        assertThat(pairs).isNotEmpty();
        assertThat(printed(out -> ReleaseShadowCommand.printPairs(out, pairs))).startsWith("REPOSITORY")
                .contains(pairs.get(0).path("release").path("qualifiedId").asText());
    };

    private static final Call REPOSITORY_PAIRS = (api, params, recorded) -> {
        JsonNode pairs = api.shadowPairs(params.get("repoId"), null).path("pairs");
        assertThat(pairs).isNotEmpty().allSatisfy(p -> assertThat(p.path("repoId").asText()).isNotBlank());
        assertThat(printed(out -> ReleaseShadowCommand.printPairs(out, pairs))).contains("NO");
    };

    private static final Call SUMMARY = (api, params, recorded) -> {
        JsonNode summary = api.shadowSummary();
        assertThat(summary.path("pairs").asInt()).isPositive();
        assertThat(printed(out -> ReleaseShadowCommand.printSummary(out, summary))).contains("pairs", "qits-release");
    };

    private static final Call REQUEST = (api, params, recorded) -> {
        JsonNode answer = api.request(params.get("repoId"), params.get("requestId"));
        assertThat(answer.path("request").path("id").asText()).isEqualTo(params.get("requestId"));
        assertThat(printed(out -> ReleaseShadowCommand.printRequest(out, answer)))
                .contains("verdict", "GATE", "volume", "target", "WORKTREE", "STEP");
    };

    private static final Call STEP_LOG = (api, params, recorded) -> {
        JsonNode page = api.stepLog(params.get("repoId"), params.get("requestId"),
                Long.parseLong(params.get("stepRunId")), null);
        assertThat(page.path("stepRunId").asLong()).isEqualTo(Long.parseLong(params.get("stepRunId")));
        assertThat(printed(out -> ReleaseShadowCommand.printLog(out, page))).isNotBlank();
    };

    private static final List<String> PAIR = List.of("pairs[].repoId", "pairs[].repoName", "pairs[].openedAt",
            "pairs[].same", "pairs[].java.qualifiedId", "pairs[].java.verdict", "pairs[].java.secondsToVerdict",
            "pairs[].release.id", "pairs[].release.qualifiedId", "pairs[].release.state",
            "pairs[].release.buildState", "pairs[].release.verdict", "pairs[].release.secondsToVerdict");

    private static final List<String> SUMMARY_FIELDS = List.of("pairs", "bothVerdicts", "sameVerdict",
            "differentVerdict", "releaseFirst", "java.medianSecondsToVerdict", "java.meanSecondsToVerdict",
            "release.medianSecondsToVerdict", "release.meanSecondsToVerdict");

    private static final List<String> REQUEST_FIELDS = List.of("request.id", "request.qualifiedId", "request.state",
            "request.mergedSha", "request.createdAt", "request.updatedAt",
            "request.buildVerdict.sha", "request.buildVerdict.state", "request.buildVerdict.reason",
            "request.buildVerdict.updatedAt",
            "request.qualityGates[].kind", "request.qualityGates[].label", "request.qualityGates[].state",
            "checkout.volume.workKey", "checkout.volume.state", "checkout.volume.targetId",
            "checkout.volume.syncedSha", "checkout.volume.attempts",
            "checkout.worktrees[].id", "checkout.worktrees[].kind", "checkout.worktrees[].name",
            "checkout.worktrees[].branch", "checkout.worktrees[].generation", "checkout.worktrees[].sha",
            "checkout.worktrees[].state",
            "checkout.steps[].id", "checkout.steps[].worktreeId", "checkout.steps[].generation",
            "checkout.steps[].phase", "checkout.steps[].step", "checkout.steps[].state", "checkout.steps[].memoryMb",
            "checkout.steps[].targetId", "checkout.steps[].exitCode", "checkout.steps[].oomKilled",
            "checkout.steps[].startedAt", "checkout.steps[].finishedAt");

    private static List<CliRow> shadowRows() {
        return List.of(
                row("qits release-request shadow list", GREEN, "listShadowPairs", "shadowPairs", ALL_PAIRS)
                        .consumes(PAIR)
                        .anyLength("pairs"),
                row("qits release-request shadow list", FAILED, "listShadowPairs", "shadowPairs", REPOSITORY_PAIRS)
                        .consumes(PAIR)
                        .anyLength("pairs"),
                row("qits release-request shadow summary", GREEN, "getShadowSummary", "shadowSummary", SUMMARY)
                        .consumes(SUMMARY_FIELDS),
                row("qits release-request shadow show", GREEN, "getReleaseRequest", "request", REQUEST)
                        .consumes(REQUEST_FIELDS)
                        .anyLength("request.qualityGates", "checkout.worktrees", "checkout.steps"),
                row("qits release-request shadow step-log", FAILED, "getReleaseRequestStepLog", "stepLog", STEP_LOG)
                        .consumes("stepRunId", "text", "truncated", "next"));
    }

    static final List<CliRow> ROWS = rows();

    public static final CliPact CONTRACT = BASE.client(ReleaseApi.class)
            .excluded("ReleaseApi#openApi", "the served OpenAPI document (GET /release/q/openapi), which the payload"
                    + " commands read a request body's schema from: no operation of the provider, so no recording")
            .rows(ROWS);

    private static List<CliRow> rows() {
        List<CliRow> rows = new ArrayList<>();
        for (String command : COMMANDS) {
            rows.add(row(command, UNREAD, "listRepositoryReleaseRequests", "releaseRequests", FIND_IN_REPOSITORY)
                    .consumes("requests[].id", "requests[].qualifiedId", "requests[].state")
                    .request("GET " + REQUESTS + "?state=all"));
            rows.add(row(command, UNREAD, "getProjectReleaseRequest", "projectReleaseRequest", FIND_IN_PROJECT)
                    .consumes("request.id", "request.qualifiedId", "request.repoId")
                    .request("GET /release/api/projects/{projectId}/release-requests/{ref}"));
        }
        List<String> thread = List.of("threads[].id", "threads[].resolved", "threads[].resolvedBy",
                "threads[].anchor.path", "threads[].anchor.lineStart", "threads[].anchor.lineEnd",
                "threads[].anchor.outdated", "threads[].comments[].author", "threads[].comments[].createdAt",
                "threads[].comments[].editedAt", "threads[].comments[].revision", "threads[].comments[].body");
        rows.add(row("qits release-request comments", UNREAD, "listReleaseRequestThreads", "threads", THREADS_LIST)
                .consumes(held(UNREAD, "listReleaseRequestThreads", thread))
                .request("GET " + THREADS + "?includeRead=false"));
        rows.add(row("qits release-request comments create", THREAD, "startReleaseRequestThread", "startThread",
                START).consumes("thread.id")
                .request("POST " + THREADS));
        rows.add(row("qits release-request comments create", THREAD, "addReleaseRequestThreadComment",
                "addThreadComment", REPLY).consumes("comment.id")
                .request("POST " + THREADS + "/{threadId}/comments"));
        rows.add(row("qits release-request comments update", THREAD, "editReleaseRequestThreadComment",
                "editThreadComment", EDIT).consumes("comment.id", "comment.revision")
                .request("PATCH " + THREADS + "/{threadId}/comments/{commentId}"));
        rows.add(row("qits release-request comments resolve", THREAD, "setReleaseRequestThreadResolved",
                "setThreadResolved", resolve(true)).consumes(threadAnswer())
                .request("PUT " + THREADS + "/{threadId}/resolved"));
        rows.add(row("qits release-request comments unresolve", RESOLVED, "setReleaseRequestThreadResolved",
                "setThreadResolved", resolve(false)).consumes(threadAnswer())
                .request("PUT " + THREADS + "/{threadId}/resolved"));
        rows.addAll(shadowRows());
        return List.copyOf(rows);
    }

    /** What resolve and unresolve print of the thread that comes back. */
    private static List<String> threadAnswer() {
        return List.of("thread.id", "thread.resolved");
    }

    private static CliRow row(String command, String state, String operationId, String method, Call call) {
        return CliRow.of(command, state, operationId, "ReleaseApi#" + method, api(call));
    }

    /** The paths the recording holds: the command reads the others only where the service sends them. */
    private static List<String> held(String state, String operationId, List<String> paths) {
        return BASE.held(state, operationId, paths);
    }

    private ReleaseContract() {
    }
}
