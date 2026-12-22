package eu.wohlben.qits.cli.access.targets;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.ArrayNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformClient.TextAnswer;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;

/**
 * qits-system-service's targets and leases doors, {@code /system/api} (epic qits-1481, dossier
 * "Targets in qits-system: data, doors, allocation"). Each method is one door, named by its
 * {@code operationId}, so a command and the door it calls are one call apart. The answers are read
 * as JSON trees; {@code listTargets} and {@code listLeases} answer a bare JSON array, never an
 * {@code {entries: […]}} envelope.
 * <p>
 * {@code createTarget} and {@code rotateTargetRegistrationToken} answer a one-time registration
 * token and the install line that embeds it (qits-1574). Their answer is handed back whole and
 * never quoted in a message: only {@code create} and {@code rotate-token} decide what is printed.
 * Since qits-1579, {@code rotateTargetRegistrationToken} also reinstalls a registered target's
 * runner (the target keeps its id; the old runner's client is decommissioned when the new one
 * registers), and both doors take an optional {@code slots} total for the install line's
 * QITS_SYSTEM_RUNNER_SLOTS.
 */
final class TargetsApi {

    static final String API = "/system/api";

    private final PlatformClient client;
    private final String base;

    TargetsApi(PlatformClient client, String base) {
        this.client = client;
        this.base = base;
    }

    /** {@code listTargets}: every target, by name. */
    JsonNode targets() throws CliFailure, InterruptedException {
        return client.get(uri(API + "/targets"));
    }

    /**
     * {@code createTarget}: {@code {name, description?, reservations?, slots?}}, a 201 {@code {target,
     * registrationToken, installLine}}. {@code slots} is the install line's QITS_SYSTEM_RUNNER_SLOTS;
     * left out, the service picks max(reported total, the reservations' sum).
     */
    JsonNode createTarget(JsonNode body) throws CliFailure, InterruptedException {
        return client.post(uri(API + "/targets"), body);
    }

    /**
     * {@code rotateTargetRegistrationToken}: a 200 of the same shape as createTarget. Works on a
     * REGISTERED target too (the new install line reinstalls the runner under the same id; the old
     * runner's client is decommissioned when the new one registers). With {@code slots} null, no
     * body is sent and the request is exactly what it always was; given, the body is {@code
     * {"slots": <n>}}, the install line's QITS_SYSTEM_RUNNER_SLOTS.
     */
    JsonNode rotateTargetRegistrationToken(String id, Integer slots) throws CliFailure, InterruptedException {
        URI uri = uri(targetPath(id) + "/registration-token");
        if (slots == null) {
            return client.post(uri);
        }
        return client.post(uri, JsonNodeFactory.instance.objectNode().put("slots", slots));
    }

    /** {@code getTarget}. */
    JsonNode target(String id) throws CliFailure, InterruptedException {
        return client.get(uri(targetPath(id)));
    }

    /**
     * {@code getTargetCapacity?slotType=RELEASE} (qits-3371): {@code {slotType, held, queued, grantable,
     * targets[]}}. For RELEASE, held and grantable are MB of release memory; queued counts the QUEUED
     * release leases, which wait for memory on any target and name none.
     */
    JsonNode releaseCapacity() throws CliFailure, InterruptedException {
        return client.get(uri(API + "/targets/capacity?slotType=RELEASE"));
    }

