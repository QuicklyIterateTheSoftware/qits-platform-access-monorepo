package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;

/**
 * The reads of qits-release-service (epic qits-3367) that {@code qits release-request shadow} makes
 * (qits-3548): one of its requests with the standing checkout beside it, one page of a step run's log,
 * and the shadow run's pairs and sum. The same four the landing app's shadow pages call, so qits-ci's
 * pact parity between the two holds. Read as JSON trees, like the other services' APIs.
 */
public final class ReleaseApi {

    static final String API = "/release/api";

    private final PlatformClient client;
    private final String base;

    public ReleaseApi(PlatformClient client, String base) {
        this.client = client;
        this.base = base;
    }

    /**
     * getReleaseRequest: {@code {request, checkout}}. The request in the Java ReleaseRequestDto's names
     * (its quality gates, build verdict and newest release among them) and its standing checkout: the
     * volume, the worktrees and every step run, newest first. HTTP 404 for a request the repository
     * does not have.
     */
    public JsonNode request(String repoId, String requestId) throws CliFailure, InterruptedException {
        return client.get(uri(API + "/repositories/" + segment(repoId) + "/release-requests/" + segment(requestId),
                List.of()));
    }

    /**
     * getReleaseRequestStepLog: {@code {stepRunId, text, truncated, next, source}}, the lines after the
     * instant {@code after} (null: from the start). HTTP 404 for a step run the request does not have,
     * 400 for an after that is no instant, 503 when qits-system cannot be read.
     */
    public JsonNode stepLog(String repoId, String requestId, long stepRunId, String after)
            throws CliFailure, InterruptedException {
        List<String> query = new ArrayList<>();
        if (after != null) {
            query.add("after=" + segment(after));
        }
        return client.get(uri(API + "/repositories/" + segment(repoId) + "/release-requests/" + segment(requestId)
                + "/steps/" + stepRunId + "/log", query));
    }

    /**
     * listShadowPairs: {@code {pairs}}, newest first, of one repository or (null) of the whole run, at most
     * {@code limit} (null: the service's default, 100). HTTP 400 for a limit below 1.
     */
    public JsonNode shadowPairs(String repoId, Integer limit) throws CliFailure, InterruptedException {
        List<String> query = new ArrayList<>();
        if (repoId != null) {
            query.add("repoId=" + segment(repoId));
        }
        if (limit != null) {
            query.add("limit=" + limit);
        }
        return client.get(uri(API + "/shadow/requests", query));
    }

    /** getShadowSummary: the shadow run in sum, over every pair. */
    public JsonNode shadowSummary() throws CliFailure, InterruptedException {
        return client.get(uri(API + "/shadow/summary", List.of()));
    }

    private URI uri(String path, List<String> query) throws CliFailure {
        try {
            URI uri = URI.create(base + path + (query.isEmpty() ? "" : "?" + String.join("&", query)));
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
