package eu.wohlben.qits.cli.access.deployments;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.pact.consumer.GoldenMasters.Operation;

import java.io.ByteArrayOutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * <b>What {@code qits deployments settings} and {@code qits deployments database} ask
 * qits-deployments, and why</b> (epic qits-765, qits-1390; qits-2175): settings list, set, delete and
 * preview, database move, moves, move-status and abort (qits-2243), requests approve (qits-2268) and
 * decline (qits-2271), {@code qits deployments rollback} (qits-2779), {@code qits deployments redeploy}
 * and the application listing it resolves a name from (qits-3185), {@code qits deployments
 * decommission} and {@code decommissions} (qits-3529), {@code qits deployments resolver-drift}
 * (qits-3256) and its {@code align} (qits-3508), {@code qits deployments applications} and {@code list}
 * (qits-3659), and {@code qits egress grants list} (qits-2611, qits-2616, qits-2661), through {@link
 * DeploymentsApi}, written to {@code pacts/qits-platform-access-monorepo_qits-deployments-service.json}
 * once the provider records them.
 * <p>
 * Every row is pending until a pinned {@code qits-deployments-golden-masters} records its state.
 * The set row sends the recorded body ({@code {"value", "secret"}}) through the client, so the pact
 * holds the command's own body shape; the move row does the same with {@code {"application",
 * "resource", "server"}}, the members the command sends when they are given.
 */
public final class DeploymentsContract {

    /** An application with a plain and a secret setting in one environment. */
    static final String WITH_SETTINGS = "an application with settings in an environment";
    /** An application deployed in an environment whose settings changed since that deployment. */
    static final String SETTINGS_CHANGED = "an application whose settings changed since its deployment";

    /** An application with one database on the public server, which a move asks onto the private one. */
    static final String HOLDING_A_DATABASE = "an application holding a database";
    /** A deployment's move that finished: both sides counted, the source kept until its drop-after. */
    static final String MOVE_FINISHED = "a database move that finished";
    /** A move still running, as the golden master names the state abort asks against. */
    static final String MOVE_RUNNING = "a database move that is running";

    /** A deployment request whose release request held its deploy, waiting for a person to approve it (qits-2268). */
    static final String HELD_FOR_APPROVAL = "a deployment request held for approval";

    /** A deployment request waiting for a person to decline it (qits-2271). */
    static final String HELD_FOR_DECLINE = "a deployment request held for decline";

    /**
     * An application serving a newer version in a tier where an earlier one ({@code version}) served
     * before, start-first at both (qits-2779). Its {@code applicationId} is {@code <environmentId>:<name>}.
     */
    static final String ROLLBACK_VERSION = "an application serving with a rollback version";

    /**
     * An application ACTIVE in a tier, its deployment request on record (qits-3185). Its {@code
     * applicationId} is {@code <environmentId>:<name>}.
     */
    static final String RUNNING = "an application running in an environment";

    /** An application whose only deployment FAILED: nothing runs, so a decommission settles it (qits-3529). */
    static final String ONLY_DEPLOYMENT_FAILED = "an application whose only deployment failed";

    /** An application decommissioned once, its purge PURGED with one image removed (qits-3529). */
    static final String DECOMMISSIONED = "an application decommissioned with its artifacts purged";

    /** At least one repository's deployed version declares an outbound route (qits-2611). */
    static final String EGRESS_ONE_ROUTE = "an egress grant table with one route";
    /** No deployed version declares a route, and none is refused. */
    static final String EGRESS_EMPTY = "an empty egress grant table";
    /** One private service whose resolvers match and one whose next deployment rolls them (qits-3256). */
    static final String RESOLVER_DRIFT = "a private service whose resolvers drift";

    /** One ACTIVE deployment of one application in one environment (qits-3659: {@code qits deployments list}). */
    static final String DEPLOYED = "an application deployed in an environment";

    private static final CliPact BASE = CliPact.of("qits-deployments-goservice", "qits-deployments");

    /** What {@code move}'s line reads of the queued move. */
    static final List<String> MOVE_LINE = List.of("id", "applicationName", "resourceName", "sourceServer",
            "sourceDatabase", "targetServer", "targetDatabase", "state");

