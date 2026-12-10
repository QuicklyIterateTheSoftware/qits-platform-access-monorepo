package eu.wohlben.qits.cli.access.deployments;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;

/**
 * The qits-deployments doors the CLI calls, read as JSON trees like every platform answer: the
 * settings ({@code /deployments/api/settings}, epic qits-765), the per-application, per-environment
 * values the deployer hands a service, and the database moves ({@code
 * /deployments/api/database-moves}, qits-2175), a held deployment request's approval or decline
 * ({@code /deployments/api/deployment-requests/{id}/approve}, qits-2268; {@code .../decline},
 * qits-2271), one application's rollback ({@code
 * /deployments/api/applications/{applicationId}/rollback}, qits-2779), one application's redeploy at its
 * serving version and the application listing it is resolved from ({@code
 * /deployments/api/applications}, qits-3185), one application's retirement ({@code
 * /deployments/api/applications/{applicationId}/retire}, qits-3261), its decommission and their history
 * ({@code .../decommission}, {@code .../decommissions}, qits-3529), one environment's deployments
 * ({@code /deployments/api/deployments}, qits-3659), and the egress grants every deployed repository declares ({@code
 * /deployments/api/egress-grants}, qits-2611).
 * <p>
 * A secret's {@code value} is null in every answer: the service never sends one back.
 */
public final class DeploymentsApi {

    private final PlatformClient client;
    private final String base;

    public DeploymentsApi(PlatformClient client, String base) {
        this.client = client;
        this.base = base;
    }

    /**
     * {@code {settings:[{application, environment, key, value, secret, updatedAt, updatedBy}]}}: the
     * application's settings, of every environment unless {@code environment} names one.
     */
    public JsonNode settings(String application, String environment) throws CliFailure, InterruptedException {
        String query = "?application=" + query(application)
                + (environment == null || environment.isBlank() ? "" : "&environment=" + query(environment));
        return client.get(uri("/deployments/api/settings" + query));
    }