    /**
     * {@code patchTarget}: only the fields {@code change} carries. {@code maximums} (epic qits-1813)
     * is a hard ceiling per slot type, as opposed to {@code reservations}' floor: a key left out
     * keeps its value, an explicit JSON {@code null} clears it (no ceiling), and {@code 0} is a real
     * ceiling. HTTP 409 {@code MAXIMUM_BELOW_RESERVATION}: a maximum would be below that type's
     * reservation. HTTP 400 {@code SLOTS_EXCEED_MEMORY} (qits-2581): the target's reported memory can
     * never hold them; the message names the limit and is printed as given. {@code slots}
     * (qits-2940) is the operator's ceiling on the slots total, 0..1024, with the same three forms as a
     * maximum: left out keeps it, {@code null} clears it, a number sets it. {@code releaseMemory}
     * (qits-3371) is the MB the target offers to RELEASE leases: left out keeps it, {@code null} or
     * {@code 0} offers none; HTTP 400 {@code RELEASE_MEMORY_EXCEEDS_MEMORY} above the target's memory
     * less its node memory reserve.
     */
    JsonNode patchTarget(String id, JsonNode change) throws CliFailure, InterruptedException {
        return client.patch(uri(targetPath(id)), change, "application/json");
    }

    /**
     * {@code recalculateTargetSlots} (qits-2940): no body, a 200 with the target as it now is. The
     * service works the slots total out again from the target's memory, the operator's setting and
     * its runner's hello; a moved total is acked to the runner and may grant queued leases.
     */
    JsonNode recalculateTargetSlots(String id) throws CliFailure, InterruptedException {
        return client.post(uri(targetPath(id) + "/slots/recalculate"));
    }

    /**
     * {@code resetTargetNodeMirror} (qits-3021): {@code {mirror}}, a 202 with the target as it now is,
     * its {@code mirrorResets.<mirror>.generation} raised. The runner drops that cache at its next ack;
     * 400 UNKNOWN_MIRROR names no option there is a reset of.
     */
    JsonNode resetTargetNodeMirror(String id, String mirror) throws CliFailure, InterruptedException {
        return client.post(uri(targetPath(id) + "/node-mirror/reset"),
                JsonNodeFactory.instance.objectNode().put("mirror", mirror));
    }

    // --- maintenance (qits-3705) ---

    /**
     * {@code setTargetMaintenance}: {@code {startsAt?, until?, reason?, leases?}}, a 200 with the target as
     * it now is. No {@code startsAt} is now; no {@code until} is until cleared; no {@code leases} is DRAIN
     * (running leases finish, nothing new is granted), END ends them when the window starts. 400 for a
     * malformed or past instant, an until not after the start, or a reason over 1024 characters.
     */
    JsonNode setTargetMaintenance(String id, JsonNode body) throws CliFailure, InterruptedException {
        return client.post(uri(maintenancePath(id)), body);
    }

    /**
     * {@code clearTargetMaintenance}: ends the ad hoc window now, active or still to start, a 200 with
     * the target as it now is. Its schedules stay; clearing a target with no ad hoc window answers the
     * same.
     */
    JsonNode clearTargetMaintenance(String id) throws CliFailure, InterruptedException {
        return client.delete(uri(maintenancePath(id)));
    }

    /**
     * {@code listTargetMaintenanceSchedules}: the target's recurring windows, oldest first, a bare array
     * of {@code {id, days, start, end, zone, reason, createdBy, createdAt, nextStartsAt}}.
     */
    JsonNode maintenanceSchedules(String id) throws CliFailure, InterruptedException {
        return client.get(uri(maintenancePath(id) + "/schedules"));
    }

    /**
     * {@code addTargetMaintenanceSchedule}: {@code {days?, start, end, zone, reason?}}, a 201 with the
     * schedule. A scheduled window always drains. 400 for an unknown day, a time not HH:mm, an unknown
     * zone, or a target that holds 32 schedules already.
     */
    JsonNode addTargetMaintenanceSchedule(String id, JsonNode body) throws CliFailure, InterruptedException {
        return client.post(uri(maintenancePath(id) + "/schedules"), body);
    }

    /** {@code removeTargetMaintenanceSchedule}: a 204; a window of it active now ends with it. */
    JsonNode removeTargetMaintenanceSchedule(String id, String scheduleId) throws CliFailure, InterruptedException {
        return client.delete(uri(maintenancePath(id) + "/schedules/" + segment(scheduleId)));
    }

