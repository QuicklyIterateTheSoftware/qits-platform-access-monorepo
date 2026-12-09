package eu.wohlben.qits.cli.access.release;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.projects.ProjectsApi;
import eu.wohlben.qits.pact.consumer.GoldenMasters.Operation;

import java.util.ArrayList;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * <b>What the commands ask qits-release-service, and why</b> (qits-3639), through {@link ReleaseApi},
 * written to {@code pacts/qits-platform-access-monorepo_qits-release-service.json} once the provider
 * records the states.
 * <p>
 * {@code qits release-request comments} and its create, update, resolve and unresolve: each finds
 * the request on qits-release first, among the repository's requests ({@code
 * listRepositoryReleaseRequests}: of every state for {@code --request}, the open ones without) or
 * through the project ({@code getProjectReleaseRequest}, without {@code --repository}), then calls
 * its one thread door. The project and the repository are found on qits-projects and the githost
 * (their contracts' {@code PROJECT_SCOPED} rows).
 * <p>
 * qits-release-service publishes no golden masters yet, so every row is pending, in the states it
 * names: {@value #UNREAD} (a request with a thread holding a comment the caller has not read),
 * {@value #THREAD} (a request with an open thread the caller started, with a comment of the
 * caller's) and {@value #RESOLVED}.
 */
public final class ReleaseContract {

    static final String UNREAD = "a release request with an unread review thread";
    static final String THREAD = "a release request with an open review thread";
    static final String RESOLVED = "a release request with a resolved review thread";

    static final String REQUESTS = "/release/api/repositories/{repoId}/release-requests";
    static final String THREADS = REQUESTS + "/{requestId}/threads";

    /** Every command that finds a request on qits-release before it calls a thread door. */
    static final List<String> COMMANDS = List.of("qits release-request comments",
            "qits release-request comments create", "qits release-request comments update",
            "qits release-request comments resolve", "qits release-request comments unresolve");

    private static final CliPact BASE = CliPact.of("qits-release-service", "qits-release");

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
