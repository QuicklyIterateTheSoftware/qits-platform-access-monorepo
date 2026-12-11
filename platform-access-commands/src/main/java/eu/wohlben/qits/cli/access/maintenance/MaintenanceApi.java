package eu.wohlben.qits.cli.access.maintenance;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;

/** The qits-maintenance API ({@code /maintenance/api}), read as JSON trees like {@code CiApi}. */
public final class MaintenanceApi {

    private final PlatformClient client;
    private final String base;

    public MaintenanceApi(PlatformClient client, String base) {
        this.client = client;
        this.base = base;
    }

    /**
     * {@code {requestId, foldSha, automations:[{kind, label, state, detail, bumpId, runIds, branch,
     * resultSha, updatedAt}]}}: the release request's release-request automations, at {@code foldSha}
     * when one is given, else the request's newest fold.
     */
    public JsonNode automations(String requestId, String foldSha) throws CliFailure, InterruptedException {
        String query = foldSha == null || foldSha.isBlank() ? ""
                : "?foldSha=" + URLEncoder.encode(foldSha.strip(), StandardCharsets.UTF_8);
        return client.get(uri("/maintenance/api/release-requests/" + segment(requestId) + "/automations" + query));
    }

    /**
     * {@code {"id":…}}: the bump that re-runs one kind on the request's current fold, skipping
     * carry-over and applicability. HTTP 404 for an unknown kind or repository; HTTP 409 when one is
     * already running for (request, kind), the request takes no branch, or bumping is off.
     */
    public JsonNode runAutomation(String requestId, String kind, String workItem) throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        if (workItem != null && !workItem.isBlank()) {
            body.put("workItem", workItem.strip());
        }
        return client.post(uri("/maintenance/api/release-requests/" + segment(requestId) + "/automations/"
                + segment(kind) + "/runs"), body);
    }

    /** One bump: its mode, status, message and the commit it left. */
    public JsonNode bump(String id) throws CliFailure, InterruptedException {
        return client.get(uri("/maintenance/api/bumps/" + segment(id)));
    }

    /**
     * {@code [{ecosystem, name, repository, version, latest, occurredAt, sbomStatus, dependentCount,
     * behindCount}]} (qits-3659): every artifact the platform publishes, at its newest released
     * version, with how many repositories pin it and how many of those are behind, as the landing
     * app's Components page reads it. {@code latest} may be null.
     */
    public JsonNode listArtifacts() throws CliFailure, InterruptedException {
        return client.get(uri("/maintenance/api/artifacts"));
    }

    /**
     * {@code [{version, repository, occurredAt, sbomStatus (PENDING|INGESTED|MISSING|FAILED),
     * sbomError, ingestedAt}]}, newest first: one artifact's released versions and each one's SBOM
     * ingestion. Empty for an artifact the platform has never seen released. HTTP 400 for an
     * unknown ecosystem or a blank name.
     */
    public JsonNode listArtifactVersions(String ecosystem, String name) throws CliFailure, InterruptedException {
        String query = "?ecosystem=" + URLEncoder.encode(ecosystem.strip(), StandardCharsets.UTF_8)
                + "&name=" + URLEncoder.encode(name.strip(), StandardCharsets.UTF_8);
        return client.get(uri("/maintenance/api/artifacts/versions" + query));
    }

    /**
     * {@code {"id":…}}: the SBOM read this queues for one released version, read asynchronously
     * (the answer only carries the queued job's id, not the SBOM). A write: HTTP 403 for a
     * {@code qits:agent} token.
     */
    public JsonNode ingestArtifactSbom(String ecosystem, String name, String version) throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        body.put("ecosystem", ecosystem.strip());
        body.put("name", name.strip());
        body.put("version", version.strip());
        return client.post(uri("/maintenance/api/artifacts/ingest"), body);
    }

    /**
     * {@code {provider, pacts:[{consumerRepository, groupId, artifactId, pactVersion,
     * deployedVersions}]}}: for each consumer of {@code provider} that is deployed somewhere, or kept
     * as a rollback target, the newest pact package not above each such version (ticket qits-1765).
     * HTTP 503 when qits-deployments cannot say what serves; HTTP 400 without a provider.
     */
    public JsonNode deployedPacts(String provider) throws CliFailure, InterruptedException {
        return client.get(uri("/maintenance/api/deployed-pacts?provider="
                + URLEncoder.encode(provider.strip(), StandardCharsets.UTF_8)));
    }

    /**
     * {@code {consumer, traces:[{interaction, routes, calls:[call]}], unresolved:[reason]}}, where a call
     * is {@code {consumer, provider, operationId, method, path, states, pactVersion, via, eventsRecorded,
     * publishes:[{event, reactions:[call], cycle}], calls:[call], unresolved, cycle}}: what each UI
     * interaction of {@code consumer} sets off, joined from the deployed pacts and the providers' golden
     * masters (epic qits-3178). Every UI interaction without {@code interaction}; an empty list for an
     * unknown consumer. HTTP 400 without a consumer, 503 when qits-deployments cannot say what serves.
     */
    public JsonNode userflowTraces(String consumer, String interaction) throws CliFailure, InterruptedException {
        String query = "?consumer=" + URLEncoder.encode(consumer.strip(), StandardCharsets.UTF_8);
        if (interaction != null && !interaction.isBlank()) {
            query += "&interaction=" + URLEncoder.encode(interaction.strip(), StandardCharsets.UTF_8);
        }
        return client.get(uri("/maintenance/api/userflows/traces" + query));
    }

    private URI uri(String path) throws CliFailure {
        try {
            URI uri = URI.create(base + path);
            if (uri.getScheme() == null || uri.getHost() == null) {
                throw new IllegalArgumentException("no scheme or host");
            }
            return uri;
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + base + "' is not a usable maintenance address.", CliFailure.USAGE);
        }
    }

    private static String segment(String value) {
        return URLEncoder.encode(value, StandardCharsets.UTF_8).replace("+", "%20");
    }
}
