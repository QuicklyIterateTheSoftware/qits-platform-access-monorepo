package eu.wohlben.qits.cli.access.release;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Locale;
import java.util.Objects;
import java.util.stream.Collectors;

/**
 * The doors of qits-release-service ({@code /release/api}, application {@code qits-release}) the
 * commands call, read as JSON trees like every platform answer: a repository's release requests and
 * one request found in its project, which is how {@code --request} is found, and a request's review
 * threads (qits-3639): list them, start one, reply, edit a comment, resolve and reopen. And the
 * project's step runs (qits-3953): list them, read one and its log, cancel one, run one again; and
 * the release preparers (qits-4253).
 * <p>
 * A thread's comments are written by people and agents, and a step's log by the code it runs, so
 * whoever prints them puts every value through {@code SafeText}.
 */
public final class ReleaseApi {

    /** The service's OpenAPI document, which a payload command reads a request body's schema from. */
    public static final String OPENAPI = "/release/q/openapi";

    /** The repository's requests, under which every request door sits. */
    public static final String REQUESTS = "/release/api/repositories/{repoId}/release-requests";

    /** One request's review threads. */
    public static final String THREADS = REQUESTS + "/{requestId}/threads";

    /** One thread's comments: a reply is POSTed here. */
    public static final String THREAD_COMMENTS = THREADS + "/{threadId}/comments";

    /** One comment: an edit is PATCHed here. */
    public static final String THREAD_COMMENT = THREAD_COMMENTS + "/{commentId}";

    private static final ObjectMapper JSON = new ObjectMapper();

    private final PlatformClient client;
    private final String base;

    public ReleaseApi(PlatformClient client, String base) {
        this.client = client;
        this.base = base;
    }

    /** This home's credential, and the service's address from {@code --release-url} or the defaults. */
    public static ReleaseApi connect(CliContext context, String releaseUrl) throws CliFailure, InterruptedException {
        return new ReleaseApi(new PlatformClient(context.credential()),
                PlatformUrls.release(releaseUrl, context.env(), context.idpUrl()));
    }

    /**
     * {@code {"requests":[…]}}: the repository's requests, each with its {@code id}, {@code
     * qualifiedId}, {@code state} and {@code queue}, in the order the platform runs them. Without a state the open ones; {@code all} for every state.
     */
    public JsonNode releaseRequests(String repoId, String state) throws CliFailure, InterruptedException {
        String query = state == null || state.isBlank() ? ""
                : "?state=" + URLEncoder.encode(state.strip(), StandardCharsets.UTF_8);
        return client.get(uri("/release/api/repositories/" + segment(repoId) + "/release-requests" + query));
    }

    /**
     * {@code {"requests":[…]}}: the release requests of every repository of the project, each with
     * its {@code repoName} and {@code queue}, in the order the platform runs them (qits-3953). Without a state the service answers the
     * open ones plus the last 10 finalized; {@code all} is every state, and a state's name narrows
     * to it.
     */
    public JsonNode projectReleaseRequests(String projectId, String state) throws CliFailure, InterruptedException {
        return client.get(uri("/release/api/projects/" + segment(projectId) + "/release-requests" + stateQuery(state)));
    }

    /**
     * {@code {"requests":[…]}}: each repository's last release request (qits-4011): its open one, or
     * else its newest released one, one per repository of the project.
     */
    public JsonNode projectLastReleases(String projectId) throws CliFailure, InterruptedException {
        return client.get(uri("/release/api/projects/" + segment(projectId) + "/last-releases"));
    }

    /**
     * {@code {"request":{…}}}: the project's request that {@code ref} names, its uuid or its
     * qualified id ({@code qits-ci-service-rr-12}). Another project's request is a 404.
     */
    public JsonNode projectReleaseRequest(String projectId, String ref) throws CliFailure, InterruptedException {
        return client.get(uri("/release/api/projects/" + segment(projectId) + "/release-requests/" + segment(ref)));
    }

    /**
     * {@code {"mergedSha", "commits":[…], "detail", "foldParents":[…], "sources":[…]}}: what a
     * release request carries, newest commit first.
     */
    public JsonNode releaseRequestCommits(String repoId, String requestId) throws CliFailure, InterruptedException {
        return client.get(uri(REQUESTS_OF + segment(repoId) + "/release-requests/" + segment(requestId) + "/commits"));
    }