    /**
     * {@code setTargetRunnerImage} (qits-4294): {@code {runnerImage}}, a 200 with the target as it now is.
     * 400 for a reference that is not a tag of the service pin's repository, 404 for an unknown target.
     */
    JsonNode setTargetRunnerImage(String id, String runnerImage) throws CliFailure, InterruptedException {
        return client.put(uri(targetPath(id) + "/runner-image"),
                JsonNodeFactory.instance.objectNode().put("runnerImage", runnerImage));
    }

    /**
     * {@code clearTargetRunnerImage} (qits-4294): a 200 with the target as it now is, following the service
     * pin; a target with no image of its own is answered the same.
     */
    JsonNode clearTargetRunnerImage(String id) throws CliFailure, InterruptedException {
        return client.delete(uri(targetPath(id) + "/runner-image"));
    }

    /** {@code deleteTarget}: a 204. */
    JsonNode deleteTarget(String id) throws CliFailure, InterruptedException {
        return client.delete(uri(targetPath(id)));
    }

    /** {@code greenlightTarget}: no body. */
    JsonNode greenlightTarget(String id) throws CliFailure, InterruptedException {
        return client.post(uri(targetPath(id) + "/greenlight"));
    }

    /** {@code requestTargetHealthCheck}: no body (202 {@code {requestId}}). */
    JsonNode requestTargetHealthCheck(String id) throws CliFailure, InterruptedException {
        return client.post(uri(targetPath(id) + "/healthcheck"));
    }

    /** {@code requestTargetLoginCheck}: no body (202, no content). */
    JsonNode requestTargetLoginCheck(String id) throws CliFailure, InterruptedException {
        return client.post(uri(targetPath(id) + "/login-check"));
    }

    /**
     * {@code createSignIn}: {@code {"harness": "claude"|"kimi"}}, a 202 {@code SignInView}. 400 on
     * an unknown harness; 409 {@code TARGET_UNAVAILABLE} when the target is not connected; 409
     * {@code SIGN_IN_RUNNING} when a non-terminal sign-in for that target and harness already
     * exists (its {@code signInId} is named in the message).
     */
    JsonNode createSignIn(String targetId, String harness) throws CliFailure, InterruptedException {
        return client.post(uri(signInsPath(targetId)), JsonNodeFactory.instance.objectNode().put("harness", harness));
    }

    /** {@code getSignIn}: a 200 {@code SignInView}; 404 {@code SIGN_IN_NOT_FOUND}. */
    JsonNode getSignIn(String targetId, String signInId) throws CliFailure, InterruptedException {
        return client.get(uri(signInPath(targetId, signInId)));
    }

    /**
     * {@code postSignInCode}: {@code {"code": "..."}}, a 202 {@code SignInView}; 409
     * {@code SIGN_IN_NOT_AWAITING_CODE} unless the sign-in is {@code AWAITING_CODE}. Never logged:
     * the code is spendable once.
     */
    JsonNode postSignInCode(String targetId, String signInId, String code) throws CliFailure, InterruptedException {
        return client.post(uri(signInPath(targetId, signInId) + "/code"),
                JsonNodeFactory.instance.objectNode().put("code", code));
    }

    /**
     * {@code deleteSignIn}: a 202 {@code SignInView}, {@code CANCELLED} once the runner answers (the
     * service may set it at once).
     */
    JsonNode deleteSignIn(String targetId, String signInId) throws CliFailure, InterruptedException {
        return client.delete(uri(signInPath(targetId, signInId)));
    }

    /** {@code listLeases}: oldest first; each filter is left out when it is null or blank. */
    JsonNode leases(String targetId, String slotType, String state) throws CliFailure, InterruptedException {
        List<String> query = new ArrayList<>();
        add(query, "targetId", targetId);
        add(query, "slotType", slotType);
        add(query, "state", state);
        return client.get(uri(API + "/leases" + (query.isEmpty() ? "" : "?" + String.join("&", query))));
    }

