package eu.wohlben.qits.cli.access.maintenance;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;

/** The qits-maintenance API ({@code /maintenance/api}), read as JSON trees. */
public final class MaintenanceApi {

    private final PlatformClient client;
    private final String base;

    public MaintenanceApi(PlatformClient client, String base) {
        this.client = client;
        this.base = base;
    }

    /** One bump: its mode, status, message and the commit it left. */
    public JsonNode bump(String id) throws CliFailure, InterruptedException {
        return client.get(uri("/maintenance/api/bumps/" + segment(id)));
    }

    /**
     * {@code {outcome, summary, capacity, free, owed, held, standing:[{repository, reason (HELD|BLOCKED|
     * READY), blockedBy, changes:[{ecosystem, name, from, to}]}]}} (qits-4019): where every owed version
     * bump stands, as the landing app's bumps menu reads it.
     */
    public JsonNode bumpStanding() throws CliFailure, InterruptedException {
        return client.get(uri("/maintenance/api/bumps/standing"));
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
     * {@code {repositories:[{repository, catalogId, version, adopted, adopters}]}} (qits-3741): each
     * library's newest release and how many of the repositories downstream of it have adopted it, as
     * the landing app's component facts read it. A library nothing consumes is left out. {@code
     * projectId} narrows it to one project's libraries; null or blank lists every project's.
     */
    public JsonNode latestAdoption(String projectId) throws CliFailure, InterruptedException {
        String query = projectId == null || projectId.isBlank() ? ""
                : "?project=" + URLEncoder.encode(projectId.strip(), StandardCharsets.UTF_8);
        return client.get(uri("/maintenance/api/adoption/latest" + query));
    }

    /**
     * {@code {repository, catalogId, version, packages:[{ecosystem, name}], adopters:[{repository,
     * catalogId, repositoryStatus, archetype, depth, via, state (ADOPTED|PENDING), adoptedVersion,
     * adoptedAt}]}} (qits-3741): how far one released version of {@code repository} got, every
     * repository downstream of it with its depth, the repositories it reaches it through, and the
     * version that adopted it. HTTP 400 without both a repository and a version.
     */
    public JsonNode adoptionByRelease(String repository, String version) throws CliFailure, InterruptedException {
        String query = "?repository=" + URLEncoder.encode(repository.strip(), StandardCharsets.UTF_8)
                + "&version=" + URLEncoder.encode(version.strip(), StandardCharsets.UTF_8);
        return client.get(uri("/maintenance/api/adoption/by-release" + query));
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

    /**
     * {@code {evaluatedAt, window:{from, until}, budget:{nodeBytes, percent, budgetBytes, declaredBytes,
     * afterRaisesBytes, maxLimitBytes}, decisions:[{repository, application, file, current, currentBytes,
     * proposed, proposedBytes, step, reason, heldBecause, explanation, problem, peakBytes,
     * workingSetPeakBytes, effectivePeakBytes, headroomBytes, oomKills, limitHits, squeezedDays, window,
     * version, versionFirstSeenAt, firstSeenEstimated, gateOpensAt, floor}], unclaimed:[{service,
     * limitBytes, peakBytes, workingSetPeakBytes, lastDay}]}} (qits-3831): the memory-limit rule's
     * decision for each deployed application, as the landing app's component Memory card reads it.
     * {@code repository} narrows it to one repository's applications; null or blank decides them all.
     */
    public JsonNode memoryLimits(String repository) throws CliFailure, InterruptedException {
        String query = repository == null || repository.isBlank() ? ""
                : "?repository=" + URLEncoder.encode(repository.strip(), StandardCharsets.UTF_8);
        return client.get(uri("/maintenance/api/memory-limits" + query));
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