    /**
     * {@code {"mergedSha", "detail", "dependencies":[…]}}: the dependency bumps the request's fold
     * carries.
     */
    public JsonNode releaseRequestDependencyChanges(String repoId, String requestId)
            throws CliFailure, InterruptedException {
        return client.get(uri(REQUESTS_OF + segment(repoId) + "/release-requests/"
                + segment(requestId) + "/dependency-changes"));
    }

    /**
     * {@code {"currentFoldSha", "folds":[…]}}: the request's history by fold (getReleaseRequestBuilds,
     * qits-3929), the current fold first, each with its build verdict, its release, its phases and its
     * build attempts (qits-3979).
     */
    public JsonNode releaseRequestBuilds(String repoId, String requestId) throws CliFailure, InterruptedException {
        return client.get(uri(REQUESTS_OF + segment(repoId) + "/release-requests/"
                + segment(requestId) + "/builds"));
    }

    /**
     * {@code {"sha", "parity"}}: the reports stored for the request's fold (getReleaseRequestReports,
     * qits-3721). {@code parity} is null until the fold's {@code check pact parity} step stored one;
     * otherwise its entries (each unmatched or ignored, with the commit and tickets that introduced
     * it when they could be traced), its counts, the newest release it is compared with ({@code
     * main}, null when there is none) and what the fold {@code added} and {@code closed}.
     */
    public JsonNode releaseRequestReports(String repoId, String requestId) throws CliFailure, InterruptedException {
        return client.get(uri(REQUESTS_OF + segment(repoId) + "/release-requests/" + segment(requestId) + "/reports"));
    }

    /**
     * {@code {"repositories":[…]}}: the project's parity (getProjectParity, qits-3721): each mirrored
     * app's report at its newest release, its own operations only, with its counts and, per entry,
     * what was done about it ({@code actions.add|remove|ignore}, each null until done).
     */
    public JsonNode projectParity(String projectId) throws CliFailure, InterruptedException {
        return client.get(uri("/release/api/projects/" + segment(projectId) + "/parity"));
    }

    /**
     * The action row (fileParityTicket, qits-3721): a ticket filed through qits-projects to make the
     * operation in the app that lacks it ({@code add}) or to stop making it in {@code madeBy}
     * ({@code remove}). A repeat answers the row the first call made, and files nothing.
     */
    public JsonNode fileParityTicket(String projectId, String provider, String operationId, String madeBy,
            String kind) throws CliFailure, InterruptedException {
        ObjectNode body = parityEntry(provider, operationId, madeBy);
        body.put("kind", kind);
        return client.post(uri("/release/api/projects/" + segment(projectId) + "/parity/tickets"), body);
    }

    /**
     * The action row (ignoreParityEntry, qits-3721): the exclusion committed to the lacking app's
     * {@code .config/qits/release.yml} on a maintenance branch, put on that app's release request.
     * qits:admin only: any other caller is a 403 with no body; an entry already ignored is a 409.
     */
    public JsonNode ignoreParityEntry(String projectId, String provider, String operationId, String madeBy,
            String reason) throws CliFailure, InterruptedException {
        ObjectNode body = parityEntry(provider, operationId, madeBy);
        body.put("reason", reason);
        return client.post(uri("/release/api/projects/" + segment(projectId) + "/parity/ignores"), body);
    }

    private static ObjectNode parityEntry(String provider, String operationId, String madeBy) {
        ObjectNode body = JSON.createObjectNode();
        body.put("provider", provider);
        body.put("operationId", operationId);
        body.put("madeBy", madeBy);
        return body;
    }

