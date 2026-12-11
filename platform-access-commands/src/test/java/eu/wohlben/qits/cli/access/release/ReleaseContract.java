package eu.wohlben.qits.cli.access.release;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.projects.ProjectsApi;
import eu.wohlben.qits.cli.access.projects.ReleaseRequestRefs;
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
import java.util.stream.Stream;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * <b>What the commands ask qits-release-service, and why</b> (qits-3639, qits-3548), through {@link
 * ReleaseApi}, written to {@code pacts/qits-platform-access-monorepo_qits-release-service.json}: the
 * rows whose state the golden masters hold, the others once they do.
 * <p>
 * The answers are the service's own recordings, {@code eu.wohlben.qits:qits-release-golden-masters}
 * pinned by {@code qits.release-golden-masters.version} in the root pom (qits-3669). They replaced the
 * hand-written stand-in the shadow rows were first built on, and with it its one assumption the
 * service never answers: a green verdict's {@code reason} is null, not a string.
 * <p>
 * <b>{@code qits release-request shadow}</b> (qits-3548, epic qits-3367): the four reads the landing
 * app's shadow pages make (getReleaseRequest, getReleaseRequestStepLog, listShadowPairs,
 * getShadowSummary), so qits-ci's pact parity between the two consumers holds. {@code shadow list}
 * without {@code --repository} reads the whole run ({@code listShadowPairs} with no {@code repoId}),
 * which the service records in its own states, {@value #RUN_GREEN}; with it, the repository's pairs,
 * recorded in {@value #FAILED}. Only what each command prints is bound, and only where the recording
 * holds a value in every element: a step's {@code detail}, a verdict's {@code reason}, a request's
 * {@code detail} and {@code release} are null there, so the commands read them where they are and no
 * row binds them.
 * <p>
 * <b>{@code qits release-request comments}</b> (qits-3639):
 * it and its create, update, resolve and unresolve: each finds
 * the request on qits-release first, among the repository's open requests ({@code
 * listRepositoryReleaseRequests}) or through the project ({@code getProjectReleaseRequest}, without
 * {@code --repository}), both in {@value #FOLDED}, then calls its one thread door: start in {@value
 * #FOLDED}, the others in {@value #THREAD}. The thread doors answer the thread or the comment itself,
 * unwrapped. The project and the repository are found on qits-projects and the githost (their
 * contracts' {@code PROJECT_SCOPED} rows). Unresolve's door is recorded in {@value #RESOLVED}: the
 * service reopens the thread and answers it with {@code resolved} false (qits-3716).
 */
public final class ReleaseContract {

    static final String BRANCH = "a repository with a branch to release";
    static final String FOLDED = "a folded release request with two branches";
    static final String PROJECT_FINAL = "a project with a finalized release request";
    static final String APPROVAL = "a release request waiting for approval by a person";
    static final String BUMP = "a release request carrying a dependency bump";
    static final String UPSTREAM_HELD = "a release request held by an upstream request";
    static final String THREAD = "a release request with a review thread";
    static final String RESOLVED = "a release request with a resolved review thread";

    public static final String GREEN = "a mirrored release request with a green build";
    public static final String FAILED = "a mirrored release request whose build failed";
    /** The whole run's pairs, {@code listShadowPairs} without {@code repoId}: {@value #GREEN} as the run sees it. */
    public static final String RUN_GREEN = "a shadow run with a mirrored release request with a green build";

    static final String REQUESTS = "/release/api/repositories/{repoId}/release-requests";
    static final String THREADS = REQUESTS + "/{requestId}/threads";

    /** Every command that finds a request on qits-release before it calls a thread door. */
    static final List<String> COMMANDS = List.of("qits release-request comments",
            "qits release-request comments create", "qits release-request comments update",
            "qits release-request comments resolve", "qits release-request comments unresolve");

    /** Every command that finds a release request among the repository's requests. */
    static final List<String> REQUEST_SCOPED = List.of("qits release-request join", "qits release-request move",
            "qits release-request withdraw", "qits release-request regenerate", "qits release-request override",
            "qits release-request rerun", "qits release-request hold-deploy", "qits release-request dependencies",
            "qits maintenance automations", "qits maintenance automation run");

    static final List<String> REQUEST_VIEW = List.of("id", "qualifiedId", "repoName", "state",
            "featureFreeze.features", "featureFreeze.threshold", "featureFreeze.frozen", "featureFreeze.source",
            "priority", "participants", "approvalState", "mergedSha", "version", "detail", "createdAt", "updatedAt",
            "qualityGates[].kind", "qualityGates[].position", "qualityGates[].state", "qualityGates[].detail",
            "qualityGates[].checks[].name", "qualityGates[].checks[].state", "qualityGates[].checks[].detail",
            "sources[].kind", "sources[].name", "sources[].ref", "sources[].implicit", "sources[].feature",
            "sources[].explicitJoin", "sources[].priority", "sources[].addedBy", "sourceMoves[].branch",
            "sourceMoves[].fromQualifiedId", "sourceMoves[].toQualifiedId", "sourceMoves[].movedBy",
            "sourceMoves[].reason", "sourceMoves[].movedAt");

    static final List<String> DEPLOY_HOLD = List.of("deployHold", "deployHoldBy", "deployHoldAt", "deployHoldReason");
    static final List<String> FREEZE = List.of("requests[].featureFreeze.features",
            "requests[].featureFreeze.threshold", "requests[].featureFreeze.frozen",
            "requests[].featureFreeze.source");
    static final List<String> ITEMS = List.of("requests[].sources[].name");
    static final String[] LIST_OPEN_ENDED = {"requests[].sources"};
    static final List<String> REQUEST_OPEN_ENDED = List.of("qualityGates", "qualityGates[].checks", "participants");
    static final List<String> BRANCH_DELIVERIES_FIELDS = List.of("everywhere", "deliveries[].repository",
            "deliveries[].repoId", "deliveries[].step", "deliveries[].qualifiedId");
    static final List<String> DEPENDENCY_CHANGES_FIELDS = List.of("dependencies[].manifestPath", "dependencies[].name",
            "dependencies[].from", "dependencies[].to", "dependencies[].versions[].version",
            "dependencies[].versions[].releaseRequestQualifiedId", "dependencies[].versions[].ticketsRead",
            "dependencies[].versions[].tickets[].qualifiedId", "detail");

    private static final CliPact BASE = CliPact.of("qits-release-service", "qits-release");

    /** qits-release's golden masters, for the command tests that answer with them. */
    public static final GoldenMasters MASTERS = BASE.masters();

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

    private static JsonNode body(Operation recorded) {
        return CliRow.exampleBody(recorded);
    }

    private static String segmentAfter(Operation recorded, String marker) {
        String path = recorded.examplePath();
        String rest = path.substring(path.indexOf(marker) + marker.length());
        int end = rest.indexOf('/');
        return end < 0 ? rest : rest.substring(0, end);
    }

    private static void assertRequest(JsonNode request) {
        assertThat(ReleaseRequestRefs.name(request)).isNotBlank();
        assertThat(ProjectsApi.text(request, "state")).isNotBlank();
        assertThat(request.path("sources")).isNotEmpty();
    }

    private static final Call PROJECT_RELEASE_REQUESTS = (api, params, recorded) -> {
        JsonNode requests = api.projectReleaseRequests(params.get("projectId"), query(recorded, "state"))
                .path("requests");
        assertThat(requests).isNotEmpty().allSatisfy(r -> {
            assertThat(ProjectsApi.text(r, "id")).isNotBlank();
            assertThat(ProjectsApi.text(r, "repoName")).isNotBlank();
            assertThat(ProjectsApi.text(r, "state")).isNotBlank();
            assertThat(ProjectsApi.text(r, "updatedAt")).isNotBlank();
        });
    };

    private static final Call CREATE_REQUEST = (api, params, recorded) -> {
        JsonNode b = body(recorded);
        String priority = b.hasNonNull("priority") ? b.path("priority").asText() : null;
        assertRequest(api.createReleaseRequest(params.get("repoId"), b.path("branch").asText(), priority)
                .path("request"));
    };

    private static final Call JOIN_REQUEST = (api, params, recorded) -> {
        JsonNode b = body(recorded);
        String priority = b.hasNonNull("priority") ? b.path("priority").asText() : null;
        assertRequest(api.joinReleaseRequest(params.get("repoId"), params.get("requestId"),
                b.path("branch").asText(), priority).path("request"));
    };

    private static final Call WITHDRAW = (api, params, recorded) -> {
        JsonNode b = body(recorded);
        String reason = b.hasNonNull("reason") ? b.path("reason").asText() : null;
        assertRequest(api.withdrawReleaseRequest(params.get("repoId"), params.get("requestId"), reason)
                .path("request"));
    };

    private static final Call MOVE = (api, params, recorded) -> {
        JsonNode b = body(recorded);
        JsonNode moved = api.moveReleaseRequestSource(params.get("repoId"), params.get("requestId"),
                b.path("branch").asText(), b.path("reason").asText());
        assertRequest(moved.path("from"));
        assertRequest(moved.path("to"));
    };

    private static final Call APPROVE = (api, params, recorded) -> {
        JsonNode b = body(recorded);
        String note = b.hasNonNull("note") ? b.path("note").asText() : null;
        JsonNode request = api.approveReleaseRequest(params.get("repoId"), params.get("requestId"),
                b.path("mergedSha").asText(), note).path("request");
        assertRequest(request);
        assertThat(ProjectsApi.text(request, "approvalState")).isEqualTo("APPROVED");
    };

    private static final Call DECLINE = (api, params, recorded) -> {
        JsonNode b = body(recorded);
        String note = b.hasNonNull("note") ? b.path("note").asText() : null;
        JsonNode request = api.declineReleaseRequest(params.get("repoId"), params.get("requestId"),
                b.path("mergedSha").asText(), note).path("request");
        assertRequest(request);
        assertThat(ProjectsApi.text(request, "approvalState")).isEqualTo("DECLINED");
        assertThat(ProjectsApi.text(request, "state")).isEqualTo("REJECTED");
    };

    private static final Call OVERRIDE_UPSTREAM = (api, params, recorded) -> {
        JsonNode b = body(recorded);
        String note = b.hasNonNull("note") ? b.path("note").asText() : null;
        assertRequest(api.overrideReleaseRequestUpstream(params.get("repoId"), params.get("requestId"),
                b.path("upstreamRequestId").asText(), note).path("request"));
    };

    private static final Call REGENERATE = (api, params, recorded) -> {
        JsonNode run = api.rerunReleaseRequestAutomation(params.get("repoId"), params.get("requestId"),
                segmentAfter(recorded, "/automations/"));
        assertThat(ProjectsApi.text(run, "id")).isNotBlank();
    };

    private static final Call RERUN_PHASE = (api, params, recorded) -> assertRequest(api.rerunReleasePipelinePhase(
            params.get("repoId"), params.get("requestId"), segmentAfter(recorded, "/pipeline/")).path("request"));

    private static final Call HOLD_DEPLOY = (api, params, recorded) -> {
        JsonNode b = body(recorded);
        boolean hold = b.path("hold").asBoolean();
        String reason = b.hasNonNull("reason") ? b.path("reason").asText() : null;
        JsonNode held = api.setReleaseRequestDeployHold(params.get("repoId"), params.get("requestId"), hold, reason)
                .path("request");
        assertRequest(held);
        assertThat(held.path("deployHold").asBoolean()).isEqualTo(hold);
        assertThat(ProjectsApi.text(held, "deployHoldBy")).isNotBlank();
    };

    private static final Call DEPENDENCY_CHANGES = (api, params, recorded) -> {
        JsonNode answer = api.releaseRequestDependencyChanges(params.get("repoId"), params.get("requestId"));
        assertThat(answer.path("dependencies")).isNotEmpty().allSatisfy(d -> {
            assertThat(ProjectsApi.text(d, "manifestPath")).isNotBlank();
            assertThat(ProjectsApi.text(d, "name")).isNotBlank();
            assertThat(ProjectsApi.text(d, "from")).isNotBlank();
            assertThat(ProjectsApi.text(d, "to")).isNotBlank();
        });
    };

    private static final Call RELEASE_COMMITS = (api, params, recorded) -> {
        JsonNode commits = api.releaseRequestCommits(params.get("repoId"), params.get("requestId")).path("commits");
        assertThat(commits).isNotEmpty().allSatisfy(c -> {
            assertThat(c.path("fold").isBoolean()).isTrue();
            assertThat(ProjectsApi.text(c, "shortHash")).isNotBlank();
            assertThat(ProjectsApi.text(c, "message")).isNotBlank();
            assertThat(ProjectsApi.text(c, "author")).isNotBlank();
        });
    };

    private static final Call BRANCH_DELIVERIES = (api, params, recorded) -> {
        JsonNode answer = api.branchDeliveries(query(recorded, "branch"), null, null);
        assertThat(ProjectsApi.text(answer, "everywhere")).isNotBlank();
        assertThat(answer.path("deliveries")).isNotEmpty().allSatisfy(d -> {
            assertThat(ProjectsApi.text(d, "repository")).isNotBlank();
            assertThat(ProjectsApi.text(d, "repoId")).isNotBlank();
            assertThat(ProjectsApi.text(d, "step")).isNotBlank();
            assertThat(ProjectsApi.text(d, "qualifiedId")).isNotBlank();
        });
    };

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
        JsonNode request = api.projectReleaseRequest(params.get("projectId"), params.get("qualifiedId")).path("request");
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
            "request.buildVerdict.sha", "request.buildVerdict.state", "request.buildVerdict.updatedAt",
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
                row("qits release-request shadow list", RUN_GREEN, "listShadowPairs", "shadowPairs", ALL_PAIRS)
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
            rows.add(row(command, FOLDED, "listRepositoryReleaseRequests", "releaseRequests", FIND_IN_REPOSITORY)
                    .consumes("requests[].id", "requests[].qualifiedId", "requests[].state"));
            rows.add(row(command, FOLDED, "getProjectReleaseRequest", "projectReleaseRequest", FIND_IN_PROJECT)
                    .consumes("request.id", "request.qualifiedId", "request.repoId"));
        }
        List<String> thread = List.of("threads[].id", "threads[].resolved", "threads[].resolvedBy",
                "threads[].anchor.path", "threads[].anchor.lineStart", "threads[].anchor.lineEnd",
                "threads[].anchor.outdated", "threads[].comments[].author", "threads[].comments[].createdAt",
                "threads[].comments[].editedAt", "threads[].comments[].revision", "threads[].comments[].body");
        rows.add(row("qits release-request comments", THREAD, "listReleaseRequestThreads", "threads", THREADS_LIST)
                .consumes(held(THREAD, "listReleaseRequestThreads", thread)));
        rows.add(row("qits release-request comments create", FOLDED, "startReleaseRequestThread", "startThread",
                START).consumes("id"));
        rows.add(row("qits release-request comments create", THREAD, "addReleaseRequestThreadComment",
                "addThreadComment", REPLY).consumes("id"));
        rows.add(row("qits release-request comments update", THREAD, "editReleaseRequestThreadComment",
                "editThreadComment", EDIT).consumes("id", "revision"));
        rows.add(row("qits release-request comments resolve", THREAD, "setReleaseRequestThreadResolved",
                "setThreadResolved", resolve(true)).consumes(threadAnswer()));
        rows.add(row("qits release-request comments unresolve", RESOLVED, "setReleaseRequestThreadResolved",
                "setThreadResolved", resolve(false)).consumes(threadAnswer())
                .request("PUT " + THREADS + "/{threadId}/resolved"));
        // qits release-request lifecycle & reads (qits-3381)
        rows.add(row("qits release-request list", PROJECT_FINAL, "listProjectReleaseRequests",
                "projectReleaseRequests", PROJECT_RELEASE_REQUESTS).consumes(held(PROJECT_FINAL,
                "listProjectReleaseRequests", concat(List.of("requests[].id", "requests[].qualifiedId",
                        "requests[].repoName", "requests[].state", "requests[].approvalState", "requests[].priority",
                        "requests[].version", "requests[].updatedAt"), ITEMS, FREEZE)))
                .anyLength(LIST_OPEN_ENDED));
        rows.add(row("qits release-request list", FOLDED, "listRepositoryReleaseRequests", "releaseRequests",
                FIND_IN_REPOSITORY).consumes(held(FOLDED, "listRepositoryReleaseRequests",
                concat(List.of("requests[].id", "requests[].qualifiedId", "requests[].state",
                        "requests[].priority", "requests[].version", "requests[].updatedAt"), ITEMS, FREEZE)))
                .anyLength(LIST_OPEN_ENDED));
        REQUEST_SCOPED.forEach(c -> rows.add(row(c, FOLDED, "listRepositoryReleaseRequests",
                "releaseRequests", FIND_IN_REPOSITORY).consumes("requests[].id", "requests[].qualifiedId",
                "requests[].state")));
        rows.add(row("qits release-request create", BRANCH, "createReleaseRequest", "createReleaseRequest",
                CREATE_REQUEST).consumes(held(BRANCH, "createReleaseRequest", prefixed("request.", REQUEST_VIEW)))
                .anyLength(openEndedRequest()));
        rows.add(row("qits release-request join", FOLDED, "addReleaseRequestSource", "joinReleaseRequest",
                JOIN_REQUEST).consumes(held(FOLDED, "addReleaseRequestSource", prefixed("request.", REQUEST_VIEW)))
                .anyLength(openEndedRequest()));
        rows.add(row("qits release-request move", FOLDED, "moveReleaseRequestSource", "moveReleaseRequestSource",
                MOVE).consumes(held(FOLDED, "moveReleaseRequestSource",
                        concat(prefixed("from.", REQUEST_VIEW), prefixed("to.", REQUEST_VIEW))))
                .anyLength(openEndedMove()));
        rows.add(row("qits release-request withdraw", FOLDED, "withdrawReleaseRequest", "withdrawReleaseRequest",
                WITHDRAW).consumes(held(FOLDED, "withdrawReleaseRequest", prefixed("request.", REQUEST_VIEW)))
                .anyLength(openEndedRequest()));
        for (String command : List.of("qits release-request approve", "qits release-request decline")) {
            rows.add(row(command, FOLDED, "getProjectReleaseRequest", "projectReleaseRequest", FIND_IN_PROJECT)
                    .consumes("request.id", "request.qualifiedId", "request.repoId", "request.mergedSha"));
        }
        rows.add(row("qits release-request approve", APPROVAL, "approveReleaseRequest", "approveReleaseRequest",
                APPROVE).consumes(held(APPROVAL, "approveReleaseRequest", prefixed("request.", REQUEST_VIEW)))
                .anyLength(openEndedRequest()));
        rows.add(row("qits release-request decline", APPROVAL, "declineReleaseRequest", "declineReleaseRequest",
                DECLINE).consumes(held(APPROVAL, "declineReleaseRequest", prefixed("request.", REQUEST_VIEW)))
                .anyLength(openEndedRequest()));
        rows.add(row("qits release-request regenerate", BUMP, "rerunReleaseRequestAutomation",
                "rerunReleaseRequestAutomation", REGENERATE).consumes("id"));
        rows.add(row("qits release-request override", UPSTREAM_HELD, "overrideReleaseRequestUpstream",
                "overrideReleaseRequestUpstream", OVERRIDE_UPSTREAM)
                .consumes(held(UPSTREAM_HELD, "overrideReleaseRequestUpstream", prefixed("request.", REQUEST_VIEW)))
                .anyLength(openEndedRequest()));
        rows.add(row("qits release-request rerun", FAILED, "rerunReleasePipelinePhase", "rerunReleasePipelinePhase",
                RERUN_PHASE).consumes(held(FAILED, "rerunReleasePipelinePhase", prefixed("request.", REQUEST_VIEW)))
                .anyLength(openEndedRequest()));
        rows.add(row("qits release-request hold-deploy", FOLDED, "setReleaseRequestDeployHold",
                "setReleaseRequestDeployHold", HOLD_DEPLOY)
                .consumes(held(FOLDED, "setReleaseRequestDeployHold",
                        prefixed("request.", concat(REQUEST_VIEW, DEPLOY_HOLD))))
                .anyLength(openEndedRequest()));
        rows.add(row("qits release-request dependencies", BUMP, "listReleaseRequestDependencyChanges",
                "releaseRequestDependencyChanges", DEPENDENCY_CHANGES)
                .consumes(held(BUMP, "listReleaseRequestDependencyChanges", DEPENDENCY_CHANGES_FIELDS)));
        rows.add(row("qits tui", FOLDED, "listRepositoryReleaseRequests", "releaseRequests", FIND_IN_REPOSITORY)
                .consumes(held(FOLDED, "listRepositoryReleaseRequests", concat(List.of("requests[].id",
                        "requests[].qualifiedId", "requests[].state"), ITEMS)))
                .anyLength(LIST_OPEN_ENDED));
        rows.add(row("qits artifacts publish changelog", FOLDED, "listReleaseRequestCommits", "releaseRequestCommits",
                RELEASE_COMMITS).consumes("commits[].fold", "commits[].shortHash", "commits[].message",
                "commits[].author"));
        rows.add(row("qits artifacts publish changelog", FOLDED, "listRepositoryReleaseRequests", "releaseRequests",
                FIND_IN_REPOSITORY).consumes("requests[].id", "requests[].qualifiedId", "requests[].state"));
        rows.add(row("qits worktree", FOLDED, "getBranchDeliveries", "branchDeliveries", BRANCH_DELIVERIES)
                .consumes(held(FOLDED, "getBranchDeliveries", BRANCH_DELIVERIES_FIELDS))
                .anyLength("deliveries"));
        rows.addAll(shadowRows());
        return List.copyOf(rows);
    }

    private static List<String> prefixed(String prefix, List<String> paths) {
        return paths.stream().map(p -> prefix + p).toList();
    }

    @SafeVarargs
    private static List<String> concat(List<String>... lists) {
        return Stream.of(lists).flatMap(List::stream).toList();
    }

    private static String[] openEndedRequest() {
        return prefixed("request.", REQUEST_OPEN_ENDED).toArray(String[]::new);
    }

    private static String[] openEndedMove() {
        return Stream.of("from.", "to.")
                .flatMap(side -> Stream.concat(REQUEST_OPEN_ENDED.stream(), Stream.of("sourceMoves"))
                        .map(p -> side + p))
                .toArray(String[]::new);
    }

    /** What resolve and unresolve print of the thread that comes back. */
    private static List<String> threadAnswer() {
        return List.of("id", "resolved");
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
