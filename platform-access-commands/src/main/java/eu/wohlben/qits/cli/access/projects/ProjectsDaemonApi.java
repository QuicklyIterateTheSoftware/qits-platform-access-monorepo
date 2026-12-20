package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;

/**
 * A project desk's daemon (qits-workspace-daemon, formerly qits-projects-daemon, epic qits-770 /
 * qits-4214), reached the way the landing app reaches it (qits-3038): through qits-projects'
 * container proxy, whose paths are the daemon's own doors under
 * {@code /projects/container/{projectId}/…} on qits-projects' origin. The proxy takes the caller's
 * bearer and presents the daemon's own token; the pact names qits-workspace-daemon as the provider,
 * at the shape its golden masters record.
 * <p>
 * A class of its own rather than more of {@link ProjectsApi}, because its doors are another
 * provider's contract ({@code WorkspaceDaemonContract}), however much they share an origin.
 */
public final class ProjectsDaemonApi {

    private final PlatformClient client;
    private final String base;

    public ProjectsDaemonApi(PlatformClient client, String base) {
        this.client = client;
        this.base = base;
    }

    /** Takes this home's credential and finds qits-projects, whose origin the proxy answers on. */
    public static ProjectsDaemonApi connect(CliContext context, String projectsUrl)
            throws CliFailure, InterruptedException {
        return new ProjectsDaemonApi(new PlatformClient(context.credential()),
                PlatformUrls.projects(projectsUrl, context.env(), context.idpUrl()));
    }

    /**
     * {@code {"sessions":[{sessionId, firstRecordedAt, forkedFromSessionId, messageCount,
     * newestCommandId, sessionKey, subagents:[{agentId, messageCount, agentType, description,
     * firstTimestamp}], children:[…]}]}}: every agent session the project's desk daemon drove, as a
     * lineage: roots first, each fork nested under the session it forked from ({@code children}).
     */
    public JsonNode agentSessions(String projectId) throws CliFailure, InterruptedException {
        return client.get(uri("/projects/container/" + segment(projectId) + "/agent-sessions"));
    }

    private URI uri(String path) throws CliFailure {
        try {
            URI uri = URI.create(base + path);
            if (uri.getScheme() == null || uri.getHost() == null) {
                throw new IllegalArgumentException("no scheme or host");
            }
            return uri;
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + base + "' is not a usable projects address.", CliFailure.USAGE);
        }
    }

    private static String segment(String value) {
        return URLEncoder.encode(value, StandardCharsets.UTF_8).replace("+", "%20");
    }
}