    /** {@code getLease}: one lease, a 200 {@code LeaseDto}; 404 for no such lease, or one not the caller's. */
    JsonNode getLease(String id) throws CliFailure, InterruptedException {
        return client.get(uri(API + "/leases/" + segment(id)));
    }

    /**
     * {@code endLease}: a 200 {@code LeaseDto}, ENDING or ENDED; the reason, when given, as {@code
     * ?reason=} (epic qits-1621, dossier "CI cancel and lease end"). An operator (qits:admin,
     * qits:admin-agent, qits:desk-admin) ends any lease, and the service audits it; an ENDING lease
     * an operator ends goes ENDED at once. qits:system ends only its own (403 NOT_YOUR_LEASE).
     */
    JsonNode endLease(String id, String reason) throws CliFailure, InterruptedException {
        List<String> query = new ArrayList<>();
        add(query, "reason", reason);
        return client.delete(uri(API + "/leases/" + segment(id) + (query.isEmpty() ? "" : "?" + query.getFirst())));
    }

    /**
     * {@code getTargetsUsage} (qits-3963): every node's live use, {@code {targets: [{id, name, online,
     * connectionState, quarantined, cpu {busyPercent, cores}, memory {usedBytes, totalBytes}, storage
     * {usedBytes, totalBytes}, releaseMemory {total, used, free} or null, leases {running, queued},
     * sampledAt}], unplacedQueued}}. A figure the runner could not read, or has not sent, is null.
     */
    JsonNode usage() throws CliFailure, InterruptedException {
        return client.get(uri(API + "/targets/usage"));
    }

    // --- work volumes (qits-3212) ---

    /**
     * {@code listSwarmServices} (qits-3659): the platform swarm's services, a bare array of {@code {id,
     * name, mode, replicas, image, ports, updatedAt}}, as the landing app's System page and Components
     * page read them. {@code replicas} is {@code running/desired}; {@code updatedAt} may be null.
     */
    JsonNode swarmServices() throws CliFailure, InterruptedException {
        return client.get(uri(API + "/swarm/services"));
    }

    /**
     * {@code listWorkVolumes}: every work volume, ordered by owner then work key, a bare array of
     * {@code {ownerApp, workKey, targetId, volumeName, purgeRequestedAt}}; each filter is left out
     * when it is null or blank. An operator's read: qits:admin, qits:admin-agent or qits:desk-admin.
     */
    JsonNode workVolumes(String ownerApp, String targetId) throws CliFailure, InterruptedException {
        List<String> query = new ArrayList<>();
        add(query, "ownerApp", ownerApp);
        add(query, "targetId", targetId);
        return client.get(uri(API + "/work-volumes" + (query.isEmpty() ? "" : "?" + String.join("&", query))));
    }

    /**
     * {@code purgeWorkVolumeAsOperator}: any owner's work volume marked for purge, a 202 with the
     * volume; 404 for no such volume, 409 WORK_VOLUME_IN_USE while a lease of that work is GRANTED,
     * RUNNING, EXITED, FAILED or ENDING. Every call is a target_audit row (WORK_VOLUME_PURGE).
     */
    JsonNode purgeWorkVolume(String ownerApp, String workKey) throws CliFailure, InterruptedException {
        return client.delete(uri(API + "/work-volumes/" + segment(ownerApp) + "/" + segment(workKey)));
    }

    // --- docker (epic qits-1621, dossier "Docker over the runner socket") ---

    /** {@code listTargetContainers}: {@code docker ps -a} rows, labels redacted. */
    JsonNode containers(String targetId) throws CliFailure, InterruptedException {
        return client.get(uri(dockerPath(targetId) + "/containers"));
    }

    /** {@code inspectTargetContainer}: {@code docker inspect}, secrets redacted; 404 for no such container. */
    JsonNode container(String targetId, String name) throws CliFailure, InterruptedException {
        return client.get(uri(dockerPath(targetId) + "/containers/" + segment(name)));
    }