    /** What the moves table reads of each move. */
    static final List<String> MOVE = java.util.stream.Stream.concat(MOVE_LINE.stream(),
            java.util.stream.Stream.of("startedAt", "finishedAt", "dropAfter")).toList();

    /**
     * What move-status (and abort, the same {@code printMove}) reads besides {@link #MOVE}: the
     * counts, the kept copy, who asked, and the disk space a move or its abort reports.
     */
    static final List<String> MOVE_IN_FULL = List.of("environmentName", "specServer", "specDatabase",
            "keptDatabase", "origin", "requestedBy", "detail", "createdAt", "droppedAt", "sourceRows", "targetRows",
            "sourceCounts", "targetCounts", "sourceBytes", "targetFreeBytes", "volumeFreeBytes");

    /** What {@code requests approve} prints of the approved request, and of the deployment it queued. */
    static final List<String> APPROVED = List.of("deploymentRequest.id", "deploymentRequest.applicationName",
            "deploymentRequest.version", "deploymentRequest.releaseRequestQualifiedId", "deploymentRequest.qualityGate",
            "deploymentRequest.gateDetail", "deploymentRequest.approvedBy", "deploymentRequest.approvedAt",
            "deploymentRequest.deploymentId", "deploymentRequest.deploymentStatus", "deployment.id",
            "deployment.status");

    /** What {@code requests decline} prints of the declined request; {@code deployment} is always null. */
    static final List<String> DECLINED = List.of("deploymentRequest.id", "deploymentRequest.applicationName",
            "deploymentRequest.version", "deploymentRequest.releaseRequestQualifiedId", "deploymentRequest.qualityGate",
            "deploymentRequest.gateDetail", "deploymentRequest.declinedBy", "deploymentRequest.declinedAt");

    /** What {@code rollback}'s line reads of the queued rollback. */
    static final List<String> ROLLED_BACK = List.of("applicationName", "environmentId", "fromVersion", "toVersion",
            "deploymentId");

    /** What {@code redeploy}'s line reads of the queued redeploy. */
    static final List<String> REDEPLOYED = List.of("applicationName", "environmentId", "version", "deploymentId");

    /** What {@code retire}'s line reads of the queued retirement. */
    static final List<String> RETIRED = List.of("applicationName", "environmentId", "serviceName", "previousStatus");

    /** What {@code decommission} prints of the answer: its line and each deleted artifact. */
    static final List<String> DECOMMISSIONED_LINE = List.of("applicationName", "environmentId", "previousStatus",
            "removedArtifacts[].type", "removedArtifacts[].repository", "removedArtifacts[].name",
            "removedArtifacts[].versions");

    /** What {@code decommissions} prints of each run. */
    static final List<String> DECOMMISSION_RUN = List.of("decommissionedAt", "actor", "purgeOutcome", "repositories",
            "removed[].type", "removed[].name", "removed[].versions");

    /** What {@code redeploy} reads of each listed application to find the id of a name in an environment. */
    static final List<String> APPLICATION = List.of("id", "name", "environmentName");

    /** The settings table, and the mask that needs `secret`. */
    static final List<String> SETTING = List.of("application", "environment", "key", "value", "secret", "updatedBy");

    /** The egress grants table: what `qits egress grants list` reads of one route (qits-2661: principal, inject). */
    static final List<String> GRANT = List.of("principal", "application", "name", "target", "secret", "inject",
            "methods", "deployedVersion");

    @FunctionalInterface
    interface Call {
        void run(DeploymentsApi api, Map<String, String> params, Operation recorded) throws Exception;
    }

    private static CliRow.Call api(Call call) {
        return (url, recorded) -> call.run(new DeploymentsApi(new PlatformClient(Reached.CREDENTIAL), url),
                recorded.params(), recorded);
    }

    private static final Call LIST = (api, params, recorded) -> {
        JsonNode answer = api.settings(params.get("application"), params.get("environment"));
        List<JsonNode> settings = new ArrayList<>();
        answer.path("settings").forEach(settings::add);
        assertThat(settings).isNotEmpty().allSatisfy(s -> assertThat(s.path("key").asText()).isNotBlank());
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        SettingsCommand.printSettings(new PrintStream(bytes, true, StandardCharsets.UTF_8), settings);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("KEY");
    };

