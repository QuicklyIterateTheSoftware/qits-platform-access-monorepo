package eu.wohlben.qits.cli.access.agents;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;

/**
 * qits-agents-service ({@code /agents/api}, epic qits-2520): the long-running agents it runs for a
 * project, read as JSON trees like the other services' answers. {@link #me()}: who the calling
 * bearer is, when it is such an agent; {@link #requestMigration} and {@link #migration}: an agent's
 * move to another execution target ({@code qits agents migrate}, qits-3212).
 */
public final class AgentsApi {

    private final PlatformClient client;
    private final String base;

    public AgentsApi(PlatformClient client, String base) {
        this.client = client;
        this.base = base;
    }

    /** Takes this home's credential and finds the service: --agents-url, else QITS_AGENTS_URL, else the idp's sibling. */
    public static AgentsApi connect(CliContext context, String agentsUrl) throws CliFailure, InterruptedException {
        return new AgentsApi(new PlatformClient(context.credential()),
                PlatformUrls.agents(agentsUrl, context.env(), context.idpUrl()));
    }

    /**
     * {@code {project, projectId, name, generation}}: the project's long-running agent the bearer
     * belongs to. HTTP 404 for any other bearer: a person's, a workspace agent's, a desk's.
     */
    public JsonNode me() throws CliFailure, InterruptedException {
        // No role hint on a refusal: the door answers every bearer, and 404 is its "not one of mine".
        return client.get(uri("/agents/api/me"), false);
    }

    /**
     * {@code requestAgentMigration} (qits-3212): {@code POST /agents/api/projects/{project}/agents/{name}/migration}
     * with {@code {targetId?, force?}} ({@code {}} for neither), a 202 with the move, REQUESTED. The
     * project is its slug or id, as the service takes it. A 409's text starts with its code:
     * AGENT_RETIRED, MIGRATION_IN_PROGRESS, ALREADY_THERE, AGENT_BUSY or AGENT_NOT_RUNNING.
     */
    public JsonNode requestMigration(String project, String name, JsonNode body)
            throws CliFailure, InterruptedException {
        return client.post(uri(migrationPath(project, name)), body);
    }

    /** {@code getAgentMigration} (qits-3212): the agent's newest move; HTTP 404 when it was never moved. */
    public JsonNode migration(String project, String name) throws CliFailure, InterruptedException {
        return client.get(uri(migrationPath(project, name)));
    }

    private static String migrationPath(String project, String name) {
        return "/agents/api/projects/" + segment(project) + "/agents/" + segment(name) + "/migration";
    }

    private static String segment(String value) {
        return URLEncoder.encode(value, StandardCharsets.UTF_8).replace("+", "%20");
    }

    private URI uri(String path) throws CliFailure {
        try {
            URI uri = URI.create(base + path);
            if (uri.getScheme() == null || uri.getHost() == null) {
                throw new IllegalArgumentException("no scheme or host");
            }
            return uri;
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + base + "' is not a usable agents address.", CliFailure.USAGE);
        }
    }
}
