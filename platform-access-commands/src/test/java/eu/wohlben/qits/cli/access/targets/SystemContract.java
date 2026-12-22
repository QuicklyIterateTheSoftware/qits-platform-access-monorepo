package eu.wohlben.qits.cli.access.targets;

import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.InPlatformCli;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.daemon.Sleeper;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.session.Credential;
import eu.wohlben.qits.cli.session.Mode;
import eu.wohlben.qits.pact.consumer.GoldenMasters.Operation;

import java.io.InputStream;
import java.time.Clock;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.stream.Stream;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * <b>What {@code qits targets} asks qits-system, and why</b> (qits-2942, epic qits-1481), through
 * {@link TargetsApi}, written to {@code pacts/qits-platform-access-monorepo_qits-system-goservice.json}.
 * <p>
 * <b>Each row runs the command itself</b>, in the test's process against the pact mock
 * ({@link InPlatformCli}, {@code QITS_SYSTEM_URL} at the mock), and asserts what it prints. Every
 * command that names a target is given the recorded {@code targetId}, a UUID, so it makes the one
 * request its row records: {@code --target} by name first reads {@code listTargets}, and that lookup
 * is a row of its own ({@code qits targets show} in {@link #DECLARED}). {@code consumes} lists exactly
 * what the table form prints; {@code -o json} prints the answer as it came and reads no field of it,
 * so {@code docker inspect}, {@code docker volume}, {@code docker stop} and {@code docker rm} bind
 * nothing but their status.
 * <p>
 * <b>The sign-in loop</b> reads the target before it starts a sign-in, and the provider records no
 * state holding both a target that needs a sign-in and that sign-in's doors. So the loop's sign-in
 * calls are rows of {@link TargetsApi} itself, asserting what the loop reads of each view ({@code
 * signInId}, {@code state}, {@code url}, {@code userCode}); the command's own rows are the two it can
 * make alone: the target already signed in ({@link #DECLARED}), and, without {@code --target}
 * (qits-2905), the listing of the targets that are not, for the default harness (every recording
 * holds {@code lab} with claude PRESENT) and for {@code --harness kimi} (ABSENT).
 * <p>
 * <b>The lease doors are recorded with the owning service's bearer</b> ({@code authorization}), which
 * those rows send as their {@code Authorization} header: an operator's lease commands read the same
 * answer. {@code qits targets leases --target} is recorded without one.
 * <p>
 * <b>{@code qits targets recalculate}</b> (qits-2940) and the slots setting are recorded in {@link
 * #SIZED_BY_MEMORY}, which the pinned golden masters do not hold yet: those rows wait as pending until
 * qits-maintenance bumps {@code qits.system-golden-masters.version} past the qits-system-service
 * release that records it.
 * <p>
 * <b>{@code qits targets update --git-mirror}</b> (qits-3003) is recorded in {@link
 * #WITHOUT_NODE_MIRROR}, also not yet held by the pinned golden masters: it waits as pending the same
 * way, until that pin reaches the qits-system-service release that records the node mirror option.
 * <p>
 * <b>{@code qits targets reset-mirror}</b> (qits-3021) is recorded in {@link #KEEPING_NODE_MIRROR},
 * {@link #WITHOUT_NODE_MIRROR} and, refused with 400 UNKNOWN_MIRROR, {@link #DECLARED}, from
 * qits-system-service 2026.1206.202456 on.
 * <p>
 * <b>{@code qits targets update --artifacts-mirror}</b> and <b>{@code qits targets reset-mirror --mirror
 * artifacts}</b> (qits-3004) are recorded in {@link #WITHOUT_ARTIFACTS_MIRROR} and {@link
 * #KEEPING_ARTIFACTS_MIRROR}, from qits-system-service 2026.1207.4146 on; that release also moved the
 * unknown-mirror refusal in {@link #DECLARED} from {@code artifacts}, which now has a reset, to {@code
 * image}. Below that pin these rows wait as pending. {@code --image-mirror} (qits-3005) is recorded in
 * {@link #WITHOUT_IMAGE_MIRROR} the same way, on the same pin.
 * <p>
 * <b>{@code qits targets work-volumes list}</b> and <b>{@code purge}</b> (qits-3212, updated
 * qits-4213) are recorded in {@link #UNUSED_WORKSPACE_WORK_VOLUME} with the operator's bearer, so
 * the rows send no header of their own. The list prints each target by its name, which it reads from {@code listTargets} after the
 * list; the mock answers one request, so that row runs {@link TargetsApi#workVolumes} and the
 * command's own table rows with no names, which print the target's id. Both wait as pending until
 * {@code qits.system-golden-masters.version} reaches the qits-system-service release that records
 * the state.
 * <p>
 * <b>{@code qits targets swarm-services}</b> (qits-3659) is {@code listSwarmServices} in {@link
 * #SINGLE_NODE_SWARM} and {@link #NO_SWARM_SERVICES}, the states the landing app's Components page
 * reads it in.
 * <p>
 * <b>Release memory</b> (qits-3532). {@code qits targets leases} and {@code leases show} print a
 * release lease's work key and MB in {@link #RUNNING_RELEASE_LEASE} and {@link #QUEUED_RELEASE_LEASE}.
 * {@code list} and {@code show} read {@code getTargetCapacity?slotType=RELEASE} for the release queue
 * only when a target offers release memory, and no pinned recording holds such a target in {@code
 * listTargets}, {@code getTarget} or a {@code patchTarget} with {@code releaseMemory}: the capacity
 * read is a row of {@link TargetsApi} itself, and the target's {@code releaseMemory} is bound only as
 * the null the recorded targets carry. {@code update --release-memory} has no row until qits-system
 * records such a patch.
 */
public final class SystemContract {

    // --- the states -----------------------------------------------------------------------------

    static final String DECLARED = "a declared target";
    static final String QUARANTINED = "a quarantined target";
    static final String CONNECTED = "a connected target";
    static final String OWN_RESERVE = "a target with its own memory reserve";
    static final String NO_TARGET = "no target";
    static final String UNREGISTERED = "an unregistered runner";
    static final String REGISTERED = "a registered runner";
    static final String AWAITING_CODE = "a connected target with a claude sign-in awaiting its code";
    static final String WITH_LEASES = "a connected target with leases";
    static final String RUNNING_LEASE = "a running workspace lease";
    static final String LEASE_CONTAINER = "a connected target with a lease container";
    /** qits-2940's state: a target whose slots total follows its memory. Pending at the pin. */
    static final String SIZED_BY_MEMORY = "a target sized by its memory";
    /** qits-3003's states: a target's node mirror option. Pending until the pin reaches it. */
    static final String WITHOUT_NODE_MIRROR = "a target without a node mirror";
    /** qits-3021's other state: a target keeping a node mirror, whose cache a reset drops and clones afresh. */
    static final String KEEPING_NODE_MIRROR = "a target keeping a node mirror";
    /** qits-3004's states: a target's artifacts mirror option, and the reset of its cache. */
    static final String WITHOUT_ARTIFACTS_MIRROR = "a target without an artifacts mirror";
    static final String KEEPING_ARTIFACTS_MIRROR = "a target keeping an artifacts mirror";
    /** qits-3005's state: a target's image mirror option. Pending until the pin reaches it. */
    static final String WITHOUT_IMAGE_MIRROR = "a target without an image mirror";
    /** qits-4213: a workspace's work volume no lease holds. */
    static final String UNUSED_WORKSPACE_WORK_VOLUME = "an unused workspace work volume";
    /** qits-3371's states: a release lease, running on a target or queued for release memory. */
    static final String RUNNING_RELEASE_LEASE = "a running release lease";
    static final String QUEUED_RELEASE_LEASE = "a queued release lease";

    /**
     * qits-4262's states, named for what the target does BEFORE the call: one cleaning its whole node (NODE; the
     * recorded patch sets OWN) and one cleaning only its own resources (OWN; the recorded patch sets NODE).
     * Recorded by qits-system-goservice; pending until {@code qits.system-golden-masters.version} reaches it.
     */
    static final String CLEANING_WHOLE_NODE = "a target cleaning its whole node";
    static final String CLEANING_OWN = "a target cleaning only its own resources";

    /** The platform swarm with two services (qits-3659: {@code qits targets swarm-services}). */
    static final String SINGLE_NODE_SWARM = "a single-node swarm";
    /** The platform swarm with none. */
    static final String NO_SWARM_SERVICES = "a swarm running no services";
    /**
     * qits-3963's state: a target whose runner sent its live use, with a release lease on it and one
     * queued for any target. {@code qits targets usage} and the landing app's nodes panel read it.
     */
    static final String REPORTING_USAGE = "a target reporting its usage";

    /**
     * qits-3705's states: a target held by an ad hoc window until it is ended, and one with a recurring
     * window besides. Recorded by qits-system-goservice from 2026.1217.175428 on.
     */
    static final String IN_MAINTENANCE = "a target in maintenance";
    static final String MAINTENANCE_SCHEDULE = "a target with a maintenance schedule";

    /**
     * qits-4294's state: a target pinned to a runner image of its own, whose pin's source is TARGET. Recorded
     * by qits-system-goservice; pending until {@code qits.system-golden-masters.version} reaches it.
     */
    static final String OWN_RUNNER_IMAGE = "a target pinned to its own runner image";
    /** The image that state's recorded PUT sets. */
    static final String PINNED_IMAGE = "registry.qits.wohlben.eu/qits/qits-system-runner:2026.1223.7";
    /** The image that state seeds before any call: what its recorded GET reads. */
    static final String STATE_IMAGE = "registry.qits.wohlben.eu/qits/qits-system-runner:2026.1023.1";

    private static final CliPact BASE = CliPact.of("qits-system-goservice", "qits-system");

    // --- what each command prints ---------------------------------------------------------------

    /** {@code TargetsCommand.slots}: used over reserved, a maximum where set, then the total. */
    static final List<String> SLOTS = List.of("reservations.workspace", "reservations.desk",
            "maximums.workspace", "maximums.desk", "used.workspace", "used.desk",
            "slotsTotal");

    /** One line of {@code qits targets list}. */
    static final List<String> TARGET_LINE = concat(List.of("name", "connected", "connectionState", "runnerVersion"), SLOTS,
            List.of("releaseMemory", "hostCleanup", "login.claude", "login.kimi", "quarantined", "maintenance.active",
                    "maintenance.kind", "maintenance.until", "maintenance.reason", "maintenanceWindow.startsAt",
                    "maintenanceSchedules[].nextStartsAt"));

    /**
     * What {@code show} prints of a target's maintenance (qits-3705): the window that holds it now, its
     * ad hoc window and its schedules. Bound only where the recording holds them, as an older provider
     * sends none of them.
     */
    static final List<String> MAINTENANCE = List.of("maintenance.active", "maintenance.kind",
            "maintenance.scheduleId", "maintenance.startedAt", "maintenance.until", "maintenance.leases",
            "maintenance.startedBy", "maintenance.reason", "maintenanceWindow.startsAt", "maintenanceWindow.until",
            "maintenanceWindow.leases", "maintenanceWindow.active", "maintenanceWindow.setBy",
            "maintenanceWindow.setAt", "maintenanceWindow.reason", "maintenanceSchedules[].id",
            "maintenanceSchedules[].days", "maintenanceSchedules[].start", "maintenanceSchedules[].end",
            "maintenanceSchedules[].zone", "maintenanceSchedules[].nextStartsAt", "maintenanceSchedules[].reason");

    /** What {@code runner-image set} and {@code clear} print of the target: its name, runner and pin. */
    static final List<String> RUNNER_IMAGE = List.of("id", "name", "runnerVersion", "runnerImage",
            "runnerPin.version", "runnerPin.image", "runnerPin.source");

    /** What {@code maintenance schedule list} prints of each schedule, and {@code schedule add} of its own. */
    static final List<String> SCHEDULE = List.of("id", "days", "start", "end", "zone", "nextStartsAt", "reason",
            "createdBy");

    /**
     * {@code TargetsCommand.printTarget}, what {@code show} and {@code recalculate} print. {@code
     * memory.memoryMaxBytes} is read only once the target has reported its memory ({@code
     * memory.reportedAt}), and the {@code slots} breakdown (qits-2940) only where the answer has one:
     * each is bound where the recording holds it. So are {@code connectionState} and the {@code
     * upgrading*} fields (qits-3630), which an older provider does not send: the command then reads
     * {@code connected} alone.
     */
    static final List<String> TARGET = concat(List.of("id", "name", "description", "connected", "connectedSince",
                    "connectionState", "upgradingFrom", "upgradingTo", "upgradingSince", "runnerVersion"), SLOTS,
            List.of("slots.source", "slots.setting", "slots.byMemory", "slots.reported", "credentialVolume",
                    "login.claude", "login.kimi", "loginCommand", "kimiLoginCommand", "quarantined",
                    "quarantineReason", "registered", "registeredAt", "lastSeenAt", "lastHealthCheckAt",
                    "lastHealthCheckOk", "memory.nodeOomKills", "memory.kernelOomKills", "memory.reportedAt",
                    "memory.nodeMemoryReserveBytes", "releaseMemory", "hostCleanup", "createdAt"), MAINTENANCE);

    /** {@code qits targets update}'s one line: the name, the slots and the description. */
    static final List<String> UPDATED = concat(List.of("name", "description"), SLOTS);

    /** What create and rotate-token read: the install line, and which target it is for. */
    static final List<String> INSTALL_LINE = List.of("target.name", "target.id", "installLine");

    /** One line of {@code qits targets leases}. */
    static final List<String> LEASE_LINE = List.of("[].id", "[].slotType", "[].ownerApp", "[].ownerRef",
            "[].workKey", "[].state", "[].releaseMemory", "[].detail", "[].resolvers", "[].resolversStale",
            "[].requestedAt");

    /**
     * {@code LeasesCommand.printLease}, what {@code leases show} and {@code leases end} print. {@code
     * oomScope} and {@code oomKilled} are read only once {@code oomKills} is set, which no recording
     * holds.
     */
    static final List<String> LEASE = List.of("id", "slotType", "ownerApp", "ownerRef", "state", "detail",
            "resolvers", "resolversStale", "targetId", "projectId", "workKey", "releaseMemory", "priority", "exitCode",
            "oomKills",
            "memoryPeakBytes", "requestedAt", "grantedAt", "startedAt", "endedAt");

    /** What {@code work-volumes list} and {@code purge} print of a work volume (qits-3212). */
    static final List<String> WORK_VOLUME = List.of("ownerApp", "workKey", "targetId", "volumeName",
            "purgeRequestedAt");

    /** What the sign-in loop reads of a sign-in view; {@code detail} only once it failed. */
    static final List<String> SIGN_IN = List.of("signInId", "state", "url", "userCode");

    // --- the calls ------------------------------------------------------------------------------

    /** The command, against the mock, with the recorded {@code params}; asserts what it printed. */
    @FunctionalInterface
    interface Command {
        void run(Run cli, Map<String, String> params) throws Exception;
    }

    /** {@code qits targets <args>} against the mock. */
    @FunctionalInterface
    interface Run {
        InPlatformCli.Result targets(String... args);
    }

    private static CliRow.Call command(Command command) {
        return (url, recorded) -> command.run(args -> InPlatformCli.run(credential(recorded),
                Map.of("QITS_SYSTEM_URL", url), prepend("targets", args)), recorded.params());
    }

    /** {@link TargetsApi} itself, for the sign-in loop's calls. */
    @FunctionalInterface
    interface ApiCall {
        void run(TargetsApi api, Map<String, String> params, Operation recorded) throws Exception;
    }

    private static CliRow.Call api(ApiCall call) {
        return (url, recorded) -> call.run(new TargetsApi(new PlatformClient(credential(recorded)), url),
                recorded.params(), recorded);
    }

    /**
     * The bearer every row sends: the state's own ({@code authorization}) where the state has one,
     * which a row whose request the provider recorded with it sends as its {@code Authorization}
     * header; else {@link Reached#CREDENTIAL}'s, which the pact does not hold. Either way {@link
     * Reached} sees the call.
     */
    private static Credential credential(Operation recorded) {
        String authorization = recorded.params().get("authorization");
        if (authorization == null) {
            return Reached.CREDENTIAL;
        }
        String bearer = authorization.substring("Bearer ".length());
        return () -> {
            Reached.CREDENTIAL.bearer();
            return bearer;
        };
    }

    private static Command printing(String... args) {
        return (cli, params) -> {
            InPlatformCli.Result result = cli.targets(expand(args, params));
            assertThat(result.exit()).as(result.err()).isZero();
        };
    }

    private static Command prints(String[] args, String... expected) {
        return (cli, params) -> {
            InPlatformCli.Result result = cli.targets(expand(args, params));
            assertThat(result.exit()).as(result.err()).isZero();
            for (String each : expected) {
                assertThat(result.out()).contains(expand(each, params));
            }
        };
    }

    private static Command refused(int status, String says, String... args) {
        return (cli, params) -> {
            InPlatformCli.Result result = cli.targets(expand(args, params));
            assertThat(result.exit()).as(result.out()).isEqualTo(1);
            assertThat(result.err()).contains("HTTP " + status).contains(says);
        };
    }

    private static String[] args(String... args) {
        return args;
    }

    // --- the table ------------------------------------------------------------------------------

    static final List<CliRow> ROWS = rows();

    private static List<CliRow> rows() {
        List<CliRow> rows = new ArrayList<>();

        // list, show (and its lookup by name), recalculate
        rows.add(row("qits targets list", DECLARED, "listTargets", "targets",
                prints(args("list"), "NAME", "lab", "ws 0/2, desk 0/1, total 0/6",
                        "claude:PRESENT kimi:ABSENT"))
                .consumes(BASE.held(DECLARED, "listTargets", each(TARGET_LINE))).anyLength("$"));
        rows.add(lookupRow("qits targets show", DECLARED).consumes("[].id", "[].name").anyLength("$"));
        rows.add(row("qits targets show", DECLARED, "getTarget", "target",
                prints(args("show", "--target", "{targetId}"), "lab", "the lab box", "PRESENT", "ABSENT",
                        "node memory reserve"))
                .consumes(BASE.held(DECLARED, "getTarget", TARGET)));
        rows.add(row("qits targets show", SIZED_BY_MEMORY, "getTarget", "target",
                prints(args("show", "--target", "{targetId}"), "(memory; setting -, by memory 5, reported 6)"))
                .consumes(BASE.held(SIZED_BY_MEMORY, "getTarget", TARGET))
                .request("GET /system/api/targets/{targetId}"));
        rows.add(row("qits targets recalculate", SIZED_BY_MEMORY, "recalculateTargetSlots", "recalculateTargetSlots",
                prints(args("recalculate", "--target", "{targetId}"), "(memory; setting -, by memory 5, reported 6)"))
                .consumes(BASE.held(SIZED_BY_MEMORY, "recalculateTargetSlots", TARGET))
                .request("POST /system/api/targets/{targetId}/slots/recalculate"));

        // create and rotate-token: the install line alone on stdout
        rows.add(row("qits targets create", NO_TARGET, "createTarget", "createTarget",
                (cli, params) -> {
                    InPlatformCli.Result result = cli.targets("create", "--name", "lab", "--description", "the lab box",
                            "--reserved-workspace", "2", "--reserved-desk", "1");
                    assertThat(result.exit()).as(result.err()).isZero();
                    assertThat(result.out()).startsWith("curl ").contains("QITS_SYSTEM_RUNNER_REGISTRATION_TOKEN");
                    assertThat(result.err()).contains("Install line for target lab (");
                })
                .consumes(INSTALL_LINE)
                // qits-4010: the ci slot type is gone; the provider records its request with it until its
                // golden masters drop it, and ignores it.
                .sendsWithout("reservations.ci"));
        rows.add(row("qits targets rotate-token", UNREGISTERED, "rotateTargetRegistrationToken",
                "rotateTargetRegistrationToken", installLine("rotate-token", "--target", "{runnerId}"))
                .consumes(BASE.held(UNREGISTERED, "rotateTargetRegistrationToken", INSTALL_LINE)));
        rows.add(row("qits targets rotate-token", REGISTERED, "rotateTargetRegistrationToken",
                "rotateTargetRegistrationToken", installLine("rotate-token", "--target", "{runnerId}", "--slots", "2"))
                .consumes(BASE.held(REGISTERED, "rotateTargetRegistrationToken", INSTALL_LINE)));

        // update
        rows.add(row("qits targets update", DECLARED, "patchTarget", "patchTarget",
                prints(args("update", "--target", "{targetId}", "--description", "the lab box, rebuilt",
                        "--reserved-desk", "0"), "Target lab: ws 0/2, desk 0/0"))
                .consumes(UPDATED));
        rows.add(row("qits targets update", CONNECTED, "patchTarget", "patchTarget",
                prints(args("update", "--target", "{targetId}", "--node-memory-reserve", "9g"), "Target "))
                .consumes(UPDATED));
        rows.add(row("qits targets update", OWN_RESERVE, "patchTarget", "patchTarget",
                prints(args("update", "--target", "{targetId}", "--node-memory-reserve", "none"), "Target "))
                .consumes(UPDATED));
        rows.add(row("qits targets update", SIZED_BY_MEMORY, "patchTarget", "patchTarget",
                prints(args("update", "--target", "{targetId}", "--slots", "2"), "Target "))
                .consumes(UPDATED)
                .request("PATCH /system/api/targets/{targetId}"));
        rows.add(row("qits targets update", WITHOUT_NODE_MIRROR, "patchTarget", "patchTarget",
                prints(args("update", "--target", "{targetId}", "--git-mirror", "on"), "Target "))
                .consumes(UPDATED)
                .request("PATCH /system/api/targets/{targetId}"));
        rows.add(row("qits targets update", WITHOUT_ARTIFACTS_MIRROR, "patchTarget", "patchTarget",
                prints(args("update", "--target", "{targetId}", "--artifacts-mirror", "on"), "Target "))
                .consumes(UPDATED)
                .request("PATCH /system/api/targets/{targetId}"));
        rows.add(row("qits targets update", KEEPING_ARTIFACTS_MIRROR, "patchTarget", "patchTarget",
                prints(args("update", "--target", "{targetId}", "--artifacts-mirror", "off"), "Target "))
                .consumes(UPDATED)
                .request("PATCH /system/api/targets/{targetId}"));
        rows.add(row("qits targets update", WITHOUT_IMAGE_MIRROR, "patchTarget", "patchTarget",
                prints(args("update", "--target", "{targetId}", "--image-mirror", "on"), "Target "))
                .consumes(UPDATED)
                .request("PATCH /system/api/targets/{targetId}"));

        // host cleanup (qits-4262): --host-cleanup, and what list and show print of it
        rows.add(row("qits targets update", CLEANING_WHOLE_NODE, "patchTarget", "patchTarget",
                prints(args("update", "--target", "{targetId}", "--host-cleanup", "OWN"), "Target "))
                .consumes(UPDATED)
                .request("PATCH /system/api/targets/{targetId}"));
        rows.add(row("qits targets update", CLEANING_OWN, "patchTarget", "patchTarget",
                prints(args("update", "--target", "{targetId}", "--host-cleanup", "NODE"), "Target "))
                .consumes(UPDATED)
                .request("PATCH /system/api/targets/{targetId}"));
        rows.add(row("qits targets show", CLEANING_WHOLE_NODE, "getTarget", "target",
                prints(args("show", "--target", "{targetId}"), "host cleanup", "NODE"))
                .consumes(BASE.held(CLEANING_WHOLE_NODE, "getTarget", TARGET))
                .request("GET /system/api/targets/{targetId}"));

        // reset-mirror (qits-3021): with the option on or off, and an option there is no reset of
        rows.add(row("qits targets reset-mirror", KEEPING_NODE_MIRROR, "resetTargetNodeMirror",
                "resetTargetNodeMirror", prints(args("reset-mirror", "--target", "{targetId}", "--mirror", "git"),
                        "to reset its git node mirror (generation 1)", "asynchronously"))
                .consumes("mirrorResets.git.generation"));
        rows.add(row("qits targets reset-mirror", WITHOUT_NODE_MIRROR, "resetTargetNodeMirror",
                "resetTargetNodeMirror", prints(args("reset-mirror", "--target", "{targetId}", "--mirror", "git"),
                        "to reset its git node mirror (generation 1)"))
                .consumes("mirrorResets.git.generation"));
        rows.add(row("qits targets reset-mirror", DECLARED, "resetTargetNodeMirror", "resetTargetNodeMirror",
                refused(400, "There is no node mirror 'image' to reset", "reset-mirror", "--target",
                        "{targetId}", "--mirror", "image"))
                .consumes("message"));
        // reset-mirror --mirror artifacts (qits-3004): the artifacts cache, with its option on or off
        rows.add(row("qits targets reset-mirror", KEEPING_ARTIFACTS_MIRROR, "resetTargetNodeMirror",
                "resetTargetNodeMirror", prints(args("reset-mirror", "--target", "{targetId}", "--mirror",
                        "artifacts"), "to reset its artifacts node mirror (generation 1)", "asynchronously"))
                .consumes("mirrorResets.artifacts.generation"));
        rows.add(row("qits targets reset-mirror", WITHOUT_ARTIFACTS_MIRROR, "resetTargetNodeMirror",
                "resetTargetNodeMirror", prints(args("reset-mirror", "--target", "{targetId}", "--mirror",
                        "artifacts"), "to reset its artifacts node mirror (generation 1)"))
                .consumes("mirrorResets.artifacts.generation"));

        // greenlight, healthcheck, login-check, delete
        rows.add(row("qits targets greenlight", QUARANTINED, "greenlightTarget", "greenlightTarget",
                prints(args("greenlight", "--target", "{targetId}"), "is out of quarantine."))
                .consumes("quarantined"));
        rows.add(row("qits targets healthcheck", CONNECTED, "requestTargetHealthCheck", "requestTargetHealthCheck",
                prints(args("healthcheck", "--target", "{targetId}"), "Queued a health check on target ")));
        rows.add(row("qits targets healthcheck", DECLARED, "requestTargetHealthCheck", "requestTargetHealthCheck",
                refused(409, "is not connected", "healthcheck", "--target", "{targetId}"))
                .consumes("message"));
        rows.add(row("qits targets login-check", CONNECTED, "requestTargetLoginCheck", "requestTargetLoginCheck",
                prints(args("login-check", "--target", "{targetId}"), "to check its credential volume's sign-in.")));
        rows.add(row("qits targets login-check", DECLARED, "requestTargetLoginCheck", "requestTargetLoginCheck",
                refused(409, "is not connected", "login-check", "--target", "{targetId}"))
                .consumes("message"));
        rows.add(row("qits targets delete", DECLARED, "deleteTarget", "deleteTarget",
                prints(args("delete", "--target", "{targetId}"), "Deleted target ")));

        // sign-in: the command's own reads, then the loop's sign-in doors
        rows.add(row("qits targets sign-in", DECLARED, "getTarget", "target",
                prints(args("sign-in", "--target", "{targetId}"), "lab is already signed in."))
                .consumes("name", "login.claude"));
        rows.add(row("qits targets sign-in", DECLARED, "listTargets", "targets",
                prints(args("sign-in"), "Every target is signed in for claude."))
                .consumes("[].login.claude").anyLength("$"));
        rows.add(row("qits targets sign-in", QUARANTINED, "listTargets", "targets",
                prints(args("sign-in", "--harness", "kimi"), "1 target is not signed in for kimi:",
                        "lab  login ABSENT, slots ws 0/2", "qits targets sign-in --target lab --harness kimi"))
                .consumes(concat(List.of("[].name", "[].login.kimi"), each(SLOTS))).anyLength("$"));
        rows.add(apiRow("qits targets sign-in", CONNECTED, "startTargetSignIn", "createSignIn",
                (api, params, recorded) -> {
                    var view = api.createSignIn(params.get("targetId"), "claude");
                    assertThat(view.path("signInId").asText()).isNotBlank();
                    assertThat(view.path("state").asText()).isEqualTo("STARTING");
                })
                .consumes(SIGN_IN));
        rows.add(apiRow("qits targets sign-in", AWAITING_CODE, "getTargetSignIn", "getSignIn",
                (api, params, recorded) -> {
                    var view = api.getSignIn(params.get("targetId"), params.get("signInId"));
                    assertThat(view.path("state").asText()).isEqualTo("AWAITING_CODE");
                    assertThat(view.path("url").asText()).startsWith("https://");
                })
                .consumes(SIGN_IN));
        rows.add(apiRow("qits targets sign-in", AWAITING_CODE, "submitTargetSignInCode", "postSignInCode",
                (api, params, recorded) -> {
                    String code = CliRow.exampleBody(recorded).path("code").asText();
                    var view = api.postSignInCode(params.get("targetId"), params.get("signInId"), code);
                    assertThat(view.path("signInId").asText()).isEqualTo(params.get("signInId"));
                    assertThat(view.path("state").asText()).isNotBlank();
                })
                .consumes(SIGN_IN));
        rows.add(apiRow("qits targets sign-in", AWAITING_CODE, "cancelTargetSignIn", "deleteSignIn",
                // --timeout reached: best effort, the answer is not read.
                (api, params, recorded) -> api.deleteSignIn(params.get("targetId"), params.get("signInId"))));

        // leases
        rows.add(row("qits targets leases", WITH_LEASES, "listLeases", "leases",
                prints(args("leases", "--target", "{targetId}"), "ID", "TYPE", "OWNER", "RUNNING"))
                .consumes(LEASE_LINE).anyLength("$")
                // An agent lease's ownerRef is its id, a workspace lease's the workspace's number:
                // the index at the pin freezes it as an id all the same (qits-4069).
                .notAnId("[].ownerRef"));
        rows.add(row("qits targets leases", RUNNING_LEASE, "listLeases", "leases",
                prints(args("leases"), "{leaseId}", "/{ownerRef}", "{workKey}", "RUNNING"))
                .consumes(LEASE_LINE).anyLength("$")
                .header("Authorization", "{authorization}"));
        rows.add(row("qits targets leases show", RUNNING_LEASE, "getLease", "getLease",
                prints(args("leases", "show", "{leaseId}"), "{leaseId}", "/{ownerRef}", "{workKey}"))
                .consumes(BASE.held(RUNNING_LEASE, "getLease", LEASE))
                .header("Authorization", "{authorization}"));
        rows.add(row("qits targets leases end", RUNNING_LEASE, "endLease", "endLease",
                prints(args("leases", "end", "{leaseId}"), "Lease {leaseId} is "))
                .consumes(BASE.held(RUNNING_LEASE, "endLease", LEASE))
                .header("Authorization", "{authorization}"));

        // release memory (qits-3532): a release lease's work key and MB, running and queued, and the
        // queue of release leases list and show print when a target offers release memory. No pinned
        // recording holds a target that offers it, so list and show reach the capacity read alone.
        rows.add(row("qits targets leases", RUNNING_RELEASE_LEASE, "listLeases", "leases",
                prints(args("leases"), "{leaseId}", "{workKey}", "RUNNING", "4000 MB"))
                .consumes(LEASE_LINE).anyLength("$")
                .header("Authorization", "{authorization}"));
        rows.add(row("qits targets leases", QUEUED_RELEASE_LEASE, "listLeases", "leases",
                prints(args("leases"), "{leaseId}", "{workKey}", "QUEUED", "4000 MB"))
                .consumes(LEASE_LINE).anyLength("$")
                .header("Authorization", "{authorization}"));
        rows.add(row("qits targets leases show", RUNNING_RELEASE_LEASE, "getLease", "getLease",
                prints(args("leases", "show", "{leaseId}"), "{workKey}", "release memory", "4000 MB"))
                .consumes(BASE.held(RUNNING_RELEASE_LEASE, "getLease", LEASE))
                .header("Authorization", "{authorization}"));
        for (String command : List.of("qits targets list", "qits targets show")) {
            rows.add(apiRow(command, RUNNING_RELEASE_LEASE, "getTargetCapacity", "releaseCapacity",
                    (api, params, recorded) -> assertThat(TargetsCommand.queuedReleaseLeases(api)).isZero())
                    .consumes("queued")
                    .header("Authorization", "{authorization}"));
        }

        // docker
        rows.add(row("qits targets docker ps", LEASE_CONTAINER, "listTargetContainers", "containers",
                prints(args("docker", "ps", "--target", "{targetId}"), "qits-system-runner-lease-", "Up 2 hours"))
                .consumes("[].Names", "[].Image", "[].Status").anyLength("$"));
        rows.add(row("qits targets docker inspect", LEASE_CONTAINER, "inspectTargetContainer", "container",
                printing("docker", "inspect", "--target", "{targetId}", "{containerName}")));
        // A log is text/plain, which the provider records as a JSON string with no media type and
        // qits-pact-consumer binds only JSON bodies: these two rows hold the door and its status, not
        // the text the command prints.
        rows.add(row("qits targets docker logs", LEASE_CONTAINER, "targetContainerLogs", "containerLogs",
                printing("docker", "logs", "--target", "{targetId}", "{containerName}")));
        rows.add(row("qits targets docker logs", LEASE_CONTAINER, "leaseLogs", "leaseLogs",
                printing("docker", "logs", "--lease", "{leaseId}")));
        rows.add(row("qits targets docker exec", LEASE_CONTAINER, "execInTargetContainer", "execInContainer",
                prints(args("docker", "exec", "--target", "{targetId}", "{containerName}", "--", "ls"), "README.md"))
                .consumes("exitCode", "stdout", "stderr", "truncated"));
        rows.add(row("qits targets docker stop", LEASE_CONTAINER, "stopTargetContainer", "stopContainer",
                prints(args("docker", "stop", "--target", "{targetId}", "{containerName}"), "Stopped {containerName}.")));
        rows.add(row("qits targets docker rm", LEASE_CONTAINER, "removeTargetContainer", "removeContainer",
                prints(args("docker", "rm", "--target", "{targetId}", "{containerName}"), "Removed {containerName}.")));
        rows.add(row("qits targets docker volumes", LEASE_CONTAINER, "listTargetVolumes", "volumes",
                prints(args("docker", "volumes", "--target", "{targetId}"), "{volumeName}", "local", "OWNED BY",
                        "label"))
                .consumes("[].Name", "[].Driver", "[].Scope", "[].ownedBy").anyLength("$"));
        rows.add(row("qits targets docker volume", LEASE_CONTAINER, "inspectTargetVolume", "volume",
                printing("docker", "volume", "--target", "{targetId}", "{volumeName}")));
        // docker system df (qits-3677): the table prints each type's five strings as docker wrote them
        rows.add(row("qits targets docker df", LEASE_CONTAINER, "targetDiskUsage", "diskUsage",
                prints(args("docker", "df", "--target", "{targetId}"), "RECLAIMABLE", "Images", "2.1GB",
                        "1.4GB (66%)"))
                .consumes("types[].Type", "types[].TotalCount", "types[].Active", "types[].Size",
                        "types[].Reclaimable").anyLength("types"));
        // gc (qits-4262): a dry run by default, so each row sends the recorded dryRun: true as it is. The
        // provider records its request bodies; every member the command sends is one of theirs.
        rows.add(row("qits targets docker gc images", LEASE_CONTAINER, "gcTargetImages", "gcImages",
                prints(args("docker", "gc", "images", "--target", "{targetId}", "--min-age", "PT2H", "--keep-prefix",
                        "registry.qits.wohlben.eu/qits/workspace:2026"), "scope: OWN", "dry run: yes", "examined: 3",
                        "DANGLING", "IN_USE", "would reclaim: 178.3 MiB"))
                .consumes("scope", "dryRun", "examined", "removed[].sizeBytes", "removed[].reason", "kept[].reason")
                .anyLength("removed", "kept", "failed")
                .request("POST /system/api/targets/{targetId}/docker/gc/images"));
        rows.add(row("qits targets docker gc volumes", LEASE_CONTAINER, "gcTargetVolumes", "gcVolumes",
                prints(args("docker", "gc", "volumes", "--target", "{targetId}", "--min-age", "PT1H"), "scope: OWN",
                        "dry run: yes", "examined: 1", "OUT_OF_SCOPE"))
                .consumes("scope", "dryRun", "examined", "removedByReason", "keptByReason")
                .anyLength("removed", "kept", "failed")
                .request("POST /system/api/targets/{targetId}/docker/gc/volumes"));
        rows.add(row("qits targets docker gc build-cache", LEASE_CONTAINER, "gcTargetBuildCache", "gcBuildCache",
                prints(args("docker", "gc", "build-cache", "--target", "{targetId}"), "scope: OWN", "dry run: yes",
                        "host", "dry run: would prune down to 10737418240 bytes"))
                .consumes("scope", "dryRun", "host.reclaimedBytes", "host.detail").anyLength("builders")
                .request("POST /system/api/targets/{targetId}/docker/gc/build-cache"));
        // volumes --size (qits-3677): the command makes two requests and the mock answers one, so this
        // row runs TargetsApi.volumeSizes and the command's own join: SIZE in docker's units, by name
        rows.add(apiRow("qits targets docker volumes", LEASE_CONTAINER, "targetVolumeSizes", "volumeSizes",
                (api, params, recorded) -> {
                    var sizes = TargetDockerCommand.VolumesCommand.sizesByName(api.volumeSizes(params.get("targetId")));
                    assertThat(sizes).containsKey(params.get("volumeName"));
                    var measured = sizes.get(params.get("volumeName"));
                    assertThat(TargetDockerCommand.VolumesCommand.humanSize(measured)).isEqualTo("48MB");
                    assertThat(measured.path("links").asLong()).isEqualTo(1);
                })
                .consumes("volumes[].name", "volumes[].sizeBytes", "volumes[].links").anyLength("volumes"));
        // resource is a name in one recorded row and null in the other, which qits-pact-consumer
        // cannot bind yet; the command prints it as text and a null as a dash, so it stays unbound.
        rows.add(row("qits targets docker audit", LEASE_CONTAINER, "targetAudit", "targetAudit",
                prints(args("docker", "audit", "--target", "{targetId}"), "an-operator", "DOCKER_LOGS"))
                .consumes("[].at", "[].actor", "[].operation", "[].outcome", "[].detail").anyLength("$"));

        // work volumes (qits-3212, updated qits-4213): the operator's list and purge
        rows.add(apiRow("qits targets work-volumes list", UNUSED_WORKSPACE_WORK_VOLUME, "listWorkVolumes", "workVolumes",
                (api, params, recorded) -> {
                    var answer = api.workVolumes(null, null);
                    var printed = TargetWorkVolumesCommand.rows(answer, Map.of());
                    assertThat(printed).hasSize(1);
                    assertThat(printed.getFirst()).containsExactly(params.get("ownerApp"), params.get("workKey"),
                            params.get("targetId"), answer.get(0).path("volumeName").asText(), "-");
                })
                .consumes(BASE.held(UNUSED_WORKSPACE_WORK_VOLUME, "listWorkVolumes", each(WORK_VOLUME))).anyLength("$")
                .request("GET /system/api/work-volumes"));
        rows.add(row("qits targets work-volumes purge", UNUSED_WORKSPACE_WORK_VOLUME, "purgeWorkVolumeAsOperator",
                "purgeWorkVolume", prints(args("work-volumes", "purge", "{ownerApp}", "{workKey}"),
                        "({ownerApp} {workKey}) on target {targetId} is marked for purge since "))
                .consumes(BASE.held(UNUSED_WORKSPACE_WORK_VOLUME, "purgeWorkVolumeAsOperator", WORK_VOLUME))
                .request("DELETE /system/api/work-volumes/{ownerApp}/{workKey}"));

        // the platform swarm's services (qits-3659), as the landing app's Components page reads them;
        // updatedAt is printed but not bound, since every recorded service has it null
        rows.add(row("qits targets swarm-services", SINGLE_NODE_SWARM, "listSwarmServices", "swarmServices",
                prints(args("swarm-services"), "REPLICAS", "{serviceId}", "replicated"))
                .consumes(BASE.held(SINGLE_NODE_SWARM, "listSwarmServices",
                        each(List.of("id", "name", "mode", "replicas", "image", "ports")))).anyLength("$")
                .request("GET /system/api/swarm/services"));
        rows.add(row("qits targets swarm-services", NO_SWARM_SERVICES, "listSwarmServices", "swarmServices",
                prints(args("swarm-services"), "The swarm runs no services."))
                .consumes("$")
                .request("GET /system/api/swarm/services"));
        // every node's live use (qits-3963), as the landing app's nodes panel reads it
        rows.add(row("qits targets usage", REPORTING_USAGE, "getTargetsUsage", "usage",
                prints(args("usage"), "ONLINE", "lab", "42.5% of 16 cores", "12.0 GiB/32.0 GiB (38%)",
                        "4000/8000 MB", "200.0 GiB/512.0 GiB (39%)", "1 running, 0 queued",
                        "1 queued lease may run on any target."))
                .consumes(BASE.held(REPORTING_USAGE, "getTargetsUsage", List.of("targets[].name",
                        "targets[].connectionState", "targets[].cpu.busyPercent",
                        "targets[].cpu.cores", "targets[].memory.usedBytes", "targets[].memory.totalBytes",
                        "targets[].releaseMemory", "targets[].releaseMemory.used", "targets[].releaseMemory.total",
                        "targets[].storage.usedBytes", "targets[].storage.totalBytes", "targets[].leases.running",
                        "targets[].leases.queued", "targets[].sampledAt", "unplacedQueued")))
                .anyLength("targets")
                .request("GET /system/api/targets/usage"));

        // maintenance (qits-3705): the ad hoc window and the schedules, and what list and show print of
        // them. Pending: the pinned golden masters are the retired Java service's, which records none.
        rows.add(row("qits targets maintenance start", CONNECTED, "setTargetMaintenance", "setTargetMaintenance",
                prints(args("maintenance", "start", "--target", "{targetId}", "--until", "2099-01-01T00:00:00Z",
                        "--reason", "kernel upgrade"), "Target lab is in maintenance until ",
                        "its running leases finish"))
                .consumes(BASE.held(CONNECTED, "setTargetMaintenance", List.of("name", "maintenance.active",
                        "maintenanceWindow.startsAt", "maintenanceWindow.until", "maintenanceWindow.leases")))
                // no --end-leases sends no leases, which the service reads as the DRAIN it recorded
                .sendsWithout("leases")
                .request("POST /system/api/targets/{targetId}/maintenance"));
        rows.add(row("qits targets maintenance end", IN_MAINTENANCE, "clearTargetMaintenance",
                "clearTargetMaintenance", prints(args("maintenance", "end", "--target", "{targetId}"),
                        "Ended target lab's ad hoc maintenance window: it is out of maintenance."))
                .consumes(BASE.held(IN_MAINTENANCE, "clearTargetMaintenance", List.of("name", "maintenance.active",
                        "maintenance.until")))
                .request("DELETE /system/api/targets/{targetId}/maintenance"));
        rows.add(row("qits targets maintenance schedule add", IN_MAINTENANCE, "addTargetMaintenanceSchedule",
                "addTargetMaintenanceSchedule", prints(args("maintenance", "schedule", "add", "--target",
                        "{targetId}", "--days", "SAT,SUN", "--start", "22:00", "--end", "06:00", "--zone",
                        "Europe/Berlin", "--reason", "nightly backups"),
                        "22:00-06:00 Europe/Berlin, next starts "))
                .consumes(BASE.held(IN_MAINTENANCE, "addTargetMaintenanceSchedule",
                        List.of("id", "days", "start", "end", "zone", "nextStartsAt")))
                .request("POST /system/api/targets/{targetId}/maintenance/schedules"));
        rows.add(row("qits targets maintenance schedule list", MAINTENANCE_SCHEDULE, "listTargetMaintenanceSchedules",
                "maintenanceSchedules", prints(args("maintenance", "schedule", "list", "--target", "{targetId}"),
                        "NEXT START", "{scheduleId}", "Sat", "22:00", "06:00", "Europe/Berlin", "nightly backups"))
                .consumes(BASE.held(MAINTENANCE_SCHEDULE, "listTargetMaintenanceSchedules", each(SCHEDULE)))
                .anyLength("$")
                .request("GET /system/api/targets/{targetId}/maintenance/schedules"));
        rows.add(row("qits targets maintenance schedule list", IN_MAINTENANCE, "listTargetMaintenanceSchedules",
                "maintenanceSchedules", prints(args("maintenance", "schedule", "list", "--target", "{targetId}"),
                        "has no maintenance schedules."))
                .consumes("$")
                .request("GET /system/api/targets/{targetId}/maintenance/schedules"));
        rows.add(row("qits targets maintenance schedule remove", MAINTENANCE_SCHEDULE,
                "removeTargetMaintenanceSchedule", "removeTargetMaintenanceSchedule",
                prints(args("maintenance", "schedule", "remove", "--target", "{targetId}", "--schedule",
                        "{scheduleId}"), "Removed maintenance schedule {scheduleId} from target "))
                .request("DELETE /system/api/targets/{targetId}/maintenance/schedules/{scheduleId}"));
        // runner-image (qits-4294): the target's own runner image, and the pin it makes of it
        rows.add(row("qits targets runner-image set", OWN_RUNNER_IMAGE, "setTargetRunnerImage",
                "setTargetRunnerImage", prints(args("runner-image", "set", "--target", "{targetId}", "--image",
                        PINNED_IMAGE), "Target lab is pinned to its own runner image.", "2026.1223.7 (TARGET)"))
                .consumes(BASE.held(OWN_RUNNER_IMAGE, "setTargetRunnerImage", RUNNER_IMAGE))
                .request("PUT /system/api/targets/{targetId}/runner-image"));
        rows.add(row("qits targets runner-image clear", OWN_RUNNER_IMAGE, "clearTargetRunnerImage",
                "clearTargetRunnerImage", prints(args("runner-image", "clear", "--target", "{targetId}"),
                        "Target lab follows the service pin.", "runner pin"))
                .consumes(BASE.held(OWN_RUNNER_IMAGE, "clearTargetRunnerImage", RUNNER_IMAGE))
                .request("DELETE /system/api/targets/{targetId}/runner-image"));
        rows.add(row("qits targets show", OWN_RUNNER_IMAGE, "getTarget", "target",
                prints(args("show", "--target", "{targetId}"), "runner image", STATE_IMAGE,
                        "2026.1023.1 (TARGET)"))
                .consumes(BASE.held(OWN_RUNNER_IMAGE, "getTarget", concat(TARGET, RUNNER_IMAGE)))
                .request("GET /system/api/targets/{targetId}"));
        rows.add(row("qits targets show", IN_MAINTENANCE, "getTarget", "target",
                prints(args("show", "--target", "{targetId}"), "yes, ad hoc since ", "until ended",
                        "leases drain", "set by an-operator: kernel upgrade", "from ", "active, set by an-operator at "))
                .consumes(BASE.held(IN_MAINTENANCE, "getTarget", TARGET))
                .request("GET /system/api/targets/{targetId}"));
        rows.add(row("qits targets show", MAINTENANCE_SCHEDULE, "getTarget", "target",
                prints(args("show", "--target", "{targetId}"), "Sat 22:00-06:00 Europe/Berlin, next ",
                        ": nightly backups ({scheduleId})"))
                .consumes(BASE.held(MAINTENANCE_SCHEDULE, "getTarget", TARGET))
                .request("GET /system/api/targets/{targetId}"));
        rows.add(row("qits targets list", MAINTENANCE_SCHEDULE, "listTargets", "targets",
                prints(args("list"), "MAINTENANCE", "until ended (kernel upgrade)"))
                .consumes(BASE.held(MAINTENANCE_SCHEDULE, "listTargets", each(TARGET_LINE))).anyLength("$")
                .request("GET /system/api/targets"));
        return List.copyOf(rows);
    }

    public static final CliPact CONTRACT = BASE.client(TargetsApi.class).rows(ROWS);

    private static Command installLine(String... args) {
        return (cli, params) -> {
            InPlatformCli.Result result = cli.targets(expand(args, params));
            assertThat(result.exit()).as(result.err()).isZero();
            assertThat(result.out()).startsWith("curl ");
            assertThat(result.err()).contains("Install line for target ");
        };
    }

    private static CliRow row(String command, String state, String operationId, String method, Command call) {
        return CliRow.of(command, state, operationId, "TargetsApi#" + method, command(call));
    }

    /**
     * {@code --target lab}: {@code TargetsCommand.targetId}'s read of the list, which every command
     * that names a target by name makes before its own call. It runs alone here, since the mock
     * answers this row and nothing else.
     */
    private static CliRow lookupRow(String command, String state) {
        return CliRow.of(command, state, "listTargets", "TargetsApi#targets", (url, recorded) -> {
            CliContext context = new CliContext(Map.of(Mode.OVERRIDE, "true", "QITS_SYSTEM_URL", url),
                    InputStream.nullInputStream(), System.out, System.err, Clock.systemUTC(), Sleeper.real(),
                    name -> null, stop -> { }).withCredential(credential(recorded));
            assertThat(new TargetsCommand().targetId(context, "lab")).isEqualTo(recorded.params().get("targetId"));
        });
    }

    private static CliRow apiRow(String command, String state, String operationId, String method, ApiCall call) {
        return CliRow.of(command, state, operationId, "TargetsApi#" + method, api(call));
    }

    private static String[] expand(String[] args, Map<String, String> params) {
        return Stream.of(args).map(a -> expand(a, params)).toArray(String[]::new);
    }

    private static String expand(String text, Map<String, String> params) {
        String out = text;
        for (var param : params.entrySet()) {
            out = out.replace("{" + param.getKey() + "}", param.getValue());
        }
        return out;
    }

    private static String[] prepend(String first, String[] rest) {
        String[] all = new String[rest.length + 1];
        all[0] = first;
        System.arraycopy(rest, 0, all, 1, rest.length);
        return all;
    }

    private static List<String> each(List<String> paths) {
        return paths.stream().map(p -> "[]." + p).toList();
    }

    @SafeVarargs
    private static List<String> concat(List<String>... lists) {
        return Stream.of(lists).flatMap(List::stream).toList();
    }

    private SystemContract() {
    }
}