    private static final Call SET = (api, params, recorded) -> {
        JsonNode sent = CliRow.exampleBody(recorded);
        JsonNode stored = api.putSetting(params.get("application"), params.get("environment"), params.get("key"),
                sent.path("value").asText(), sent.path("secret").asBoolean());
        assertThat(stored.path("key").asText()).isEqualTo(params.get("key"));
    };

    private static final Call DELETE = (api, params, recorded) ->
            api.deleteSetting(params.get("application"), params.get("environment"), params.get("key"));

    private static final Call PREVIEW = (api, params, recorded) -> {
        JsonNode preview = api.previewSettings(params.get("application"), params.get("environment"), false);
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        SettingsCommand.printPreview(new PrintStream(bytes, true, StandardCharsets.UTF_8), preview);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("unchanged.")
                .contains("qits deployments redeploy --application " + preview.path("application").asText()
                        + " --environment " + preview.path("environment").asText());
    };

    private static final Call MOVE_DATABASE = (api, params, recorded) -> {
        JsonNode sent = CliRow.exampleBody(recorded);
        JsonNode answer = api.moveDatabase(sent.path("application").asText(), sent.path("resource").asText(null),
                sent.path("server").asText(null), sent.path("database").asText(null));
        assertThat(answer.path("move").path("id").asText()).isNotBlank();
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DatabaseCommand.printQueued(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("move-status --id");
    };

    private static final Call LIST_MOVES = (api, params, recorded) -> {
        JsonNode answer = api.databaseMoves(params.get("application"));
        List<JsonNode> moves = new ArrayList<>();
        answer.path("moves").forEach(moves::add);
        assertThat(moves).isNotEmpty().allSatisfy(m -> assertThat(m.path("id").asText()).isNotBlank());
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DatabaseCommand.printMoves(new PrintStream(bytes, true, StandardCharsets.UTF_8), moves);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("DROP AFTER");
    };

    private static final Call GET_MOVE = (api, params, recorded) -> {
        JsonNode answer = api.databaseMove(params.get("id"));
        assertThat(answer.path("move").path("id").asText()).isEqualTo(params.get("id"));
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DatabaseCommand.printMove(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer.path("move"));
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("TABLE");
    };

    /**
     * The door answers with the move as it stood when the abort was asked (its own state here,
     * not yet ABORTED): the provider undoes the running step after it answers.
     */
    private static final Call ABORT_MOVE = (api, params, recorded) -> {
        JsonNode answer = api.abortDatabaseMove(params.get("id"));
        assertThat(answer.path("move").path("id").asText()).isEqualTo(params.get("id"));
        assertThat(answer.path("move").path("state").asText()).isNotEqualTo("ABORTED");
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DatabaseCommand.printMove(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer.path("move"));
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains(answer.path("move").path("state").asText());
    };

    /** The approval queues the deployment: the gate is MET, and the deployment the request now names is QUEUED. */
    private static final Call APPROVE_REQUEST = (api, params, recorded) -> {
        JsonNode answer = api.approveDeploymentRequest(params.get("id"));
        assertThat(answer.path("deploymentRequest").path("id").asText()).isEqualTo(params.get("id"));
        assertThat(answer.path("deploymentRequest").path("qualityGate").asText()).isEqualTo("MET");
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        RequestsCommand.printApproved(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("approved by")
                .contains("deployment " + answer.path("deployment").path("id").asText() + ": ");
    };

    /** The decline settles the gate UNMET; the deployment the request names, if any, is left alone. */
    private static final Call DECLINE_REQUEST = (api, params, recorded) -> {
        JsonNode sent = CliRow.exampleBody(recorded);
        JsonNode answer = api.declineDeploymentRequest(params.get("id"), sent == null ? null : sent.path("note").asText(null));
        assertThat(answer.path("deploymentRequest").path("id").asText()).isEqualTo(params.get("id"));
        assertThat(answer.path("deploymentRequest").path("qualityGate").asText()).isEqualTo("UNMET");
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        RequestsCommand.printDeclined(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("declined by");
    };

    /**
     * The rollback queues one deployment of the state's earlier version, from the one serving; the
     * recorded body ({@code {"version", "reason"}}) is what the client sends.
     */
    private static final Call ROLLBACK = (api, params, recorded) -> {
        JsonNode sent = CliRow.exampleBody(recorded);
        JsonNode answer = api.rollbackApplication(params.get("applicationId"), sent.path("version").asText(),
                sent.path("reason").asText());
        assertThat(answer.path("toVersion").asText()).isEqualTo(params.get("version"));
        assertThat(answer.path("fromVersion").asText()).isNotBlank().isNotEqualTo(params.get("version"));
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        RollbackCommand.printQueued(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains(" back from ")
                .contains("replaces deployment " + answer.path("deploymentId").asText());
    };

    /** The listing carries the state's application, and its id resolves from its name and environment. */
    private static final Call LIST_APPLICATIONS = (api, params, recorded) -> {
        JsonNode answer = api.applications();
        JsonNode entry = null;
        for (JsonNode candidate : answer.path("applications")) {
            if (params.get("applicationId").equals(candidate.path("id").asText())) {
                entry = candidate;
            }
        }
        assertThat(entry).as("the state's application is listed").isNotNull();
        assertThat(RedeployCommand.idOf(answer, entry.path("name").asText(), entry.path("environmentName").asText()))
                .isEqualTo(params.get("applicationId"));
    };

    /** What {@code qits deployments applications} prints of each application (qits-3659). */
    static final List<String> APPLICATION_LINE = List.of("name", "environmentName", "environmentId", "repoId",
            "createdAt");

    /** What {@code qits deployments list} prints of each deployment (qits-3659); detail is null where it succeeded. */
    static final List<String> DEPLOYMENT_LINE = List.of("id", "applicationName", "version", "status", "createdAt",
            "finishedAt");

    /** {@code qits deployments applications}: the state's application, printed as the table prints it. */
    private static final Call APPLICATIONS = (api, params, recorded) -> {
        JsonNode answer = api.applications();
        assertThat(answer.path("applications")).isNotEmpty();
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        ApplicationsCommand.print(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("ENVIRONMENT ID")
                .contains(params.get("applicationName")).contains(params.get("environmentId"));
    };

    /** {@code qits deployments list --environment <id>}: the environment's deployment, printed. */
    private static final Call DEPLOYMENTS = (api, params, recorded) -> {
        JsonNode answer = api.deployments(params.get("environmentId"));
        assertThat(answer.path("deployments")).isNotEmpty();
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DeploymentsListCommand.print(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("STATUS")
                .contains(params.get("applicationName")).contains(params.get("version"));
    };

    /** The redeploy queues the serving version again and names the new deployment it queued. */
    private static final Call REDEPLOY = (api, params, recorded) -> {
        JsonNode answer = api.redeployApplication(params.get("applicationId"));
        // The answer's applicationId is not bound (the line never reads it): only REDEPLOYED reaches the mock.
        assertThat(answer.path("version").asText()).isNotBlank();
        assertThat(params.get("applicationId")).endsWith(":" + answer.path("applicationName").asText());
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        RedeployCommand.printQueued(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer, null);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).startsWith("Redeploying ")
                .contains("queued as deployment " + answer.path("deploymentId").asText());
    };

    /** The retirement names the application and the swarm service it removes. */
    private static final Call RETIRE = (api, params, recorded) -> {
        JsonNode answer = api.retireApplication(params.get("applicationId"));
        assertThat(answer.path("serviceName").asText()).isNotBlank();
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        RetireCommand.printQueued(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer, null);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).startsWith("Retiring ")
                .contains("removes service " + answer.path("serviceName").asText());
    };

    /**
     * The decommission sends {@code {}}, the recorded body: the command with no --repository. It
     * names the application and lists what it deleted.
     */
    private static final Call DECOMMISSION = (api, params, recorded) -> {
        JsonNode answer = api.decommissionApplication(params.get("applicationId"), List.of());
        assertThat(answer.path("removedArtifacts")).isNotEmpty();
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DecommissionCommand.print(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer, null);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).startsWith("Decommissioned " + params.get("applicationName"))
                .contains("Deleted for good:").contains("VERSIONS");
    };

    /** The history: one PURGED run, read as a row with what it removed. */
    private static final Call DECOMMISSIONS = (api, params, recorded) -> {
        JsonNode answer = api.decommissions(params.get("applicationId"));
        assertThat(answer.path("decommissions")).isNotEmpty()
                .allSatisfy(run -> assertThat(run.path("purgeOutcome").asText()).isNotBlank());
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DecommissionsCommand.print(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("OUTCOME").contains("PURGED");
    };

    /**
     * The repository, route name, target and methods are each read; a route with no secret is still
     * read, and so is its principal (qits-2661: an application route's own, never falling back here,
     * since the provider always sends one).
     */
    private static final Call LIST_EGRESS_GRANTS = (api, params, recorded) -> {
        JsonNode answer = api.egressGrants();
        List<JsonNode> routes = new ArrayList<>();
        answer.path("routes").forEach(routes::add);
        assertThat(routes).isNotEmpty().allSatisfy(route -> {
            assertThat(route.path("principal").asText()).isNotBlank();
            assertThat(route.path("application").asText()).isNotBlank();
            assertThat(route.path("name").asText()).isNotBlank();
            assertThat(route.path("target").asText()).isNotBlank();
            assertThat(route.path("deployedVersion").asText()).isNotBlank();
            assertThat(route.has("secret")).isTrue();
            assertThat(route.has("inject")).isTrue();
            assertThat(route.path("methods").isArray()).isTrue();
        });
    };

    /** No route is declared, and no repository's declaration is refused. */
    private static final Call LIST_EGRESS_GRANTS_EMPTY = (api, params, recorded) -> {
        JsonNode answer = api.egressGrants();
        assertThat(answer.path("routes")).isEmpty();
        assertThat(answer.path("refused")).isEmpty();
    };

    /** The report as `resolver-drift` prints it: every service with its live list and verdict. */
    private static final Call RESOLVER_DRIFT_READ = (api, params, recorded) -> {
        JsonNode answer = api.resolverDrift();
        assertThat(answer.path("wanted")).isNotEmpty();
        assertThat(answer.path("services")).isNotEmpty().allSatisfy(service -> {
            assertThat(service.path("service").asText()).isNotBlank();
            assertThat(ResolverDriftCommand.VERDICTS).contains(service.path("verdict").asText());
        });
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        ResolverDriftCommand.print(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("VERDICT");
    };

    /**
     * The alignment answers the report before the move (202), printed as `resolver-drift` prints it;
     * the recording holds a service it moves (rolling) and one it leaves (match).
     */
    private static final Call RESOLVER_ALIGN = (api, params, recorded) -> {
        JsonNode answer = api.alignResolvers();
        assertThat(answer.path("wanted")).isNotEmpty();
        assertThat(answer.path("services")).isNotEmpty().allSatisfy(service -> {
            assertThat(service.path("service").asText()).isNotBlank();
            assertThat(ResolverDriftCommand.VERDICTS).contains(service.path("verdict").asText());
        });
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        ResolverDriftCommand.print(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("VERDICT");
    };

    static final List<CliRow> ROWS = List.of(
            row("qits deployments settings list", WITH_SETTINGS, "listSettings", "settings", LIST)
                    .consumes(BASE.held(WITH_SETTINGS, "listSettings", SETTING.stream().map(p -> "settings[]." + p).toList()))
                    .request("GET /deployments/api/settings?application={application}&environment={environment}"),
            row("qits deployments settings set", WITH_SETTINGS, "putSetting", "putSetting", SET)
                    .consumes(BASE.held(WITH_SETTINGS, "putSetting", SETTING))
                    .request("PUT /deployments/api/settings/{application}/{environment}/{key}"),
            row("qits deployments settings delete", WITH_SETTINGS, "deleteSetting", "deleteSetting", DELETE)
                    .request("DELETE /deployments/api/settings/{application}/{environment}/{key}"),
            row("qits deployments settings preview", SETTINGS_CHANGED, "previewSettings", "previewSettings", PREVIEW)
                    .consumes(BASE.held(SETTINGS_CHANGED, "previewSettings", List.of(
                            "added[].key", "added[].value", "added[].secret",
                            "removed[].key", "removed[].value", "removed[].secret",
                            "changed[].key", "changed[].from", "changed[].to", "changed[].secret", "unchanged",
                            "application", "environment")))
                    .request("GET /deployments/api/settings/preview/{application}/{environment}"),
            row("qits deployments database move", HOLDING_A_DATABASE, "moveDatabase", "moveDatabase", MOVE_DATABASE)
                    .consumes(BASE.held(HOLDING_A_DATABASE, "moveDatabase",
                            java.util.stream.Stream.concat(MOVE_LINE.stream().map(p -> "move." + p), java.util.stream.Stream.of("note"))
                                    .toList()))
                    .request("POST /deployments/api/database-moves"),
            row("qits deployments database moves", MOVE_FINISHED, "listDatabaseMoves", "databaseMoves", LIST_MOVES)
                    .consumes(BASE.held(MOVE_FINISHED, "listDatabaseMoves", MOVE.stream().map(p -> "moves[]." + p).toList()))
                    .request("GET /deployments/api/database-moves?application={application}"),
            row("qits deployments database move-status", MOVE_FINISHED, "getDatabaseMove", "databaseMove", GET_MOVE)
                    .consumes(BASE.held(MOVE_FINISHED, "getDatabaseMove",
                            java.util.stream.Stream.concat(MOVE.stream(), MOVE_IN_FULL.stream()).map(p -> "move." + p).toList()))
                    .request("GET /deployments/api/database-moves/{id}"),
            row("qits deployments database abort", MOVE_RUNNING, "abortDatabaseMove", "abortDatabaseMove", ABORT_MOVE)
                    .consumes(BASE.held(MOVE_RUNNING, "abortDatabaseMove",
                            java.util.stream.Stream.concat(MOVE.stream(), MOVE_IN_FULL.stream()).map(p -> "move." + p).toList()))
                    .request("POST /deployments/api/database-moves/{id}/abort"),
            row("qits deployments requests approve", HELD_FOR_APPROVAL, "approveDeploymentRequest",
                    "approveDeploymentRequest", APPROVE_REQUEST)
                    .consumes(BASE.held(HELD_FOR_APPROVAL, "approveDeploymentRequest", APPROVED))
                    .request("POST /deployments/api/deployment-requests/{id}/approve"),
            row("qits deployments requests decline", HELD_FOR_DECLINE, "declineDeploymentRequest",
                    "declineDeploymentRequest", DECLINE_REQUEST)
                    .consumes(BASE.held(HELD_FOR_DECLINE, "declineDeploymentRequest", DECLINED))
                    .request("POST /deployments/api/deployment-requests/{id}/decline"),
            row("qits deployments rollback", ROLLBACK_VERSION, "rollbackApplication", "rollbackApplication", ROLLBACK)
                    .consumes(BASE.held(ROLLBACK_VERSION, "rollbackApplication", ROLLED_BACK))
                    .request("POST /deployments/api/applications/{applicationId}/rollback"),
            row("qits deployments redeploy", RUNNING, "listApplications", "applications", LIST_APPLICATIONS)
                    .consumes(BASE.held(RUNNING, "listApplications", APPLICATION.stream().map(p -> "applications[]." + p).toList()))
                    // The listing carries every application, and one not deployed in any environment has
                    // none: the provider answers null there, which idOf reads as no match.
                    .orNull("applications[].environmentName")
                    .request("GET /deployments/api/applications"),
            row("qits deployments redeploy", RUNNING, "redeployApplication", "redeployApplication", REDEPLOY)
                    .consumes(BASE.held(RUNNING, "redeployApplication", REDEPLOYED))
                    .request("POST /deployments/api/applications/{applicationId}/redeploy"),
            row("qits deployments retire", RUNNING, "listApplications", "applications", LIST_APPLICATIONS)
                    .consumes(BASE.held(RUNNING, "listApplications", APPLICATION.stream().map(p -> "applications[]." + p).toList()))
                    // As for redeploy: an application in no environment has a null environmentName.
                    .orNull("applications[].environmentName")
                    .request("GET /deployments/api/applications"),
            row("qits deployments retire", RUNNING, "retireApplication", "retireApplication", RETIRE)
                    .consumes(BASE.held(RUNNING, "retireApplication", RETIRED))
                    .request("POST /deployments/api/applications/{applicationId}/retire"),
            row("qits deployments decommission", RUNNING, "listApplications", "applications", LIST_APPLICATIONS)
                    .consumes(BASE.held(RUNNING, "listApplications", APPLICATION.stream().map(p -> "applications[]." + p).toList()))
                    .orNull("applications[].environmentName")
                    .request("GET /deployments/api/applications"),
            row("qits deployments decommission", ONLY_DEPLOYMENT_FAILED, "decommissionApplication",
                    "decommissionApplication", DECOMMISSION)
                    .consumes(BASE.held(ONLY_DEPLOYMENT_FAILED, "decommissionApplication", DECOMMISSIONED_LINE))
                    .request("POST /deployments/api/applications/{applicationId}/decommission"),
            row("qits deployments decommissions", RUNNING, "listApplications", "applications", LIST_APPLICATIONS)
                    .consumes(BASE.held(RUNNING, "listApplications", APPLICATION.stream().map(p -> "applications[]." + p).toList()))
                    .orNull("applications[].environmentName")
                    .request("GET /deployments/api/applications"),
            row("qits deployments decommissions", DECOMMISSIONED, "listDecommissions", "decommissions", DECOMMISSIONS)
                    .consumes(BASE.held(DECOMMISSIONED, "listDecommissions",
                            DECOMMISSION_RUN.stream().map(p -> "decommissions[]." + p).toList()))
                    .request("GET /deployments/api/applications/{applicationId}/decommissions"),
            row("qits deployments applications", RUNNING, "listApplications", "applications", APPLICATIONS)
                    .consumes(BASE.held(RUNNING, "listApplications",
                            APPLICATION_LINE.stream().map(p -> "applications[]." + p).toList()))
                    // As for redeploy: an application in no environment has none.
                    .orNull("applications[].environmentName", "applications[].environmentId")
                    .request("GET /deployments/api/applications"),
            row("qits deployments list", DEPLOYED, "listDeployments", "deployments", DEPLOYMENTS)
                    .consumes(BASE.held(DEPLOYED, "listDeployments",
                            DEPLOYMENT_LINE.stream().map(p -> "deployments[]." + p).toList()))
                    .request("GET /deployments/api/deployments?environmentId={environmentId}"),
            // The operationId is the provider's own (docs/openapi.yml), getEgressGrants: qits-2661 found it
            // named listEgressGrants here, which no golden master ever matches, so the row never went live.
            row("qits egress grants list", EGRESS_ONE_ROUTE, "getEgressGrants", "egressGrants", LIST_EGRESS_GRANTS)
                    .consumes(BASE.held(EGRESS_ONE_ROUTE, "getEgressGrants", GRANT.stream().map(p -> "routes[]." + p).toList()))
                    .request("GET /deployments/api/egress-grants"),
            row("qits egress grants list", EGRESS_EMPTY, "getEgressGrants", "egressGrants", LIST_EGRESS_GRANTS_EMPTY)
                    .request("GET /deployments/api/egress-grants"),
            row("qits deployments resolver-drift", RESOLVER_DRIFT, "getResolverDrift", "resolverDrift",
                    RESOLVER_DRIFT_READ)
                    .consumes(BASE.held(RESOLVER_DRIFT, "getResolverDrift", List.of("checkedAt",
                            "resolverApplications", "wanted", "services[].service", "services[].application",
                            "services[].live", "services[].verdict")))
                    .request("GET /deployments/api/resolver-drift"),
            row("qits deployments resolver-drift align", RESOLVER_DRIFT, "alignResolvers", "alignResolvers",
                    RESOLVER_ALIGN)
                    .consumes(BASE.held(RESOLVER_DRIFT, "alignResolvers", List.of("checkedAt",
                            "resolverApplications", "wanted", "services[].service", "services[].application",
                            "services[].live", "services[].verdict")))
                    .request("POST /deployments/api/resolver-drift/align"));

    public static final CliPact CONTRACT = BASE.client(DeploymentsApi.class).rows(ROWS);

    private static CliRow row(String command, String state, String operationId, String method, Call call) {
        return CliRow.of(command, state, operationId, "DeploymentsApi#" + method, api(call));
    }

    private DeploymentsContract() {
    }
}