    /**
     * {@code targetContainerLogs}: {@code docker logs}, text/plain with {@code X-Qits-Truncated}.
     * {@code tail} and {@code since} are left out when null or blank.
     */
    TextAnswer containerLogs(String targetId, String name, Integer tail, String since)
            throws CliFailure, InterruptedException {
        List<String> query = new ArrayList<>();
        if (tail != null) {
            query.add("tail=" + tail);
        }
        add(query, "since", since);
        return client.getText(uri(dockerPath(targetId) + "/containers/" + segment(name) + "/logs"
                + (query.isEmpty() ? "" : "?" + String.join("&", query))));
    }

    /**
     * {@code execInTargetContainer}: {@code {argv, timeoutSeconds?}}, a 200 {@code {exitCode, stdout,
     * stderr, truncated}}. No TTY, no stdin; 400 for an empty argv.
     */
    JsonNode execInContainer(String targetId, String name, List<String> argv, Integer timeoutSeconds)
            throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        ArrayNode args = body.putArray("argv");
        argv.forEach(args::add);
        if (timeoutSeconds != null) {
            body.put("timeoutSeconds", timeoutSeconds);
        }
        return client.post(uri(dockerPath(targetId) + "/containers/" + segment(name) + "/exec"), body);
    }

    /** {@code stopTargetContainer}: {@code docker stop -t 10}, no body; 403 DOCKER_REFUSED for the runner's own. */
    JsonNode stopContainer(String targetId, String name) throws CliFailure, InterruptedException {
        return client.post(uri(dockerPath(targetId) + "/containers/" + segment(name) + "/stop"));
    }

    /** {@code removeTargetContainer}: {@code docker rm -f}; 403 DOCKER_REFUSED for the runner's own. */
    JsonNode removeContainer(String targetId, String name) throws CliFailure, InterruptedException {
        return client.delete(uri(dockerPath(targetId) + "/containers/" + segment(name)));
    }

    /** {@code listTargetVolumes}: {@code docker volume ls} rows, labels redacted. */
    JsonNode volumes(String targetId) throws CliFailure, InterruptedException {
        return client.get(uri(dockerPath(targetId) + "/volumes"));
    }

    /** {@code inspectTargetVolume}: {@code docker volume inspect} with its size, secrets redacted. */
    JsonNode volume(String targetId, String name) throws CliFailure, InterruptedException {
        return client.get(uri(dockerPath(targetId) + "/volumes/" + segment(name)));
    }

    /** {@code targetAudit}: the target's audit rows, newest first; {@code limit} left out when null. */
    JsonNode targetAudit(String targetId, Integer limit) throws CliFailure, InterruptedException {
        String query = limit == null ? "" : "?limit=" + limit;
        return client.get(uri(dockerPath(targetId) + "/audit" + query));
    }

    /**
     * {@code leaseLogs}: a lease's own log, {@code docker logs} of its container on its target.
     * 404 for no such lease, its container gone, or it is on no target; 409 TARGET_UNAVAILABLE.
     */
    TextAnswer leaseLogs(String leaseId, Integer tail, String since) throws CliFailure, InterruptedException {
        List<String> query = new ArrayList<>();
        if (tail != null) {
            query.add("tail=" + tail);
        }
        add(query, "since", since);
        return client.getText(uri(API + "/leases/" + segment(leaseId) + "/logs"
                + (query.isEmpty() ? "" : "?" + String.join("&", query))));
    }

    /**
     * How long {@link #diskUsage} waits: the service waits up to 135 s on the runner, because {@code
     * docker system df} walks every image, container and volume, so the CLI must outlast it to hear its
     * own 504 rather than give up first.
     */
    static final Duration DISK_USAGE_TIMEOUT = Duration.ofSeconds(150);

    /**
     * {@code targetDiskUsage} (qits-3677): {@code docker system df}, {@code {types: [{Type, TotalCount,
     * Active, Size, Reclaimable}]}} with docker's own size strings. 409 when the target is not
     * connected, 502 DOCKER_FAILED, 504 when the runner does not answer in time.
     */
    JsonNode diskUsage(String targetId) throws CliFailure, InterruptedException {
        return client.get(uri(dockerPath(targetId) + "/disk-usage"), DISK_USAGE_TIMEOUT);
    }

    /**
     * {@code targetVolumeSizes} (qits-3677): {@code docker system df -v}'s volume rows, {@code {volumes:
     * [{name, ownedBy, sizeBytes, links}], truncated?}}, a null size or link count where docker did not
     * measure. The service waits up to 135 s on the runner, so this GET is given {@link
     * #DISK_USAGE_TIMEOUT} too. 409 when the target is not connected, 502 DOCKER_FAILED, 504 when the
     * runner does not answer in time (a runner older than 2026.1211.111608 never does).
     */
    JsonNode volumeSizes(String targetId) throws CliFailure, InterruptedException {
        return client.get(uri(dockerPath(targetId) + "/volume-sizes"), DISK_USAGE_TIMEOUT);
    }

    /**
     * How long the garbage collection doors wait (qits-4262): the service waits up to 615 s on the
     * runner, so the CLI outlasts it to hear its own 504 rather than give up first.
     */
    static final Duration GC_TIMEOUT = Duration.ofSeconds(620);

    /**
     * {@code gcTargetImages} (qits-4262): the runner's image report with the {@code scope} it applied and
     * the {@code targetId}. {@code body} is {@code {dryRun, minAge?, keep, keepPrefixes}}. 404 no such
     * target, 409 offline or runner too old, 400 a bad body, 502 DOCKER_FAILED, 504 DOCKER_TIMEOUT.
     */
    JsonNode gcImages(String targetId, JsonNode body) throws CliFailure, InterruptedException {
        return client.post(uri(dockerPath(targetId) + "/gc/images"), body, GC_TIMEOUT);
    }

    /** {@code gcTargetVolumes} (qits-4262): the runner's volume report. {@code body} is {@code {dryRun, minAge?}}. */
    JsonNode gcVolumes(String targetId, JsonNode body) throws CliFailure, InterruptedException {
        return client.post(uri(dockerPath(targetId) + "/gc/volumes"), body, GC_TIMEOUT);
    }

    /**
     * {@code gcTargetBuildCache} (qits-4262): the runner's build cache report, the host's then each
     * builder's. {@code body} is {@code {dryRun, keepStorageBytes?, builderKeepStorageBytes?}}.
     */
    JsonNode gcBuildCache(String targetId, JsonNode body) throws CliFailure, InterruptedException {
        return client.post(uri(dockerPath(targetId) + "/gc/build-cache"), body, GC_TIMEOUT);
    }

    private static String dockerPath(String targetId) {
        return targetPath(targetId) + "/docker";
    }

    private static String targetPath(String id) {
        return API + "/targets/" + segment(id);
    }

    private static String maintenancePath(String targetId) {
        return targetPath(targetId) + "/maintenance";
    }

    private static String signInsPath(String targetId) {
        return targetPath(targetId) + "/sign-ins";
    }

    private static String signInPath(String targetId, String signInId) {
        return signInsPath(targetId) + "/" + segment(signInId);
    }

    private static void add(List<String> query, String name, String value) {
        if (value != null && !value.isBlank()) {
            query.add(name + "=" + segment(value));
        }
    }

    private URI uri(String path) throws CliFailure {
        try {
            URI resolved = URI.create(base + path);
            if (resolved.getScheme() == null || resolved.getHost() == null) {
                throw new IllegalArgumentException("no scheme or host");
            }
            return resolved;
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + base + "' is not a usable system address.", CliFailure.USAGE);
        }
    }

    private static String segment(String value) {
        return URLEncoder.encode(value, StandardCharsets.UTF_8).replace("+", "%20");
    }
}