    /** The stored row, its value null when it is a secret. The body is {@code {"value", "secret"}}. */
    public JsonNode putSetting(String application, String environment, String key, String value, boolean secret)
            throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        body.put("value", value);
        body.put("secret", secret);
        return client.put(uri(settingPath(application, environment, key)), body);
    }

    /** Nothing (204); 404 when no such setting is stored. */
    public JsonNode deleteSetting(String application, String environment, String key)
            throws CliFailure, InterruptedException {
        return client.delete(uri(settingPath(application, environment, key)));
    }

    /**
     * {@code {application, environment, added:[{key, value, secret}], removed:[{key, value, secret}],
     * changed:[{key, from, to, secret}], kept:[{key, value, secret}], unchanged}}: what the next
     * deployment of the application in the environment would hand it that the running one does not
     * have. {@code extras} asks for {@code ?extras=include}: the values the running deployment has
     * that no setting holds, listed under {@code kept}.
     */
    public JsonNode previewSettings(String application, String environment, boolean extras)
            throws CliFailure, InterruptedException {
        return client.get(uri("/deployments/api/settings/preview/" + segment(application) + "/" + segment(environment)
                + (extras ? "?extras=include" : "")));
    }

    /**
     * {@code {move: {id, applicationName, resourceName, sourceServer, sourceDatabase, targetServer,
     * targetDatabase, state, ...}, note}}: the move the service queued (202). {@code note} is not null
     * when the target overrides the application's spec. A member left null is not sent, so the service
     * defaults it from the live version's spec.
     */
    public JsonNode moveDatabase(String application, String resource, String server, String database)
            throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        body.put("application", application);
        putIfGiven(body, "resource", resource);
        putIfGiven(body, "server", server);
        putIfGiven(body, "database", database);
        // The door admits qits:agent and names its own refusal: the generic "reads but does not write"
        // line would say the opposite of what the door decides.
        return client.post(uri("/deployments/api/database-moves"), body, false);
    }

    /** {@code {moves: [move, ...]}}, newest first, at most 200: of one application, or of every one. */
    public JsonNode databaseMoves(String application) throws CliFailure, InterruptedException {
        return client.get(uri("/deployments/api/database-moves"
                + (application == null || application.isBlank() ? "" : "?application=" + query(application))));
    }

    /** {@code {move, note}}: one move in full, its per-table counts included; 404 when there is no such move. */
    public JsonNode databaseMove(String id) throws CliFailure, InterruptedException {
        return client.get(uri("/deployments/api/database-moves/" + segment(id)));
    }

    /**
     * {@code {move, note}}: the move stopped before its switch, the same shape {@link #databaseMove}
     * reads (202). 404 when there is no such move; 409 when it is QUEUED, already finished, or at
     * SWITCHING or later. Unlike {@link #moveDatabase}, this door refuses {@code qits:agent}, so the
     * generic "reads but does not write" 403 hint is correct here and kept.
     */
    public JsonNode abortDatabaseMove(String id) throws CliFailure, InterruptedException {
        return client.post(uri("/deployments/api/database-moves/" + segment(id) + "/abort"));
    }

    /**
     * {@code {deploymentRequest: {id, applicationName, version, qualityGate, gateDetail, approvedBy,
     * approvedAt, deploymentId, deploymentStatus, ...}, deployment: {id, status, ...}}} (qits-2268):
     * a deployment request held for a person's approval, approved, and the deployment it queued.
     * 404 when there is no such request; 409 when it is not held, its gate already settled, or its
     * version is no longer the application's newest release. No body: the address names the
     * request, as the provider records it.
     */
    public JsonNode approveDeploymentRequest(String id) throws CliFailure, InterruptedException {
        return client.post(uri("/deployments/api/deployment-requests/" + segment(id) + "/approve"));
    }

    /**
     * {@code {deploymentRequest: {id, applicationName, version, qualityGate, gateDetail, declinedBy,
     * declinedAt, ...}, deployment: null}} (qits-2271): a deployment request held for decline,
     * declined. 404 when there is no such request; 409 when it is not held, its gate already
     * settled, or a deployment request of the same release request was already approved. The
     * decision is final: nothing un-declines it. The body is {@code {"note": <note>}} when one is
     * given, else {@code {}}.
     */
    public JsonNode declineDeploymentRequest(String id, String note) throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        putIfGiven(body, "note", note);
        return client.post(uri("/deployments/api/deployment-requests/" + segment(id) + "/decline"), body);
    }

    /**
     * {@code {version, routes:[{principal, application, environment, deployedVersion, name, target,
     * secret, inject, methods}], refused:[{principal, application, deployedVersion, reason}]}}
     * (qits-2611, qits-2661): the egress grants declared in each repository's own {@code
     * .config/qits/egress.yml}, at the version deployed, and each project's own, in its wrapper's.
     * {@code principal} is {@code application:<application>} for an application route, else {@code
     * project:<projectId>}, whose own {@code application} is null. A route with no secret has null
     * {@code secret} and {@code inject}.
     */
    public JsonNode egressGrants() throws CliFailure, InterruptedException {
        return client.get(uri("/deployments/api/egress-grants"));
    }

    /**
     * {@code {applicationId, applicationName, environmentId, fromVersion, toVersion, deploymentId}}
     * (qits-2779, 202): one application in one environment queued back onto {@code version}, an
     * earlier one that served there; {@code deploymentId} is the ACTIVE deployment it replaces. The
     * id is {@code <environmentId>:<name>}, sent as one path segment with its colon as it is
     * ({@link #applicationSegment}). 400 without
     * a version or reason or with a reason over 500 characters; 404 when the id names no tier or
     * nothing was deployed; 409 when the version never served there or is serving, the application
     * is stop-first, undeclared at that tag, the deployer itself, has a deployment or database move
     * in flight, or nothing of it is ACTIVE; 502 when the git host could not be read. The body is
     * {@code {"version", "reason"}}. The door refuses {@code qits:agent}, so the generic 403 hint
     * is kept.
     */
    public JsonNode rollbackApplication(String applicationId, String version, String reason)
            throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        body.put("version", version.strip());
        body.put("reason", reason.strip());
        return client.post(uri("/deployments/api/applications/" + applicationSegment(applicationId) + "/rollback"), body);
    }

    /**
     * {@code {applications:[{id, name, environmentId, environmentName, ...}]}} (qits-3185): every
     * application the deployer deploys, one entry per tier. {@code redeploy} reads it to turn a name
     * and an environment into the {@code <environmentId>:<name>} id the door takes.
     */
    public JsonNode applications() throws CliFailure, InterruptedException {
        return client.get(uri("/deployments/api/applications"));
    }

    /**
     * {@code {deployments:[{id, applicationId, applicationName, version, commitSha, runId, status,
     * containerName, detail, createdAt, finishedAt, retiredSettings}]}} (qits-3659): one environment's
     * deployments, as the landing app's Components page reads them.
     */
    public JsonNode deployments(String environmentId) throws CliFailure, InterruptedException {
        return client.get(uri("/deployments/api/deployments?environmentId=" + query(environmentId)));
    }

    /**
     * {@code {applicationId, applicationName, environmentId, deploymentId, version}} (qits-3185,
     * 202): one application in one environment queued to be deployed again at {@code version}, the
     * one it is serving, with its current settings; {@code deploymentId} is the new deployment it
     * queued (qits-deployments-service-rr-293). No body. 400 for a malformed id; 404 when the id names no tier or nothing was
     * deployed; 409 when a deployment or database move of it is in flight, nothing of it is ACTIVE,
     * no request is on record for its version, or it is the deployer itself. The door refuses
     * {@code qits:agent}, so the generic 403 hint is kept.
     */
    public JsonNode redeployApplication(String applicationId) throws CliFailure, InterruptedException {
        return client.post(uri("/deployments/api/applications/" + applicationSegment(applicationId) + "/redeploy"));
    }

    /**
     * {@code {applicationId, applicationName, environmentId, serviceName, deploymentId, previousStatus}}
     * (qits-3261, 202): one application in one environment queued to be removed: its swarm service,
     * catalogue row, settings and idp client go, its databases and volumes stay. No body. 400 for a
     * malformed id; 404 when nothing was ever deployed for it or its tier is gone; 409 while a
     * deployment of it is in flight, or when it is the deployer itself.
     */
    public JsonNode retireApplication(String applicationId) throws CliFailure, InterruptedException {
        return client.post(uri("/deployments/api/applications/" + applicationSegment(applicationId) + "/retire"));
    }

    /**
     * {@code {applicationId, applicationName, environmentId, currentDeploymentId, previousStatus,
     * decommissionedIds, removedArtifacts:[{type, repository, name, versions}]}} (qits-3529, 200):
     * what is left of one application in one environment retired, and the artifacts it published
     * deleted for good. The deployer adds every repository its release ledger knows to the ones
     * given. The body is {@code {"repositories": [...]}}, or {@code {}} when none is given. 400 for
     * a malformed id or a repository that is not a repository name; 404 when nothing was ever
     * deployed for it; 409 while it is still deployed or the deploy worker has work for it; 502 when
     * it was retired but qits-artifacts could not purge (calling again retries).
     */
    public JsonNode decommissionApplication(String applicationId, java.util.List<String> repositories)
            throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        if (repositories != null && !repositories.isEmpty()) {
            var names = body.putArray("repositories");
            repositories.forEach(name -> names.add(name.strip()));
        }
        return client.post(uri("/deployments/api/applications/" + applicationSegment(applicationId) + "/decommission"),
                body);
    }

    /**
     * {@code {decommissions:[{id, applicationName, environmentId, actor, decommissionedAt,
     * repositories, purgeOutcome, removed, failureDetail}]}} (qits-3529): every decommission run of
     * one application in one environment, oldest first. {@code removed} is null when the purge
     * FAILED ({@code failureDetail} says why) and an empty list when nothing was left. An id with no
     * runs is an empty list; 400 for a malformed id. Read-only.
     */
    public JsonNode decommissions(String applicationId) throws CliFailure, InterruptedException {
        return client.get(uri("/deployments/api/applications/" + applicationSegment(applicationId) + "/decommissions"));
    }

    /**
     * {@code {checkedAt, resolverApplications, wanted, why, services:[{service, application, live,
     * verdict}]}} (qits-3256): each private service's live {@code --dns} list against the one a
     * deployment would hand it now, with what its next deployment does ({@code match}, {@code
     * rolling}, {@code recreate}, {@code none}, {@code unreadable}, {@code unknown}). Read-only; 503
     * when this runtime hands out no resolvers.
     */
    public JsonNode resolverDrift() throws CliFailure, InterruptedException {
        return client.get(uri("/deployments/api/resolver-drift"));
    }

    /**
     * {@code POST /deployments/api/resolver-drift/align} (qits-3270, qits-3508): queues a rolling
     * update for every private service the drift report marks {@code rolling}, onto the wanted
     * resolver list. Answers 202 with the report as it stood before the move, the shape {@link
     * #resolverDrift()} reads; 503 when this runtime hands out no resolvers.
     */
    public JsonNode alignResolvers() throws CliFailure, InterruptedException {
        return client.post(uri("/deployments/api/resolver-drift/align"));
    }

    private static void putIfGiven(ObjectNode body, String name, String value) {
        if (value != null && !value.isBlank()) {
            body.put(name, value.strip());
        }
    }

    private static String settingPath(String application, String environment, String key) {
        return "/deployments/api/settings/" + segment(application) + "/" + segment(environment) + "/" + segment(key);
    }

    private URI uri(String path) throws CliFailure {
        try {
            URI uri = URI.create(base + path);
            if (uri.getScheme() == null || uri.getHost() == null) {
                throw new IllegalArgumentException("no scheme or host");
            }
            return uri;
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + base + "' is not a usable deployments address.", CliFailure.USAGE);
        }
    }

    private static String query(String value) {
        return URLEncoder.encode(value.strip(), StandardCharsets.UTF_8);
    }

    /**
     * An application id ({@code <environmentId>:<name>}) as one path segment. The colon stays as it
     * is: RFC 3986 allows it in a segment, the provider records its own request with it literal, and
     * the pact mock compares the raw path, so {@code %3A} would match no recorded interaction
     * (qits-2779). Everything else is encoded as {@link #segment} does.
     */
    private static String applicationSegment(String value) {
        return segment(value).replace("%3A", ":");
    }

    private static String segment(String value) {
        return URLEncoder.encode(value.strip(), StandardCharsets.UTF_8).replace("+", "%20");
    }
}