    /**
     * {@code {"request":{…}}}: new, or the open request that already holds or joined the branch.
     */
    public JsonNode createReleaseRequest(String repoId, String branch, String priority)
            throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        body.put("branch", branch);
        putPriority(body, priority);
        return client.post(uri(REQUESTS_OF + segment(repoId) + "/release-requests"), body);
    }

    /**
     * {@code {"request":{…}}}: the request with the branch on it.
     */
    public JsonNode joinReleaseRequest(String repoId, String requestId, String branch, String priority)
            throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        body.put("branch", branch);
        putPriority(body, priority);
        return client.post(uri(REQUESTS_OF + segment(repoId) + "/release-requests/"
                + segment(requestId) + "/sources"), body);
    }

    /**
     * {@code {"request":{…}}}: the request, now WITHDRAWN.
     */
    public JsonNode withdrawReleaseRequest(String repoId, String requestId, String reason)
            throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        if (reason != null && !reason.isBlank()) {
            body.put("reason", reason.strip());
        }
        return client.post(uri(REQUESTS_OF + segment(repoId) + "/release-requests/"
                + segment(requestId) + "/withdraw"), body);
    }

    /**
     * {@code {"from":{…},"to":{…}}}: one source taken off an open request and put on the request
     * queued after it, minted when there is none.
     */
    public JsonNode moveReleaseRequestSource(String repoId, String requestId, String branch, String reason)
            throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        body.put("branch", branch);
        body.put("reason", reason);
        return client.post(uri(REQUESTS_OF + segment(repoId) + "/release-requests/"
                + segment(requestId) + "/sources/move"), body);
    }

    /**
     * {@code {"request":{…}}}: the request, with the upstream-in-flight gate lifted for one
     * upstream request.
     */
    public JsonNode overrideReleaseRequestUpstream(String repoId, String requestId, String upstreamRequestId,
            String note) throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        body.put("upstreamRequestId", upstreamRequestId);
        if (note != null && !note.isBlank()) {
            body.put("note", note.strip());
        }
        return client.post(uri(REQUESTS_OF + segment(repoId) + "/release-requests/"
                + segment(requestId) + "/upstream-overrides"), body);
    }

    /**
     * {@code {"request":{…}}}: the request, approved at {@code mergedSha}. {@code kind} is SHA (this
     * fold only) or REQUEST (this fold and every later one of the request, qits-4032); null sends no
     * kind, so the service's default, SHA, applies.
     */
    public JsonNode approveReleaseRequest(String repoId, String requestId, String mergedSha, String note,
            String kind) throws CliFailure, InterruptedException {
        return decideReleaseRequest(repoId, requestId, "approve", mergedSha, note, kind);
    }

    /**
     * {@code {"request":{…}}}: the request, declined at {@code mergedSha}.
     */
    public JsonNode declineReleaseRequest(String repoId, String requestId, String mergedSha, String note)
            throws CliFailure, InterruptedException {
        return decideReleaseRequest(repoId, requestId, "decline", mergedSha, note, null);
    }

    private JsonNode decideReleaseRequest(String repoId, String requestId, String verb, String mergedSha, String note,
            String kind) throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        body.put("mergedSha", mergedSha);
        if (note != null && !note.isBlank()) {
            body.put("note", note.strip());
        }
        if (kind != null) {
            body.put("kind", kind);
        }
        return client.post(uri(REQUESTS_OF + segment(repoId) + "/release-requests/"
                + segment(requestId) + "/" + verb), body, false);
    }

    /**
     * {@code {"request":{…}}}: the request with its deploy held for a person's approval or released.
     */
    public JsonNode setReleaseRequestDeployHold(String repoId, String requestId, boolean hold)
            throws CliFailure, InterruptedException {
        return setReleaseRequestDeployHold(repoId, requestId, hold, null);
    }

    public JsonNode setReleaseRequestDeployHold(String repoId, String requestId, boolean hold, String reason)
            throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        body.put("hold", hold);
        if (reason != null) {
            body.put("reason", reason);
        }
        return client.put(uri(REQUESTS_OF + segment(repoId) + "/release-requests/"
                + segment(requestId) + "/deploy-hold"), body);
    }

    /**
     * {@code {"id"}}: the automation run accepted for one kind on the request's current fold (202).
     */
    public JsonNode rerunReleaseRequestAutomation(String repoId, String requestId, String kind)
            throws CliFailure, InterruptedException {
        return client.post(uri(REQUESTS_OF + segment(repoId) + "/release-requests/"
                + segment(requestId) + "/automations/" + segment(kind) + "/runs"));
    }

    /**
     * {@code {"request":{…}}}: rerun one pipeline phase (QA, PUBLISH or DEPLOY).
     */
    public JsonNode rerunReleasePipelinePhase(String repoId, String requestId, String phase)
            throws CliFailure, InterruptedException {
        return client.post(uri(REQUESTS_OF + segment(repoId) + "/release-requests/"
                + segment(requestId) + "/pipeline/" + segment(phase) + "/rerun"));
    }

    /**
     * {@code {"requestId","qualifiedId","from","to","waitsForStep","detail"}}: the request moves to
     * {@code target} (a node's name or id; null for the node with the most room), at once, or with
     * {@code force} once the step that runs ended (qits-3964).
     */
    public JsonNode relocateReleaseRequest(String repoId, String requestId, String target, boolean force)
            throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        if (target != null && !target.isBlank()) {
            body.put("target", target.strip());
        }
        if (force) {
            body.put("force", true);
        }
        return client.post(uri(REQUESTS_OF + segment(repoId) + "/release-requests/"
                + segment(requestId) + "/relocate"), body);
    }

    /**
     * {@code {"branch", "everywhere", "deliveries":[…]}}: how far a branch has come in each
     * repository that knows it.
     */
    public JsonNode branchDeliveries(String branch, String repository, String project)
            throws CliFailure, InterruptedException {
        List<String> params = new ArrayList<>();
        addQuery(params, "branch", branch);
        addQuery(params, "repository", repository);
        addQuery(params, "project", project);
        return client.get(uri("/release/api/branch-deliveries" + query(params.toArray(String[]::new))));
    }

    /**
     * {@code {"threads":[…]}}: the request's review threads, each with its comments. Without
     * {@code includeRead} only the comments the caller has not read yet, and only the threads that
     * have one. The service marks every comment it lists read for the caller.
     */
    public JsonNode threads(String repoId, String requestId, boolean includeRead)
            throws CliFailure, InterruptedException {
        return client.get(uri(threadsPath(repoId, requestId) + "?includeRead=" + includeRead));
    }

    /** The thread the payload ({@code {body, anchor?}}) starts, sent as it is. */
    public JsonNode startThread(String repoId, String requestId, JsonNode payload)
            throws CliFailure, InterruptedException {
        return client.post(uri(threadsPath(repoId, requestId)), payload);
    }

    /** The reply the payload ({@code {body}}) adds to the thread, sent as it is. */
    public JsonNode addThreadComment(String repoId, String requestId, String threadId, JsonNode payload)
            throws CliFailure, InterruptedException {
        return client.post(uri(threadsPath(repoId, requestId) + "/" + segment(threadId) + "/comments"), payload);
    }

    /** The comment with the payload's ({@code {body}}) text: only its author may edit it. */
    public JsonNode editThreadComment(String repoId, String requestId, String threadId, String commentId,
            JsonNode payload) throws CliFailure, InterruptedException {
        return client.patch(uri(threadsPath(repoId, requestId) + "/" + segment(threadId) + "/comments/"
                + segment(commentId)), payload, "application/json");
    }

    /** The thread, resolved or reopened: {@code {"resolved": …}}. */
    public JsonNode setThreadResolved(String repoId, String requestId, String threadId, boolean resolved)
            throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        body.put("resolved", resolved);
        return client.put(uri(threadsPath(repoId, requestId) + "/" + segment(threadId) + "/resolved"), body);
    }

    /**
     * {@code {"steps":[…],"counts":{running,next,waiting,finished}}}: the project's step runs in the
     * order the platform runs them (qits-3953): running, then next in the scheduler's order, then
     * waiting, then the ended ones, newest first. Each filter is left out when null; {@code state}
     * is a comma list of groups or step states, {@code repository} an id or a name, {@code request}
     * an id or a qualified id, {@code limit} caps the ended steps.
     */
    public JsonNode projectSteps(String projectId, String state, String repository, String request, Integer limit)
            throws CliFailure, InterruptedException {
        List<String> params = new ArrayList<>();
        addQuery(params, "state", state);
        addQuery(params, "repository", repository);
        addQuery(params, "request", request);
        if (limit != null) {
            params.add("limit=" + limit);
        }
        return client.get(uri("/release/api/projects/" + segment(projectId) + "/steps"
                + query(params.toArray(String[]::new))));
    }

    /** {@code {"step":{…}}}: one step run of the project, the same row as {@link #projectSteps}. */
    public JsonNode projectStep(String projectId, long stepRunId) throws CliFailure, InterruptedException {
        return client.get(uri("/release/api/projects/" + segment(projectId) + "/steps/" + stepRunId));
    }

    /**
     * {@code {"preparers":[…]}}: the release preparer of each target, with its memory, the commands that run
     * or wait there and the last one that ended (qits-4253). 503 when qits-system cannot be read.
     */
    public JsonNode preparers() throws CliFailure, InterruptedException {
        return client.get(uri("/release/api/preparers"));
    }

    /**
     * {@code {"stepRunId","text","truncated","next","source"}}: one page of a step's log, the lines
     * after {@code after} (null: from the start). The text is written by the code the step runs.
     */
    public JsonNode stepLog(String repoId, String requestId, long stepRunId, String after)
            throws CliFailure, InterruptedException {
        String query = after == null || after.isBlank() ? ""
                : "?after=" + URLEncoder.encode(after, StandardCharsets.UTF_8);
        return client.get(uri(stepPath(repoId, requestId, stepRunId) + "/log" + query));
    }

    /** {@code {"step":{…}}}: the step, stopped; {@code reason} (null for none) is kept in its detail. */
    public JsonNode cancelStep(String repoId, String requestId, long stepRunId, String reason)
            throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        if (reason != null && !reason.isBlank()) {
            body.put("reason", reason.strip());
        }
        return client.post(uri(stepPath(repoId, requestId, stepRunId) + "/cancel"), body);
    }

    /** {@code {"step":{…},"scope","detail"}}: the pipeline that holds the step, started again. */
    public JsonNode rerunStep(String repoId, String requestId, long stepRunId) throws CliFailure, InterruptedException {
        return client.post(uri(stepPath(repoId, requestId, stepRunId) + "/rerun"));
    }

    private static String stepPath(String repoId, String requestId, long stepRunId) {
        return REQUESTS_OF + segment(repoId) + "/release-requests/" + segment(requestId) + "/steps/" + stepRunId;
    }

    /** The OpenAPI document the running service serves, as JSON. */
    public JsonNode openApi() throws CliFailure, InterruptedException {
        return client.get(uri(OPENAPI + "?format=json"));
    }

    private static String stateQuery(String state) {
        return state == null || state.isBlank() ? "" : "?state=" + URLEncoder.encode(state.strip(), StandardCharsets.UTF_8);
    }

    private static void putPriority(ObjectNode body, String priority) {
        if (priority != null && !priority.isBlank()) {
            body.put("priority", priority.strip().toUpperCase(Locale.ROOT));
        }
    }

    private static void addQuery(List<String> query, String name, String value) {
        if (value != null && !value.isBlank()) {
            query.add(name + "=" + URLEncoder.encode(value.strip(), StandardCharsets.UTF_8));
        }
    }

    private static final String REQUESTS_OF = "/release/api/repositories/";

    /** {@code ?a&b} of the parameters given, or nothing. */
    private static String query(String... parameters) {
        String joined = Arrays.stream(parameters).filter(Objects::nonNull).collect(Collectors.joining("&"));
        return joined.isEmpty() ? "" : "?" + joined;
    }

    private static String threadsPath(String repoId, String requestId) {
        return "/release/api/repositories/" + segment(repoId) + "/release-requests/" + segment(requestId)
                + "/threads";
    }

    private URI uri(String path) throws CliFailure {
        try {
            URI uri = URI.create(base + path);
            if (uri.getScheme() == null || uri.getHost() == null) {
                throw new IllegalArgumentException("no scheme or host");
            }
            return uri;
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + base + "' is not a usable release service address.", CliFailure.USAGE);
        }
    }

    private static String segment(String value) {
        return URLEncoder.encode(value, StandardCharsets.UTF_8).replace("+", "%20");
    }
}
