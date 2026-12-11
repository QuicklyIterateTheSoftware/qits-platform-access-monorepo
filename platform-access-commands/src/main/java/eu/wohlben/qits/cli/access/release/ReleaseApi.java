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
 * threads (qits-3639): list them, start one, reply, edit a comment, resolve and reopen.
 * <p>
 * And the reads {@code qits release-request shadow} makes (qits-3548, epic qits-3367): one request
 * with the standing checkout beside it, one page of a step run's log, and the shadow run's pairs and
 * sum. The same four the landing app's shadow pages call, so qits-ci's pact parity between the two
 * consumers holds.
 * <p>
 * A thread's comments are written by people and agents, so whoever prints them puts every value
 * through {@code SafeText}.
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
     * qualifiedId} and {@code state}. Without a state the open ones; {@code all} for every state.
     */
    public JsonNode releaseRequests(String repoId, String state) throws CliFailure, InterruptedException {
        String query = state == null || state.isBlank() ? ""
                : "?state=" + URLEncoder.encode(state.strip(), StandardCharsets.UTF_8);
        return client.get(uri("/release/api/repositories/" + segment(repoId) + "/release-requests" + query));
    }

    /**
     * {@code {"requests":[…]}}: the release requests of every repository of the project, most
     * recently moved first, each with its {@code repoName}. Without a state the service answers the
     * open ones plus the last 10 finalized; {@code all} is every state, and a state's name narrows
     * to it.
     */
    public JsonNode projectReleaseRequests(String projectId, String state) throws CliFailure, InterruptedException {
        return client.get(uri("/release/api/projects/" + segment(projectId) + "/release-requests" + stateQuery(state)));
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
     * {@code {"request":{…}}}: the request, approved at {@code mergedSha}.
     */
    public JsonNode approveReleaseRequest(String repoId, String requestId, String mergedSha, String note)
            throws CliFailure, InterruptedException {
        return decideReleaseRequest(repoId, requestId, "approve", mergedSha, note);
    }

    /**
     * {@code {"request":{…}}}: the request, declined at {@code mergedSha}.
     */
    public JsonNode declineReleaseRequest(String repoId, String requestId, String mergedSha, String note)
            throws CliFailure, InterruptedException {
        return decideReleaseRequest(repoId, requestId, "decline", mergedSha, note);
    }

    private JsonNode decideReleaseRequest(String repoId, String requestId, String verb, String mergedSha, String note)
            throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        body.put("mergedSha", mergedSha);
        if (note != null && !note.isBlank()) {
            body.put("note", note.strip());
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
     * getReleaseRequest: {@code {request, checkout}}. The request in the Java ReleaseRequestDto's names
     * (its quality gates, build verdict and newest release among them) and its standing checkout: the
     * volume, the worktrees and every step run, newest first. HTTP 404 for a request the repository
     * does not have.
     */
    public JsonNode request(String repoId, String requestId) throws CliFailure, InterruptedException {
        return client.get(uri(REQUESTS_OF + segment(repoId) + "/release-requests/" + segment(requestId)));
    }

    /**
     * getReleaseRequestStepLog: {@code {stepRunId, text, truncated, next, source}}, the lines after the
     * instant {@code after} (null: from the start). HTTP 404 for a step run the request does not have,
     * 400 for an after that is no instant, 503 when qits-system cannot be read.
     */
    public JsonNode stepLog(String repoId, String requestId, long stepRunId, String after)
            throws CliFailure, InterruptedException {
        return client.get(uri(REQUESTS_OF + segment(repoId) + "/release-requests/" + segment(requestId)
                + "/steps/" + stepRunId + "/log" + query(after == null ? null : "after=" + segment(after))));
    }

    /**
     * listShadowPairs: {@code {pairs}}, newest first, of one repository or (null) of the whole run, at most
     * {@code limit} (null: the service's default, 100). HTTP 400 for a limit below 1.
     */
    public JsonNode shadowPairs(String repoId, Integer limit) throws CliFailure, InterruptedException {
        return client.get(uri("/release/api/shadow/requests"
                + query(repoId == null ? null : "repoId=" + segment(repoId), limit == null ? null : "limit=" + limit)));
    }

    /** getShadowSummary: the shadow run in sum, over every pair. */
    public JsonNode shadowSummary() throws CliFailure, InterruptedException {
        return client.get(uri("/release/api/shadow/summary"));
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
