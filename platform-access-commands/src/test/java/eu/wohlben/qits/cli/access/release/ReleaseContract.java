package eu.wohlben.qits.cli.access.release;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.projects.ProjectsApi;
import eu.wohlben.qits.cli.access.projects.ReleaseRequestRefs;
import eu.wohlben.qits.cli.access.signingkeys.SigningKeysRows;
import eu.wohlben.qits.pact.consumer.GoldenMasters.Operation;

import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.stream.Stream;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/**
 * <b>What the commands ask qits-release-service, and why</b> (qits-3639, qits-3381), through {@link
 * ReleaseApi}, written to {@code pacts/qits-platform-access-monorepo_qits-release-service.json}.
 * <p>
 * The answers are the service's own recordings, {@code eu.wohlben.qits:qits-release-golden-masters}
 * pinned by {@code qits.release-golden-masters.version} in the root pom (qits-3669).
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

    static final String FAILED = "a mirrored release request whose build failed";
    static final String STEPS = "a project with steps running, next and waiting";
    static final String PREPARER_BUSY = "a release preparer with a command running and one waiting";
    static final String PREPARER_IDLE = "an idle release preparer and one whose target is gone";
    static final String MEMORY = "a mirrored release request waiting for release memory";
    static final String FOLDED_AGAIN = "a release request folded again after its release failed";

    // qits-3721: CLI/landing parity, its report and its actions.
    static final String PARITY = "a project whose mirrored apps released parity reports";
    static final String PARITY_NO_REPORT = "a release request whose fold has no parity report";
    static final String PARITY_TICKET_FILED = "a parity entry whose add ticket is filed";
    static final String PARITY_IGNORED = "a parity entry its lacking app already ignores";
    static final String PARITY_AGENT_IGNORES = "a parity entry an agent asks to ignore";

    /**
     * What both parity tables read of an entry. {@code introduction} is absent where its commit could
     * not be traced, which the recordings never are; the command reads a missing one as a dash.
     */
    static final List<String> PARITY_ENTRY = List.of("provider", "operationId", "madeBy", "lackedBy", "status",
            "reason", "introduction.shortSha", "introduction.tickets");

    /**
     * What ticket and ignore print of the action row. {@code ticket} (null for an ignore) and {@code
     * branch}, {@code commit}, {@code request}, {@code reason} (null for add and remove) are read but
     * not bound: each is null in the other kind's rows.
     */
    static final List<String> PARITY_ACTION = List.of("kind", "state", "actor", "at");

    /**
     * What `qits release-request builds` reads of each fold (qits-3979). It also prints a fold's
     * release (version, stage, attempts, detail), but {@code folds[].release} is null on a fold that
     * has not released (the recording's current fold), and qits-pact-consumer cannot yet express an
     * object that is null in some elements; the release fields stay unbound until it can, and the
     * command reads a missing release as none.
     */
    static final List<String> BUILDS_FIELDS = List.of("folds[].foldSha", "folds[].current", "folds[].foldedAt",
            "folds[].buildVerdict.state", "folds[].buildVerdict.reason", "folds[].phases[].phase",
            "folds[].phases[].state", "folds[].pipelines[].id", "folds[].pipelines[].worktreeKind",
            "folds[].pipelines[].worktreeName", "folds[].pipelines[].worktreeLabel",
            "folds[].pipelines[].generation", "folds[].pipelines[].sha", "folds[].pipelines[].createdAt",
            "folds[].pipelines[].jobs[].steps[].step", "folds[].pipelines[].jobs[].steps[].state");

    /**
     * The fields of {@link #BUILDS_FIELDS} the service may send null: a fold with no verdict yet, a
     * verdict with no reason, a fold whose record is gone.
     */
    static final List<String> BUILDS_NULLABLE = List.of("folds[].foldedAt", "folds[].buildVerdict.state",
            "folds[].buildVerdict.reason");

    /** What the step table and the step view read of a step row (qits-3953). */
    static final List<String> STEP_VIEW = List.of("id", "requestId", "requestQualifiedId", "requestState", "repoId",
            "repository", "worktreeKind", "worktree", "jobId", "place", "generation", "position", "phase", "step", "owner", "sha",
            "state", "attempt", "queue.group", "queue.position", "queue.reason", "queue.predictedStartAt",
            "queue.predictedFinishAt", "targetId", "targetName", "memoryMb", "memoryHeldMb", "exitCode", "oomKilled",
            "failure", "detail", "queuedAt", "startedAt", "finishedAt", "durationSeconds", "expectedSeconds",
            "logPath");

    /** The fields of a step row that are null while the step has not got that far. */
    static final List<String> STEP_NULLABLE = List.of("jobId", "place", "queue.position", "queue.reason", "queue.predictedStartAt",
            "queue.predictedFinishAt", "targetId", "targetName", "memoryMb", "exitCode", "oomKilled", "failure",
            "detail", "startedAt", "finishedAt", "durationSeconds", "expectedSeconds");

    /** What {@code preparers} reads of a preparer, and of each command that runs or waits there (qits-4253). */
    static final List<String> PREPARER_VIEW = List.of("targetId", "targetName", "state", "detail", "memoryHeldMb",
            "memoryAskedMb", "memoryLimitMb");
    static final List<String> PREPARER_COMMAND = List.of("requestQualifiedId", "phase", "step", "state", "startedAt");

    /** The fields of a preparer that are null for one whose target is gone, or that waits for nothing. */
    static final List<String> PREPARER_NULLABLE = List.of("targetName", "detail", "memoryLimitMb");

    /** What the release request lists read of a request's place in the queue (qits-3953). */
    static final List<String> QUEUE = List.of("requests[].queue.group", "requests[].queue.position",
            "requests[].queue.reason", "requests[].queue.predictedFinishAt");

    /**
     * What the release request lists read of where a request runs and what it does there (qits-3961):
     * its node, its container's memory, and the step it runs or what it waits for.
     */
    static final List<String> PLACEMENT = List.of("requests[].placement.targetId", "requests[].placement.node",
            "requests[].placement.memoryMb", "requests[].placement.requestedMb", "requests[].placement.phase",
            "requests[].placement.step", "requests[].placement.since", "requests[].placement.wait",
            "requests[].placement.waitNode", "requests[].placement.detail");

    /** The fields of {@link #PLACEMENT} that are null where a request does not have that (now): all of them. */
    static final List<String> PLACEMENT_NULLABLE = PLACEMENT;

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
            "qits release-request builds", "qits release-request relocate", "qits release-request parity");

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

    /** The steps, each with its id, request, state and queue group; the counts of each group. */
    private static final Call PROJECT_STEPS = (api, params, recorded) -> {
        String limit = query(recorded, "limit");
        JsonNode answer = api.projectSteps(params.get("projectId"), query(recorded, "state"),
                query(recorded, "repository"), query(recorded, "request"),
                limit == null ? null : Integer.valueOf(limit));
        assertThat(answer.path("steps")).isNotEmpty().allSatisfy(ReleaseContract::assertStep);
        assertThat(answer.path("counts").path("running").isNumber()).isTrue();
    };

    /** The completion list: each step's id, request, phase, step, state and queue group. */
    private static final Call STEP_CHOICES = (api, params, recorded) -> {
        String limit = query(recorded, "limit");
        JsonNode steps = api.projectSteps(params.get("projectId"), null, null, null,
                limit == null ? null : Integer.valueOf(limit)).path("steps");
        assertThat(steps).isNotEmpty().allSatisfy(s -> {
            assertThat(s.path("id").isNumber()).isTrue();
            assertThat(ProjectsApi.text(s, "requestQualifiedId")).isNotBlank();
            assertThat(ProjectsApi.text(s.path("queue"), "group")).isNotBlank();
        });
    };

    private static final Call PROJECT_STEP = (api, params, recorded) ->
            assertStep(api.projectStep(params.get("projectId"), Long.parseLong(params.get("stepRunId"))).path("step"));

    private static final Call PREPARERS = (api, params, recorded) ->
            assertThat(api.preparers().path("preparers")).isNotEmpty().allSatisfy(p -> {
                assertThat(ProjectsApi.text(p, "targetId")).isNotBlank();
                assertThat(ProjectsApi.text(p, "state")).isNotBlank();
                assertThat(p.path("memoryHeldMb").isNumber()).isTrue();
            });

    private static final Call STEP_LOG = (api, params, recorded) -> {
        JsonNode page = api.stepLog(params.get("repoId"), params.get("requestId"),
                Long.parseLong(params.get("stepRunId")), query(recorded, "after"));
        assertThat(page.path("text").isTextual()).isTrue();
        assertThat(page.path("truncated").isBoolean()).isTrue();
        assertThat(ProjectsApi.text(page, "source")).isNotBlank();
    };

    private static final Call CANCEL_STEP = (api, params, recorded) -> {
        JsonNode b = body(recorded);
        String reason = b != null && b.hasNonNull("reason") ? b.path("reason").asText() : null;
        assertStep(api.cancelStep(params.get("repoId"), params.get("requestId"),
                Long.parseLong(params.get("stepRunId")), reason).path("step"));
    };

    private static final Call RERUN_STEP = (api, params, recorded) -> {
        JsonNode answer = api.rerunStep(params.get("repoId"), params.get("requestId"),
                Long.parseLong(params.get("stepRunId")));
        assertStep(answer.path("step"));
        assertThat(ProjectsApi.text(answer, "scope")).isNotBlank();
    };

    private static void assertStep(JsonNode step) {
        assertThat(step.path("id").isNumber()).isTrue();
        assertThat(ProjectsApi.text(step, "repoId")).isNotBlank();
        assertThat(ProjectsApi.text(step, "requestId")).isNotBlank();
        assertThat(ProjectsApi.text(step, "state")).isNotBlank();
        assertThat(ProjectsApi.text(step.path("queue"), "group")).isNotBlank();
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

    // qits-4014: list --last, each repository's last release request in one read.
    private static final Call LAST_RELEASES = (api, params, recorded) -> {
        JsonNode requests = api.projectLastReleases(params.get("projectId")).path("requests");
        assertThat(requests).isNotEmpty().allSatisfy(r -> {
            assertThat(ProjectsApi.text(r, "id")).isNotBlank();
            assertThat(ProjectsApi.text(r, "repoName")).isNotBlank();
            assertThat(ProjectsApi.text(r, "state")).isNotBlank();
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
        String kind = b.hasNonNull("kind") ? b.path("kind").asText() : null;
        JsonNode request = api.approveReleaseRequest(params.get("repoId"), params.get("requestId"),
                b.path("mergedSha").asText(), note, kind).path("request");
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

    /** qits-3964: where the request moves, and whether it waits for a step. */
    private static final Call RELOCATE = (api, params, recorded) -> {
        JsonNode b = body(recorded);
        String target = b != null && b.hasNonNull("target") ? b.path("target").asText() : null;
        boolean force = b != null && b.path("force").asBoolean();
        JsonNode answer = api.relocateReleaseRequest(params.get("repoId"), params.get("requestId"), target, force);
        assertThat(ProjectsApi.text(answer, "from")).isNotBlank();
        assertThat(ProjectsApi.text(answer, "to")).isNotBlank();
        assertThat(answer.path("waitsForStep").isBoolean()).isTrue();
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

    /** qits-3979: the request's folds, the current one first, each with its phases and attempts. */
    private static final Call BUILDS = (api, params, recorded) -> {
        JsonNode answer = api.releaseRequestBuilds(params.get("repoId"), params.get("requestId"));
        assertThat(answer.path("folds")).isNotEmpty().allSatisfy(f -> {
            assertThat(ProjectsApi.text(f, "foldSha")).isNotBlank();
            assertThat(f.path("current").isBoolean()).isTrue();
            assertThat(f.path("phases").isArray()).isTrue();
            assertThat(f.path("pipelines").isArray()).isTrue();
        });
        assertThat(answer.path("folds").get(0).path("current").asBoolean()).isTrue();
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

    // qits-3721: the parity report of a request's fold, the project's parity and its actions.
    private static final Call REPORTS = (api, params, recorded) -> {
        JsonNode answer = api.releaseRequestReports(params.get("repoId"), params.get("requestId"));
        assertThat(ProjectsApi.text(answer, "sha")).isNotBlank();
        JsonNode parity = answer.path("parity");
        assertThat(ProjectsApi.text(parity, "repository")).isNotBlank();
        assertThat(parity.path("entries")).isNotEmpty().allSatisfy(ReleaseContract::assertParityEntry);
        assertThat(parity.path("unmatched").isNumber()).isTrue();
    };

    /** A fold with no report: the command reads no parity object (null; unbound here, so absent) as none. */
    private static final Call NO_REPORT = (api, params, recorded) ->
            assertThat(api.releaseRequestReports(params.get("repoId"), params.get("requestId")).path("parity")
                    .isObject()).isFalse();

    private static final Call PROJECT_PARITY = (api, params, recorded) -> {
        JsonNode repositories = api.projectParity(params.get("projectId")).path("repositories");
        assertThat(repositories).isNotEmpty().allSatisfy(r -> {
            assertThat(ProjectsApi.text(r, "version")).isNotBlank();
            assertThat(r.path("unmatched").isNumber()).isTrue();
            assertThat(r.path("entries")).isNotEmpty().allSatisfy(ReleaseContract::assertParityEntry);
        });
    };

    private static final Call FILE_TICKET = (api, params, recorded) -> {
        JsonNode b = body(recorded);
        JsonNode action = api.fileParityTicket(params.get("projectId"), b.path("provider").asText(),
                b.path("operationId").asText(), b.path("madeBy").asText(), b.path("kind").asText());
        assertThat(ProjectsApi.text(action, "kind")).isEqualTo(b.path("kind").asText());
        assertThat(ProjectsApi.text(action, "ticket")).isNotBlank();
    };

    private static final Call IGNORE = (api, params, recorded) -> {
        JsonNode b = body(recorded);
        JsonNode action = api.ignoreParityEntry(params.get("projectId"), b.path("provider").asText(),
                b.path("operationId").asText(), b.path("madeBy").asText(), b.path("reason").asText());
        assertThat(ProjectsApi.text(action, "kind")).isEqualTo("ignore");
        assertThat(ProjectsApi.text(action, "branch")).startsWith("maintenance/automations/parity-ignore/");
    };

    /** An ignore the service refuses: the client fails with the status, which the command reports. */
    private static Call ignoreRefused(int status) {
        return (api, params, recorded) -> {
            JsonNode b = body(recorded);
            assertThatThrownBy(() -> api.ignoreParityEntry(params.get("projectId"), b.path("provider").asText(),
                    b.path("operationId").asText(), b.path("madeBy").asText(), b.path("reason").asText()))
                    .isInstanceOfSatisfying(CliFailure.class, f -> assertThat(f.status()).isEqualTo(status));
        };
    }

    private static void assertParityEntry(JsonNode e) {
        assertThat(ProjectsApi.text(e, "provider")).isNotBlank();
        assertThat(ProjectsApi.text(e, "operationId")).isNotBlank();
        assertThat(ProjectsApi.text(e, "madeBy")).isNotBlank();
        assertThat(ProjectsApi.text(e, "status")).isIn("unmatched", "ignored");
    }

    static final List<CliRow> ROWS = rows();

    public static final CliPact CONTRACT = BASE.client(ReleaseApi.class)
            .excluded("ReleaseApi#openApi", "the served OpenAPI document (GET /release/q/openapi), which the payload"
                    + " commands read a request body's schema from: no operation of the provider, so no recording")
            .client(SigningKeysRows.CLIENT, SigningKeysRows.DOORS)
            .rows(ROWS)
            .rows(SigningKeysRows.ROWS);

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
        // qits-4014: each repository's last release request.
        rows.add(row("qits release-request list --last", PROJECT_FINAL, "listProjectLastReleases",
                "projectLastReleases", LAST_RELEASES).consumes(held(PROJECT_FINAL, "listProjectLastReleases",
                concat(List.of("requests[].id", "requests[].qualifiedId", "requests[].repoId", "requests[].repoName",
                        "requests[].state", "requests[].version", "requests[].updatedAt"), ITEMS)))
                .anyLength(LIST_OPEN_ENDED));
        // qits-3953: the lists in the order the platform runs them, with each request's queue.
        rows.add(row("qits release-request list", STEPS, "listProjectReleaseRequests", "projectReleaseRequests",
                PROJECT_RELEASE_REQUESTS).consumes(held(STEPS, "listProjectReleaseRequests",
                concat(List.of("requests[].id", "requests[].qualifiedId", "requests[].repoName", "requests[].state",
                        "requests[].updatedAt"), QUEUE, PLACEMENT)))
                .orNull(nullable(STEPS, "listProjectReleaseRequests",
                        concat(QUEUE.subList(1, QUEUE.size()), PLACEMENT_NULLABLE)))
                .anyLength(LIST_OPEN_ENDED));
        rows.add(row("qits release-request list", STEPS, "listRepositoryReleaseRequests", "releaseRequests",
                FIND_IN_REPOSITORY).consumes(held(STEPS, "listRepositoryReleaseRequests",
                concat(List.of("requests[].id", "requests[].qualifiedId", "requests[].state"), QUEUE, PLACEMENT)))
                .orNull(nullable(STEPS, "listRepositoryReleaseRequests",
                        concat(QUEUE.subList(1, QUEUE.size()), PLACEMENT_NULLABLE)))
                .anyLength(LIST_OPEN_ENDED));
        // qits-3953: the steps, one step and its log, cancel and rerun.
        List<String> stepRows = prefixed("steps[].", STEP_VIEW);
        rows.add(row("qits release-request steps", STEPS, "listProjectReleaseSteps", "projectSteps", PROJECT_STEPS)
                .consumes(held(STEPS, "listProjectReleaseSteps", concat(stepRows, List.of("counts.running",
                        "counts.next", "counts.waiting", "counts.finished"))))
                .orNull(nullable(STEPS, "listProjectReleaseSteps", prefixed("steps[].", STEP_NULLABLE)))
                .anyLength("steps"));
        rows.add(row("qits tui", STEPS, "listProjectReleaseSteps", "projectSteps", STEP_CHOICES)
                .consumes(held(STEPS, "listProjectReleaseSteps", List.of("steps[].id", "steps[].requestQualifiedId",
                        "steps[].phase", "steps[].step", "steps[].state", "steps[].queue.group",
                        "steps[].queue.position")))
                .orNull(nullable(STEPS, "listProjectReleaseSteps", List.of("steps[].queue.position")))
                .anyLength("steps"));
        for (String command : List.of("qits release-request step", "qits release-request cancel-step",
                "qits release-request rerun-step")) {
            rows.add(row(command, STEPS, "getProjectReleaseStep", "projectStep", PROJECT_STEP)
                    .consumes(held(STEPS, "getProjectReleaseStep", prefixed("step.", STEP_VIEW)))
                    .orNull(nullable(STEPS, "getProjectReleaseStep", prefixed("step.", STEP_NULLABLE))));
        }
        // qits-4253: the preparers, busy and idle. The idle recording's last command is bound in neither
        // element: it is null for the target that is gone, and a pact cannot say "an object or null" (see
        // BUILDS_FIELDS). The busy one binds it.
        rows.add(row("qits release-request preparers", PREPARER_BUSY, "getReleasePreparers", "preparers", PREPARERS)
                .consumes(held(PREPARER_BUSY, "getReleasePreparers", concat(prefixed("preparers[].", PREPARER_VIEW),
                        prefixed("preparers[].commands[].", concat(PREPARER_COMMAND, List.of("detail"))),
                        prefixed("preparers[].lastCommand.", concat(PREPARER_COMMAND, List.of("finishedAt"))))))
                .orNull(nullable(PREPARER_BUSY, "getReleasePreparers", concat(
                        prefixed("preparers[].", PREPARER_NULLABLE),
                        List.of("preparers[].commands[].startedAt", "preparers[].commands[].detail"))))
                .anyLength("preparers", "preparers[].commands"));
        rows.add(row("qits release-request preparers", PREPARER_IDLE, "getReleasePreparers", "preparers", PREPARERS)
                .consumes(held(PREPARER_IDLE, "getReleasePreparers", prefixed("preparers[].", PREPARER_VIEW)))
                .orNull(nullable(PREPARER_IDLE, "getReleasePreparers", prefixed("preparers[].", PREPARER_NULLABLE)))
                .anyLength("preparers"));
        rows.add(row("qits release-request step", FAILED, "getReleaseRequestStepLog", "stepLog", STEP_LOG)
                .consumes("text", "truncated", "next", "source"));
        rows.add(row("qits release-request cancel-step", STEPS, "cancelReleaseRequestStep", "cancelStep",
                CANCEL_STEP).consumes(held(STEPS, "cancelReleaseRequestStep", prefixed("step.", STEP_VIEW)))
                .orNull(nullable(STEPS, "cancelReleaseRequestStep", prefixed("step.", STEP_NULLABLE))));
        rows.add(row("qits release-request rerun-step", FAILED, "rerunReleaseRequestStep", "rerunStep", RERUN_STEP)
                .consumes(held(FAILED, "rerunReleaseRequestStep", concat(prefixed("step.", STEP_VIEW),
                        List.of("scope", "detail"))))
                .orNull(nullable(FAILED, "rerunReleaseRequestStep", prefixed("step.", STEP_NULLABLE))));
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
        rows.add(row("qits release-request relocate", MEMORY, "relocateReleaseRequest", "relocateReleaseRequest",
                RELOCATE).consumes("from", "to", "waitsForStep", "detail"));
        rows.add(row("qits release-request dependencies", BUMP, "listReleaseRequestDependencyChanges",
                "releaseRequestDependencyChanges", DEPENDENCY_CHANGES)
                .consumes(held(BUMP, "listReleaseRequestDependencyChanges", DEPENDENCY_CHANGES_FIELDS)));
        rows.add(row("qits release-request builds", FOLDED_AGAIN, "getReleaseRequestBuilds", "releaseRequestBuilds",
                BUILDS).consumes(held(FOLDED_AGAIN, "getReleaseRequestBuilds", BUILDS_FIELDS))
                .orNull(nullable(FOLDED_AGAIN, "getReleaseRequestBuilds", BUILDS_NULLABLE))
                .anyLength("folds", "folds[].phases", "folds[].pipelines", "folds[].pipelines[].jobs",
                        "folds[].pipelines[].jobs[].steps"));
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
        // qits-3721: parity.
        rows.add(row("qits release-request parity", PARITY, "getReleaseRequestReports", "releaseRequestReports",
                REPORTS).consumes(concat(List.of("sha", "parity.repository", "parity.counterpart",
                        "parity.counterpartAt", "parity.unmatched", "parity.ignored"),
                prefixed("parity.entries[].", PARITY_ENTRY), prefixed("parity.added[].", PARITY_ENTRY),
                prefixed("parity.closed[].", List.of("now", "provider", "operationId", "madeBy",
                        "introduction.shortSha", "introduction.tickets"))))
                .anyLength("parity.entries", "parity.added", "parity.closed", "parity.entries[].introduction.tickets",
                        "parity.added[].introduction.tickets", "parity.closed[].introduction.tickets"));
        rows.add(row("qits release-request parity", PARITY_NO_REPORT, "getReleaseRequestReports",
                "releaseRequestReports", NO_REPORT).consumes("sha"));
        rows.add(row("qits parity list", PARITY, "getProjectParity", "projectParity", PROJECT_PARITY)
                .consumes(concat(prefixed("repositories[].", List.of("repoId", "version", "counterpart",
                        "counterpartAt", "unmatched", "ignored")),
                        prefixed("repositories[].entries[].", PARITY_ENTRY)))
                .anyLength("repositories", "repositories[].entries", "repositories[].entries[].introduction.tickets"));
        rows.add(row("qits parity ticket", PARITY, "fileParityTicket", "fileParityTicket", FILE_TICKET)
                .consumes(concat(PARITY_ACTION, List.of("ticket"))));
        rows.add(row("qits parity ticket", PARITY_TICKET_FILED, "fileParityTicket", "fileParityTicket",
                FILE_TICKET).consumes(concat(PARITY_ACTION, List.of("ticket"))));
        rows.add(row("qits parity ignore", PARITY, "ignoreParityEntry", "ignoreParityEntry", IGNORE)
                .consumes(concat(PARITY_ACTION, List.of("branch", "commit", "request", "reason"))));
        rows.add(row("qits parity ignore", PARITY_IGNORED, "ignoreParityEntry", "ignoreParityEntry",
                ignoreRefused(409)).consumes("message"));
        rows.add(row("qits parity ignore", PARITY_AGENT_IGNORES, "ignoreParityEntry", "ignoreParityEntry",
                ignoreRefused(403)));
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

    /**
     * Of {@code paths}, those the recording holds a value at: the service sends null there too in
     * other states (a step not started has no start), and the command reads null as absent.
     */
    private static String[] nullable(String state, String operationId, List<String> paths) {
        return BASE.valued(state, operationId, paths).toArray(String[]::new);
    }

    /** The paths the recording holds: the command reads the others only where the service sends them. */
    private static List<String> held(String state, String operationId, List<String> paths) {
        return BASE.held(state, operationId, paths);
    }

    private ReleaseContract() {
    }
}
