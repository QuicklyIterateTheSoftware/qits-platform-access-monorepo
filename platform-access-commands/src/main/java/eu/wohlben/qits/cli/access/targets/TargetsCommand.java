package eu.wohlben.qits.cli.access.targets;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.time.Instant;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;
import java.util.regex.Pattern;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits targets}: execution targets and their leases, qits-system-service's {@code
 * /system/api} (epic qits-1481, dossier "Targets in qits-system: data, doors, allocation"). One
 * command per door; this replaces the old per-slot-type runner groups ({@code qits workspaces
 * runners}, retired by qits-1534).
 * <p>
 * {@code create} and {@code rotate-token} answer a one-time registration token inside an install
 * line (qits-1574). They print that line alone on stdout, once, and never on stderr, in a log or in
 * an error, the way {@code users invite} prints its register token. Both are {@link
 * Interaction#LOCAL}, so the MCP service does not serve them and the line never lands in an agent's
 * transcript.
 */
@CommandLine.Command(name = "targets", mixinStandardHelpOptions = true,
        subcommands = {TargetsCommand.ListCommand.class, TargetsCommand.ShowCommand.class,
                TargetsCommand.CreateCommand.class, TargetsCommand.RotateTokenCommand.class,
                TargetsCommand.UpdateCommand.class, TargetsCommand.RecalculateCommand.class,
                TargetsCommand.ResetMirrorCommand.class,
                TargetsCommand.GreenlightCommand.class,
                TargetsCommand.HealthcheckCommand.class, TargetsCommand.LoginCheckCommand.class,
                TargetsCommand.DeleteCommand.class, TargetsCommand.LeasesCommand.class,
                TargetsCommand.SignInCommand.class, TargetDockerCommand.class,
                TargetWorkVolumesCommand.class, TargetSwarmServicesCommand.class,
                TargetUsageCommand.class, TargetMaintenanceCommand.class,
                TargetRunnerImageCommand.class},
        description = {"The execution targets qits-system-runner runs on, and their leases: list them with their "
                + "connection, slots, login and quarantine; read one in full; declare one, or rotate its registration "
                + "token, and print the line that installs its runner; change its slot reservations, slot maximums, "
                + "slots setting, node mirror, release memory or description; work its slots total out again from its memory; "
                + "reset a node mirror cache; lift a quarantine; ask for a health check or a login check; delete one; list the leases a "
                + "target or a slot type holds, show one or end one; sign a target in; read or handle a "
                + "target's own docker containers and volumes without a shell on it; and read or purge the "
                + "volumes that hold a lease's state to one target. `swarm-services` lists the services of the "
                + "platform's own swarm, which qits-system reads beside the targets. `usage` shows every "
                + "target's live CPU, memory and storage use, whether it is online, and its leases. `maintenance` puts a "
                + "target in maintenance (no new leases; running ones drain or end) now, later or on a weekly "
                + "schedule. `runner-image` pins one target's runner to an image of its own, or returns it to the "
                + "service pin.",
                "A target is named by its name or its id (`qits targets list` shows both)."},
        footerHeading = "%nNotes:%n",
        footer = {"- Reading, and asking for a health check, are open to qits:agent. Declaring, rotating a "
                + "registration token, updating, recalculating, resetting a node mirror, deleting and asking for a login check need qits:admin, "
                + "qits:admin-agent, qits:desk-admin, qits:desk or (for all but login-check) qits:system; qits:agent alone is "
                + "refused (HTTP 403) by design. Each command's help names its door.",
                "- Ending a lease takes qits:admin, qits:admin-agent or qits:desk-admin, which end any lease and are "
                        + "audited, or qits:system, which ends its own.",
                "- `qits targets docker` needs qits:admin, qits:admin-agent or qits:desk-admin; qits:agent and "
                        + "qits:system are refused (HTTP 403). Every call is audited; see its own help.",
                "- `qits targets maintenance` start, end, schedule add and schedule remove need qits:admin, "
                        + "qits:admin-agent, qits:desk-admin, qits:desk or qits:system; schedule list is open to "
                        + "qits:agent.",
                "- `qits targets runner-image` set and clear need qits:admin, qits:admin-agent or "
                        + "qits:desk-admin; qits:agent alone and qits:system are refused (HTTP 403).",
                "- `qits targets work-volumes` needs qits:admin, qits:admin-agent or qits:desk-admin; qits:agent "
                        + "alone is refused (HTTP 403). Every purge is audited.",
                "- create and rotate-token print an install line that carries a one-time token: alone on stdout, "
                        + "shown once, and not served by the qits MCP server.",
                "- --system-url and --output may come before or after the command."})
public class TargetsCommand implements Runnable {

    private static final Pattern UUID =
            Pattern.compile("[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}");

    @CommandLine.Option(names = "--system-url", paramLabel = "<url>", scope = CommandLine.ScopeType.INHERIT,
            description = "qits-system-service's base URL, without /system. Default: QITS_SYSTEM_URL, else derived "
                    + "from the idp address, like the other services.")
    String systemUrl;

    @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json", scope = CommandLine.ScopeType.INHERIT,
            description = "table (the default): for a person. json: the service's answer, pretty-printed, with "
                    + "control characters written as escapes.")
    String output;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    TargetsApi api(CliContext context) throws CliFailure, InterruptedException {
        return new TargetsApi(new PlatformClient(context.credential()),
                PlatformUrls.system(systemUrl, context.env(), context.idpUrl()));
    }

    boolean json() throws CliFailure {
        return Json.wanted(output);
    }

    static boolean isUuid(String value) {
        return value != null && UUID.matcher(value.strip()).matches();
    }

    /** {@code --target}: a uuid as it is, else a name looked up in {@code listTargets}. */
    String targetId(CliContext context, String given) throws CliFailure, InterruptedException {
        return targetId(context, systemUrl, given);
    }

    /**
     * {@code --target} for a command outside this group: the same reading, with that command's own
     * {@code --system-url}.
     */
    public static String targetId(CliContext context, String systemUrl, String given)
            throws CliFailure, InterruptedException {
        String wanted = given == null ? "" : given.strip();
        if (wanted.isEmpty()) {
            throw new CliFailure("Name the target: its name or id (`qits targets list` shows it).", CliFailure.USAGE);
        }
        if (isUuid(wanted)) {
            return wanted;
        }
        TargetsApi api = new TargetsApi(new PlatformClient(context.credential()),
                PlatformUrls.system(systemUrl, context.env(), context.idpUrl()));
        for (JsonNode target : api.targets()) {
            if (wanted.equals(text(target, "name"))) {
                return text(target, "id");
            }
        }
        throw new CliFailure("No target named '" + wanted + "'.", CliFailure.USAGE);
    }

    /** {@code claude} or {@code kimi}, case-insensitive; default {@code claude}. */
    static String harness(String given) throws CliFailure {
        String value = (given == null || given.isBlank() ? "claude" : given.strip()).toLowerCase(Locale.ROOT);
        if (!value.equals("claude") && !value.equals("kimi")) {
            throw new CliFailure("--harness must be claude or kimi, not '" + given.strip() + "'.", CliFailure.USAGE);
        }
        return value;
    }

    /** {@code -o}: the shared reading of table or json, and the one JSON printer. */
    static final class Json {

        private static final ObjectMapper PLAIN = new ObjectMapper();

        private Json() {
        }

        static boolean wanted(String output) throws CliFailure {
            if (output == null || output.equals("table")) {
                return false;
            }
            if (output.equals("json")) {
                return true;
            }
            throw new CliFailure("--output must be table or json, not '" + output + "'.", CliFailure.USAGE);
        }

        static void print(PrintStream out, JsonNode node) throws CliFailure {
            try {
                out.println(SafeText.JSON.writerWithDefaultPrettyPrinter().writeValueAsString(node));
            } catch (JsonProcessingException impossible) {
                throw new CliFailure("cannot print the answer as JSON", CliFailure.FAILED);
            }
        }

        static JsonNode parse(String text) {
            try {
                JsonNode node = PLAIN.readTree(text == null ? "" : text);
                return node == null || node.isMissingNode() ? null : node;
            } catch (IOException notJson) {
                return null;
            }
        }
    }

    /** A cell from a field: one line, at most {@code max} characters, a dash for nothing. */
    static String cell(JsonNode node, String field, int max) {
        return Table.cell(text(node, field), max);
    }

    static String yesNo(JsonNode node, String field) {
        return node.path(field).asBoolean(false) ? "yes" : "no";
    }

    /**
     * The CONNECTED column (qits-3630): {@code yes}, {@code upgrading} or {@code no}, from {@code
     * connectionState}. An older service sends no state: then {@code connected} decides, as before.
     */
    static String connection(JsonNode target) {
        return switch (text(target, "connectionState")) {
            case "CONNECTED" -> "yes";
            case "UPGRADING" -> "upgrading";
            case "DISCONNECTED" -> "no";
            default -> yesNo(target, "connected");
        };
    }

    /**
     * The {@code connected} line of {@code show}: {@code upgrading from <a> to <b> since <time>
     * (finishes its leases first)} while the runner upgrades, a part left out when its field is
     * empty; else {@link #connection} and {@code since <connectedSince>}, as before.
     */
    static String connectedLine(JsonNode target) {
        String state = connection(target);
        if (state.equals("upgrading")) {
            String from = text(target, "upgradingFrom");
            String to = text(target, "upgradingTo");
            String since = text(target, "upgradingSince");
            return "upgrading" + (from.isEmpty() ? "" : " from " + Table.cell(from, 60))
                    + (to.isEmpty() ? "" : " to " + Table.cell(to, 60))
                    + (since.isEmpty() ? "" : " since " + Table.time(since)) + " (finishes its leases first)";
        }
        String since = text(target, "connectedSince");
        return state + (since.isEmpty() ? "" : " since " + Table.time(since));
    }

    /** What {@link #slots} shows: per type used over reserved (with a maximum where set), then used over the total. */
    static final String SLOTS_LEGEND = "used/reserved[≤max], total used/total";

    /**
     * {@code ws a/r, desk b/r, total u/slots}, as the list column, with
     * {@code ≤<max>} after a type's reserved count where the target carries one. A reservation holds
     * slots for one type; it is a floor, not a limit, so {@code ws 5/1} is valid while shared slots
     * are free. A maximum is a limit: a type never runs more leases than its maximum on that target.
     * No suffix when the maximum is null or the field is absent (an older server). The total
     * is every field under {@code used} summed, not a fixed list of types.
     */
    static String slots(JsonNode target) {
        JsonNode reserved = reservations(target);
        JsonNode maximums = maximums(target);
        JsonNode used = target.path("used");
        int ws = used.path("workspace").asInt(0);
        int desk = used.path("desk").asInt(0);
        int total = 0;
        for (JsonNode value : used) {
            total += value.asInt(0);
        }
        return "ws " + ws + "/" + reserved.path("workspace").asInt(0) + maxSuffix(maximums, "workspace")
                + ", desk " + desk + "/" + reserved.path("desk").asInt(0) + maxSuffix(maximums, "desk")
                + ", total " + total + "/" + target.path("slotsTotal").asInt(0);
    }

    /** {@code ≤<n>} for a type with a maximum set; empty when the field is absent or explicitly null. */
    private static String maxSuffix(JsonNode maximums, String field) {
        JsonNode value = maximums.path(field);
        return value.isNull() || value.isMissingNode() ? "" : "≤" + value.asInt();
    }

    /** A target's per-type reservations. */
    static JsonNode reservations(JsonNode target) {
        return target.path("reservations");
    }

    /** A target's per-type maximums; an older server's answer carries no field, read as absent. */
    static JsonNode maximums(JsonNode target) {
        return target.path("maximums");
    }

    /** The per-type reservations a create or update sends. */
    static void putReservations(ObjectNode body, Integer workspace, Integer desk) {
        ObjectNode reserved = JsonNodeFactory.instance.objectNode();
        if (workspace != null) {
            reserved.put("workspace", workspace);
        }
        if (desk != null) {
            reserved.put("desk", desk);
        }
        if (!reserved.isEmpty()) {
            body.set("reservations", reserved);
        }
    }

    /**
     * The per-type maximums an update sends: {@code none} (case-insensitive) sends an explicit JSON
     * {@code null}, which clears the maximum; a whole number >= 0 sends it; anything else is a usage
     * error naming the option. An option left out (its value null) is omitted, keeping its value.
     */
    static void putMaximums(ObjectNode body, String maxWorkspace, String maxDesk) throws CliFailure {
        ObjectNode max = JsonNodeFactory.instance.objectNode();
        putMaximum(max, "workspace", "--max-workspace", maxWorkspace);
        putMaximum(max, "desk", "--max-desk", maxDesk);
        if (!max.isEmpty()) {
            body.set("maximums", max);
        }
    }

    private static void putMaximum(ObjectNode max, String field, String option, String given) throws CliFailure {
        if (given == null) {
            return;
        }
        String value = given.strip();
        if (value.equalsIgnoreCase("none")) {
            max.putNull(field);
            return;
        }
        try {
            int n = Integer.parseInt(value);
            if (n < 0) {
                throw new NumberFormatException(value);
            }
            max.put(field, n);
        } catch (NumberFormatException notANumber) {
            throw new CliFailure(option + " must be a whole number >= 0, or `none`, not '" + value + "'.",
                    CliFailure.USAGE);
        }
    }

    /**
     * The node memory reserve an update sends (qits-2844): {@code none} (case-insensitive) sends an
     * explicit JSON {@code null}, which puts the target back on the global reserve; anything else is
     * sent as the string given, a docker size the service reads and refuses with a 400 when it cannot.
     * Only a blank value is refused here, as a usage error. Left out (null), the field is omitted.
     */
    static void putNodeMemoryReserve(ObjectNode body, String given) throws CliFailure {
        if (given == null) {
            return;
        }
        String value = given.strip();
        if (value.isEmpty()) {
            throw new CliFailure("--node-memory-reserve must be a size such as 10g, or `none`, not blank.",
                    CliFailure.USAGE);
        }
        if (value.equalsIgnoreCase("none")) {
            body.putNull("nodeMemoryReserve");
            return;
        }
        body.put("nodeMemoryReserve", value);
    }

    /** The largest slots setting the service takes, as for an install line's slots. */
    static final int MAX_SLOTS = 1024;

    /**
     * The operator's slots setting an update sends (qits-2940), the ceiling on the target's slots
     * total: {@code none} (case-insensitive) sends an explicit JSON {@code null}, which clears it; a
     * whole number in 0..1024 sends it; anything else is a usage error. Left out (null), the field is
     * omitted and the setting kept.
     */
    static void putSlotsSetting(ObjectNode body, String given) throws CliFailure {
        if (given == null) {
            return;
        }
        String value = given.strip();
        if (value.equalsIgnoreCase("none")) {
            body.putNull("slots");
            return;
        }
        try {
            int n = Integer.parseInt(value);
            if (n < 0 || n > MAX_SLOTS) {
                throw new NumberFormatException(value);
            }
            body.put("slots", n);
        } catch (NumberFormatException notANumber) {
            throw new CliFailure("--slots must be a whole number from 0 to " + MAX_SLOTS + ", or `none`, not '"
                    + value + "'.", CliFailure.USAGE);
        }
    }

    /**
     * The node mirror option an update sends (qits-3003): {@code on} or {@code true} sends an explicit
     * JSON {@code true}, {@code off} or {@code false} sends {@code false}, both case-insensitive;
     * anything else is a usage error naming the option. Left out (null), the field is omitted and the
     * target's option kept.
     */
    static void putGitMirror(ObjectNode body, String given) throws CliFailure {
        if (given == null) {
            return;
        }
        String value = given.strip().toLowerCase(Locale.ROOT);
        if (value.equals("on") || value.equals("true")) {
            body.put("gitMirror", true);
            return;
        }
        if (value.equals("off") || value.equals("false")) {
            body.put("gitMirror", false);
            return;
        }
        throw new CliFailure("--git-mirror must be on, off, true or false, not '" + given.strip() + "'.",
                CliFailure.USAGE);
    }

    /**
     * The artifacts mirror option an update sends (qits-3004): {@code on} or {@code true} sends an
     * explicit JSON {@code true}, {@code off} or {@code false} sends {@code false}, both
     * case-insensitive; anything else is a usage error naming the option. Left out (null), the field
     * is omitted and the target's option kept. Unlike {@link #putGitMirror}, turning it off does not
     * clear what the mirror has already cached: {@code qits targets reset-mirror --mirror artifacts}
     * is the door for that.
     */
    static void putArtifactsMirror(ObjectNode body, String given) throws CliFailure {
        if (given == null) {
            return;
        }
        String value = given.strip().toLowerCase(Locale.ROOT);
        if (value.equals("on") || value.equals("true")) {
            body.put("artifactsMirror", true);
            return;
        }
        if (value.equals("off") || value.equals("false")) {
            body.put("artifactsMirror", false);
            return;
        }
        throw new CliFailure("--artifacts-mirror must be on, off, true or false, not '" + given.strip() + "'.",
                CliFailure.USAGE);
    }

    /**
     * The image mirror option an update sends (qits-3005): {@code on} or {@code true} sends an
     * explicit JSON {@code true}, {@code off} or {@code false} sends {@code false}, both
     * case-insensitive; anything else is a usage error naming the option. Left out (null), the field
     * is omitted and the target's option kept. Unlike {@link #putGitMirror}, turning it off does not
     * clear what the mirror has already cached: {@code qits targets reset-mirror --mirror images}
     * is the door for that.
     */
    static void putImageMirror(ObjectNode body, String given) throws CliFailure {
        if (given == null) {
            return;
        }
        String value = given.strip().toLowerCase(Locale.ROOT);
        if (value.equals("on") || value.equals("true")) {
            body.put("imageMirror", true);
            return;
        }
        if (value.equals("off") || value.equals("false")) {
            body.put("imageMirror", false);
            return;
        }
        throw new CliFailure("--image-mirror must be on, off, true or false, not '" + given.strip() + "'.",
                CliFailure.USAGE);
    }

    /**
     * The host cleanup scope an update sends (qits-4262): {@code OWN} or {@code NODE}, case-insensitive;
     * anything else is a usage error naming the option. Left out (null), the field is omitted and the
     * target's scope kept.
     */
    static void putHostCleanup(ObjectNode body, String given) throws CliFailure {
        if (given == null) {
            return;
        }
        String value = given.strip().toUpperCase(Locale.ROOT);
        if (value.equals("OWN") || value.equals("NODE")) {
            body.put("hostCleanup", value);
            return;
        }
        throw new CliFailure("--host-cleanup must be OWN or NODE, not '" + given.strip() + "'.", CliFailure.USAGE);
    }

    /** The HOST CLEANUP column and row: the scope the target's runner cleans within; {@code -} from an older service. */
    static String hostCleanup(JsonNode target) {
        String scope = text(target, "hostCleanup");
        return scope.isEmpty() ? "-" : SafeText.line(scope);
    }

    /**
     * The slots total with where it comes from (qits-2940): {@code 3 (memory; setting -, by memory 3,
     * reported 6)}. The total is the smaller of the operator's setting and what the target's memory
     * holds, else what its runner reported. An older service sends no {@code slots} object: then the
     * total alone.
     */
    static String slotsTotal(JsonNode target) {
        String total = String.valueOf(target.path("slotsTotal").asInt(0));
        JsonNode slots = target.path("slots");
        if (!slots.isObject()) {
            return total;
        }
        String source = text(slots, "source");
        return total + " (" + (source.isEmpty() ? "-" : source.toLowerCase(Locale.ROOT))
                + "; setting " + figure(slots, "setting") + ", by memory " + figure(slots, "byMemory")
                + ", reported " + figure(slots, "reported") + ")";
    }

    private static String figure(JsonNode slots, String field) {
        JsonNode value = slots.path(field);
        return value.isNumber() ? String.valueOf(value.asInt()) : "-";
    }

    // --- release memory (qits-3532) ---

    /** What {@link #releaseMemory} shows. */
    static final String RELEASE_LEGEND = "leased/offered";

    /** Whether the target offers release memory: its {@code releaseMemory} is an object, not null or absent. */
    static boolean offersReleaseMemory(JsonNode target) {
        return target.path("releaseMemory").isObject();
    }

    /**
     * The list column (qits-3532): {@code 4000/8000 MB}, the MB its RELEASE leases take over the MB
     * the target offers; {@code -} when it offers none, or an older service sends no field.
     */
    static String releaseMemory(JsonNode target) {
        if (!offersReleaseMemory(target)) {
            return "-";
        }
        JsonNode release = target.path("releaseMemory");
        return release.path("used").asInt(0) + "/" + release.path("total").asInt(0) + " MB";
    }

    /**
     * The {@code release memory} row: {@code offered 8000 MB, leased 4000 MB, free 4000 MB}; {@code
     * none} when the target offers none; null (the row is left out) when an older service sends no
     * such field.
     */
    static String releaseMemoryRow(JsonNode target) {
        JsonNode release = target.path("releaseMemory");
        if (release.isMissingNode()) {
            return null;
        }
        if (!release.isObject()) {
            return "none";
        }
        return "offered " + release.path("total").asInt(0) + " MB, leased " + release.path("used").asInt(0)
                + " MB, free " + release.path("free").asInt(0) + " MB";
    }

    /**
     * The QUEUED release leases (qits-3532), from {@code getTargetCapacity?slotType=RELEASE}: they wait
     * for release memory on any target, so the count is the same for every target.
     */
    static int queuedReleaseLeases(TargetsApi api) throws CliFailure, InterruptedException {
        JsonNode capacity = api.releaseCapacity();
        return capacity == null ? 0 : capacity.path("queued").asInt(0);
    }

    /** {@code 1 release lease waits} or {@code 3 release leases wait}. */
    static String queuedLine(int queued) {
        return queued == 1 ? "1 release lease waits" : queued + " release leases wait";
    }

    /**
     * The release memory an update sends (qits-3532), in MB: {@code none} (case-insensitive) sends an
     * explicit JSON {@code null}, which offers none; a whole number of 0 or more sends it, and 0 offers
     * none too, as the service reads it; anything else is a usage error. Left out (null), the field is
     * omitted and the target's release memory kept.
     */
    static void putReleaseMemory(ObjectNode body, String given) throws CliFailure {
        if (given == null) {
            return;
        }
        String value = given.strip();
        if (value.equalsIgnoreCase("none")) {
            body.putNull("releaseMemory");
            return;
        }
        try {
            int mb = Integer.parseInt(value);
            if (mb < 0) {
                throw new NumberFormatException(value);
            }
            body.put("releaseMemory", mb);
        } catch (NumberFormatException notANumber) {
            throw new CliFailure("--release-memory must be a whole number of MB, 0 or more, or `none`, not '"
                    + value + "'.", CliFailure.USAGE);
        }
    }

    /** {@code claude:<state> kimi:<state>}, as the list column. */
    static String login(JsonNode target) {
        return "claude:" + loginValue(target, "claude") + " kimi:" + loginValue(target, "kimi");
    }

    /** One harness's login value off a target DTO: {@code PRESENT}, {@code ABSENT}, {@code UNKNOWN} or {@code -}. */
    static String loginValue(JsonNode target, String harness) {
        JsonNode value = target.path("login").path(harness);
        return value.isTextual() ? value.asText() : "-";
    }

    /** A target's fields, for a person; the strip `recalculate` prints. */
    static void printTarget(PrintStream out, JsonNode target) {
        printTarget(out, target, null);
    }

    /**
     * A target's fields, for a person; the strip `show` prints. {@code queued} is the count of QUEUED
     * release leases, printed under the release memory; null leaves that row out.
     */
    static void printTarget(PrintStream out, JsonNode target, Integer queued) {
        List<List<String>> rows = new ArrayList<>();
        rows.add(List.of("id", cell(target, "id", 60)));
        rows.add(List.of("name", cell(target, "name", 60)));
        rows.add(List.of("description", cell(target, "description", 200)));
        rows.add(List.of("connected", connectedLine(target)));
        rows.add(List.of("runner version", cell(target, "runnerVersion", 60)));
        rows.add(List.of("slots (" + SLOTS_LEGEND + ")", slots(target)));
        rows.add(List.of("slots total", slotsTotal(target)));
        rows.add(List.of("credential volume", cell(target, "credentialVolume", 120)));
        rows.add(List.of("login claude", loginValue(target, "claude")));
        rows.add(List.of("login kimi", loginValue(target, "kimi")));
        JsonNode login = target.path("login");
        if (!text(login, "checkedAt").isEmpty()) {
            rows.add(List.of("login checked", Table.time(text(login, "checkedAt"))));
        }
        // qits-4834: a probe with no answer leaves the last answer standing for a while, so when the
        // login was last read and since when nothing answered are what tell "not known" apart.
        if (login.has("readAt")) {
            rows.add(List.of("login last read", text(login, "readAt").isEmpty() ? "never"
                    : Table.time(text(login, "readAt"))));
        }
        if (!text(login, "unansweredSince").isEmpty()) {
            rows.add(List.of("login unanswered since", Table.time(text(login, "unansweredSince"))));
        }
        rows.add(List.of("login command", cell(target, "loginCommand", 200)));
        rows.add(List.of("kimi login command", cell(target, "kimiLoginCommand", 200)));
        rows.add(List.of("quarantined", yesNo(target, "quarantined")
                + (text(target, "quarantineReason").isEmpty() ? "" : ": " + cell(target, "quarantineReason", 160))));
        rows.add(List.of("registered", yesNo(target, "registered")
                + (text(target, "registeredAt").isEmpty() ? "" : " at " + Table.time(text(target, "registeredAt")))));
        rows.add(List.of("last seen", Table.time(text(target, "lastSeenAt"))));
        rows.add(List.of("last health check", text(target, "lastHealthCheckAt").isEmpty() ? "never"
                : Table.time(text(target, "lastHealthCheckAt")) + " ("
                + (target.path("lastHealthCheckOk").asBoolean(false) ? "ok" : "failed") + ")"));
        rows.add(List.of("oom kills", oomKills(target)));
        String memory = memoryRow(target);
        if (memory != null) {
            rows.add(List.of("memory", memory));
        }
        String reserve = text(target.path("memory"), "nodeMemoryReserveBytes");
        if (!reserve.isEmpty()) {
            rows.add(List.of("node memory reserve", Table.bytes(Long.parseLong(reserve))));
        }
        String release = releaseMemoryRow(target);
        if (release != null) {
            rows.add(List.of("release memory", release));
        }
        if (queued != null) {
            rows.add(List.of("release queue", queued == 0 ? "empty"
                    : queuedLine(queued) + " for release memory on any target"));
        }
        rows.add(List.of("git mirror", yesNo(target, "gitMirror")));
        rows.add(List.of("artifacts mirror", yesNo(target, "artifactsMirror")));
        rows.add(List.of("image mirror", yesNo(target, "imageMirror")));
        rows.add(List.of("host cleanup", hostCleanup(target)));
        rows.addAll(TargetMaintenanceCommand.rows(target));
        rows.addAll(TargetRunnerImageCommand.rows(target));
        rows.add(List.of("created", Table.time(text(target, "createdAt"))));
        Table.print(out, "  ", null, rows);
        List<List<String>> capabilities = capabilityRows(target);
        if (!capabilities.isEmpty()) {
            out.println("capabilities");
            Table.print(out, "  ", null, capabilities);
        }
    }

    /** The {@code capabilities} map as {@code key, value} rows in the service's order; empty when absent or empty. */
    static List<List<String>> capabilityRows(JsonNode target) {
        List<List<String>> rows = new ArrayList<>();
        JsonNode capabilities = target.path("capabilities");
        if (capabilities.isObject()) {
            capabilities.fields().forEachRemaining(e -> rows.add(List.of(e.getKey(),
                    e.getValue().isValueNode() ? e.getValue().asText() : e.getValue().toString())));
        }
        return rows;
    }

    /**
     * The CAPABILITIES column: the keys of {@code capabilities} whose value is boolean true, sorted and
     * comma-separated; {@code -} when there are none or the service sends no map.
     */
    static String capabilityTags(JsonNode target) {
        List<String> tags = new ArrayList<>();
        JsonNode capabilities = target.path("capabilities");
        if (capabilities.isObject()) {
            capabilities.fields().forEachRemaining(e -> {
                if (e.getValue().isBoolean() && e.getValue().asBoolean()) {
                    tags.add(e.getKey());
                }
            });
        }
        java.util.Collections.sort(tags);
        return tags.isEmpty() ? "-" : String.join(", ", tags);
    }

    /**
     * A target's node/kernel OOM kill counters (qits-1818), `memory.nodeOomKills`/`kernelOomKills`:
     * {@code node <n>, kernel <n>}, a part left out when its value is null; {@code -} when both are
     * (an older service, with no {@code memory} field at all, reads the same as both null).
     */
    static String oomKills(JsonNode target) {
        JsonNode memory = target.path("memory");
        List<String> parts = new ArrayList<>();
        String node = text(memory, "nodeOomKills");
        if (!node.isEmpty()) {
            parts.add("node " + node);
        }
        String kernel = text(memory, "kernelOomKills");
        if (!kernel.isEmpty()) {
            parts.add("kernel " + kernel);
        }
        return parts.isEmpty() ? "-" : String.join(", ", parts);
    }

    /**
     * The {@code memory} row's value: {@code limit <bytes>, reported <time>}, {@code limit none}
     * when {@code memoryMaxBytes} is null; null (the row is left out) when {@code memory} is absent
     * or its {@code reportedAt} is null, an older service or one that has not reported yet.
     */
    static String memoryRow(JsonNode target) {
        JsonNode memory = target.path("memory");
        String reportedAt = text(memory, "reportedAt");
        if (reportedAt.isEmpty()) {
            return null;
        }
        String maxBytes = text(memory, "memoryMaxBytes");
        String limit = maxBytes.isEmpty() ? "none" : Table.bytes(Long.parseLong(maxBytes));
        return "limit " + limit + ", reported " + Table.time(reportedAt);
    }

    // --- list ---

    @CommandLine.Command(name = "list", mixinStandardHelpOptions = true,
            description = {"Every target, by name: connected (yes, no, or upgrading: its runner "
                    + "takes no new leases, finishes its running ones, then restarts at the new version), "
                    + "version, slots, login and quarantine. Slots show "
                    + "workspace and desk as used over reserved (with a maximum where set), then all "
                    + "used over the target's slot total. A reservation is a floor, not a limit: a type may use "
                    + "more while shared slots are free. A maximum is a limit: a type never runs more leases than "
                    + "its maximum.",
                    "HOST CLEANUP is the scope its runner may clean its node within, OWN or NODE (`qits targets docker gc`).",
                    "MAINTENANCE says what holds a target in maintenance now and until when (until ended: until "
                            + "`qits targets maintenance end`), with its reason; else when its next window starts "
                            + "(from: its ad hoc window, next: its soonest schedule); else -.",
                    "Release memory is the memory a target offers to release work, in MB: what its release "
                            + "leases take over what it offers (4000/8000 MB), or - when it offers none. When a "
                            + "target offers some, the list also says how many release leases wait for it, if any.",
                    "GET /system/api/targets; when a target offers release memory, then GET "
                            + "/system/api/targets/capacity?slotType=RELEASE. " + Doors.READ},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets list", "  qits targets list -o json",
                    "", "- -o json prints the targets as the service sends them, releaseMemory included, and "
                            + "reads nothing else."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class ListCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetsCommand targets;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = targets.json();
            JsonNode answer = targets.api(context).targets();
            if (json) {
                Json.print(context.out(), answer);
                return 0;
            }
            List<List<String>> rows = new ArrayList<>();
            boolean releaseOffered = false;
            for (JsonNode target : answer) {
                rows.add(List.of(cell(target, "name", 30), connection(target), cell(target, "runnerVersion", 20),
                        slots(target), releaseMemory(target), login(target), yesNo(target, "quarantined"),
                        TargetMaintenanceCommand.column(target, ZoneId.systemDefault()),
                        hostCleanup(target), capabilityTags(target)));
                releaseOffered |= offersReleaseMemory(target);
            }
            if (rows.isEmpty()) {
                context.out().println("No targets.");
                return 0;
            }
            Table.print(context.out(), "", List.of("NAME", "CONNECTED", "VERSION", "SLOTS (" + SLOTS_LEGEND + ")",
                    "RELEASE MEMORY (" + RELEASE_LEGEND + ")", "LOGIN", "QUARANTINED", TargetMaintenanceCommand.COLUMN,
                    "HOST CLEANUP", "CAPABILITIES"),
                    rows);
            if (releaseOffered) {
                int queued = queuedReleaseLeases(targets.api(context));
                if (queued > 0) {
                    context.out().println();
                    context.out().println(queuedLine(queued) + " in the queue for release memory.");
                }
            }
            return 0;
        }
    }

    // --- show ---

    @CommandLine.Command(name = "show", mixinStandardHelpOptions = true,
            description = {"One target in full: its slots, reservations and maximums, its slots total with where "
                    + "it comes from (the operator's setting, what its memory holds, or what its runner reported) "
                    + "and all three figures, its login state for claude "
                    + "and kimi, its login command for each (the docker run that signs its credential volume in), "
                    + "its quarantine, its newest connection (or, while its runner upgrades, from which "
                    + "version to which and since when), its node and kernel OOM kill counters with its "
                    + "last reported memory limit, the memory it holds back for the node's own processes, its "
                    + "release memory (offered, leased and free MB) and the release leases that wait for it, and "
                    + "whether it keeps a git mirror, an artifacts mirror and an image mirror, its host cleanup scope, and its maintenance: "
                    + "whether a window holds it now and until when, its ad hoc window, and its recurring "
                    + "schedules with when each next starts.",
                    "GET /system/api/targets/{id}; when the target offers release memory, then GET "
                            + "/system/api/targets/capacity?slotType=RELEASE. " + Doors.READ},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets show --target localhost", "  qits targets show --target localhost -o json",
                    "", "- loginCommand and kimiLoginCommand are null until a login state has arrived on the "
                            + "target's current connection: `qits targets sign-in` names that.",
                    "- A queued release lease waits for release memory on any target, not on one: the release "
                            + "queue is the same on every target.",
                    "- -o json prints the target as the service sends it and reads nothing else."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class ShowCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetsCommand targets;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = targets.json();
            String id = targets.targetId(context, target);
            JsonNode answer = targets.api(context).target(id);
            if (json) {
                Json.print(context.out(), answer);
                return 0;
            }
            Integer queued = offersReleaseMemory(answer) ? queuedReleaseLeases(targets.api(context)) : null;
            printTarget(context.out(), answer, queued);
            return 0;
        }
    }

    // --- create and rotate-token ---

    /**
     * The answer of createTarget or rotateTargetRegistrationToken: the install line alone on stdout,
     * and on stderr which target it is for, by name and id. The line carries the registration
     * token, so it is printed nowhere else, and no message here quotes the answer.
     */
    static void printInstallLine(CliContext context, boolean json, JsonNode answer, String what, String given)
            throws CliFailure {
        JsonNode target = answer == null ? JsonNodeFactory.instance.objectNode() : answer.path("target");
        String name = text(target, "name").isEmpty() ? given : text(target, "name");
        String id = text(target, "id");
        String named = SafeText.line(name) + (id.isEmpty() ? "" : " (" + SafeText.line(id) + ")");
        String installLine = answer == null ? "" : text(answer, "installLine");
        if (installLine.isBlank()) {
            throw new CliFailure("The service " + what + " target " + named + ", but its answer carries no install "
                    + "line.", CliFailure.FAILED);
        }
        if (json) {
            Json.print(context.out(), answer);
            return;
        }
        context.out().println(SafeText.line(installLine));
        context.err().println("Install line for target " + named + ": shown only this once. Run it on the "
                + "target's own machine; it installs the runner, which registers with it once. Lost, `qits targets "
                + "rotate-token --target " + SafeText.line(name) + "` makes a new one.");
    }

    @CommandLine.Command(name = "create", mixinStandardHelpOptions = true,
            description = {"Declare a target and print the line that installs its runner, with a one-time "
                    + "registration token in it.",
                    "POST /system/api/targets with {name, description?, reservations?: {workspace, desk}, "
                            + "slots?} (HTTP 201 {target, registrationToken, installLine}). " + Doors.WRITE,
                    "THE INSTALL LINE IS SHOWN ONLY THIS ONCE: it is printed alone on stdout and nowhere else. Run "
                            + "it on the target's own machine. Lost, `qits targets rotate-token` makes a new one."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets create --name buildbox",
                    "  qits targets create --name buildbox --description 'The build machine under the desk' "
                            + "--reserved-workspace 2 --reserved-desk 1",
                    "",
                    "- A reservation left out is not sent. HTTP 400: --slots is below the reservations' sum, or outside "
                            + "0..1024. HTTP 409 TARGET_NAME_TAKEN: the name is in use. HTTP 503: commissioning is "
                            + "off, or the runner plane is not configured or pins no runner version.",
                    "- -o json prints the service's answer: the target, the registration token and the install line.",
                    "- Not served by the qits MCP server: the token would land in a transcript."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(interaction = Interaction.LOCAL)
    public static class CreateCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetsCommand targets;

        @CommandLine.Option(names = "--name", paramLabel = "<name>", required = true,
                description = "The new target's name.")
        String name;

        @CommandLine.Option(names = "--description", paramLabel = "<text>", description = "Free text.")
        String description;

        @CommandLine.Option(names = "--reserved-workspace", paramLabel = "<n>",
                description = "Slots reserved for workspaces.")
        Integer reservedWorkspace;

        @CommandLine.Option(names = "--reserved-desk", paramLabel = "<n>",
                description = "Slots reserved for the desk.")
        Integer reservedDesk;

        @CommandLine.Option(names = "--slots", paramLabel = "<n>",
                description = "The slots the install line has the runner report (QITS_SYSTEM_RUNNER_SLOTS); default: "
                        + "the reported total, or the reservations' sum. It only seeds that report: the target's "
                        + "slots total follows its memory and the operator's setting (`qits targets update "
                        + "--slots`), and the report counts only while neither is known.")
        Integer slots;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = targets.json();
            String wanted = name == null ? "" : name.strip();
            if (wanted.isEmpty()) {
                throw new CliFailure("Name the target: --name <name>.", CliFailure.USAGE);
            }
            ObjectNode body = JsonNodeFactory.instance.objectNode();
            body.put("name", wanted);
            if (description != null) {
                body.put("description", description);
            }
            putReservations(body, reservedWorkspace, reservedDesk);
            if (slots != null) {
                body.put("slots", slots);
            }
            JsonNode answer = targets.api(context).createTarget(body);
            printInstallLine(context, json, answer, "declared", wanted);
            return 0;
        }
    }

    @CommandLine.Command(name = "rotate-token", mixinStandardHelpOptions = true,
            description = {"Mint a new registration token and print the line that installs its runner with it. On "
                    + "a target whose runner has not registered yet, this is the first token's replacement; on a "
                    + "REGISTERED target, running the new line reinstalls its runner under the same target (its id "
                    + "is kept) and the old runner's client is decommissioned once the new one registers.",
                    "POST /system/api/targets/{id}/registration-token with an optional {slots?} (HTTP 200 {target, "
                            + "registrationToken, installLine}). " + Doors.WRITE,
                    "THE INSTALL LINE IS SHOWN ONLY THIS ONCE: it is printed alone on stdout and nowhere else. Run "
                            + "it on the target's own machine."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets rotate-token --target buildbox",
                    "  qits targets rotate-token --target buildbox -o json",
                    "  qits targets rotate-token --target buildbox --slots 8",
                    "",
                    "- With no --slots, the request carries no body and the service picks max(reported total, the "
                            + "reservations' sum). HTTP 400: --slots is below the reservations' sum, or outside 0..1024. "
                            + "HTTP 503: commissioning is off, or the runner plane is not configured or pins no "
                            + "runner version.",
                    "- -o json prints the service's answer: the target, the registration token and the install line.",
                    "- Not served by the qits MCP server: the token would land in a transcript."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(interaction = Interaction.LOCAL)
    public static class RotateTokenCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetsCommand targets;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @CommandLine.Option(names = "--slots", paramLabel = "<n>",
                description = "The slots the new install line has the runner report (QITS_SYSTEM_RUNNER_SLOTS); "
                        + "default: the reported total, or the reservations' sum. It only seeds that report: the "
                        + "target's slots total follows its memory and the operator's setting (`qits targets update "
                        + "--slots`), and the report counts only while neither is known.")
        Integer slots;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = targets.json();
            String id = targets.targetId(context, target);
            JsonNode answer = targets.api(context).rotateTargetRegistrationToken(id, slots);
            printInstallLine(context, json, answer, "rotated the registration token of", target.strip());
            return 0;
        }
    }

    // --- update ---

    @CommandLine.Command(name = "update", mixinStandardHelpOptions = true,
            description = {"Change a target's description, slot reservations, slot maximums, node memory reserve, "
                    + "slots setting, node mirror or release memory. Only what is given is sent; a reservation, "
                    + "maximum, reserve, setting, mirror option or release memory left out keeps its value. "
                    + "--release-memory is the memory, in MB, the target offers to release work; the memory of "
                    + "every other lease there is that much smaller. A reservation is a floor, not a limit: a "
                    + "type may use more while shared slots are free. A maximum is the limit: a type never runs "
                    + "more leases than its maximum on that target. The slots setting is the operator's ceiling on "
                    + "the target's slots total: the total is the smaller of it and what the target's memory holds. "
                    + "`none` clears a maximum or the slots setting, puts the node memory reserve back on the "
                    + "global one, and stops offering release memory. --git-mirror turns the target's node mirror, a read-only git mirror its runner "
                    + "runs beside the leases, on or off. --artifacts-mirror turns on or off that same node mirror's "
                    + "caching of maven and npm reads for builds, workspaces and CI steps on that node; it is reads "
                    + "only, since publishing always goes straight to qits-artifacts. --image-mirror turns on or off "
                    + "that same node mirror's caching of container image reads for builds on that node, in front "
                    + "of the registry and the platform's own image mirror; it is reads only, since CI always "
                    + "pushes a built image straight to the registry. --host-cleanup sets what the target's runner "
                    + "may clean on its node (`qits targets docker gc`): OWN, the default, only dangling images "
                    + "and build cache; NODE also unused, unpinned tagged images and anonymous unused volumes, "
                    + "for a node the platform has to itself.",
                    "PATCH /system/api/targets/{id} with {description?, reservations?: {workspace?, desk?}, "
                            + "maximums?: {workspace?, desk?}, nodeMemoryReserve?, slots?, "
                            + "gitMirror?, artifactsMirror?, imageMirror?, releaseMemory?, hostCleanup?}. " + Doors.WRITE},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets update --target localhost --reserved-workspace 2 --reserved-desk 1",
                    "  qits targets update --target localhost --description 'The build machine under the desk'",
                    "  qits targets update --target ws-proof --max-workspace 2",
                    "  qits targets update --target localhost --node-memory-reserve 10g",
                    "  qits targets update --target localhost --slots 4",
                    "  qits targets update --target localhost --slots none",
                    "  qits targets update --target localhost --git-mirror on",
                    "  qits targets update --target localhost --artifacts-mirror on",
                    "  qits targets update --target localhost --image-mirror on",
                    "  qits targets update --target localhost --host-cleanup NODE",
                    "  qits targets update --target localhost --release-memory 8000",
                    "  qits targets update --target localhost --release-memory none",
                    "",
                    "- A blank --description clears it. HTTP 409 RESERVATIONS_EXCEED_TOTAL: their sum is above the "
                            + "target's slots total as the update leaves it. HTTP 409 MAXIMUM_BELOW_RESERVATION: a maximum would be below "
                            + "that type's reservation. HTTP 400 SLOTS_EXCEED_MEMORY: the target's reported memory "
                            + "can never hold the maximum or the reservations; the message names the limit. HTTP 400 on "
                            + "--node-memory-reserve: the service could not read the size. HTTP 400 "
                            + "RELEASE_MEMORY_EXCEEDS_MEMORY: the release memory is above the target's memory less its "
                            + "node memory reserve; the message names the most it can offer.",
                    "- --release-memory none sends an explicit null; 0 is sent as 0. The service reads both as "
                            + "\"offers none\".",
                    "- `qits targets show` prints the slots total with where it comes from; `qits targets recalculate` "
                            + "works it out again at once.",
                    "- Turning --git-mirror on commissions the mirror's client at qits-idp first: HTTP 502 "
                            + "IDP_REFUSED when qits-idp refuses it, HTTP 503 COMMISSIONING_OFF when this service "
                            + "commissions nothing. Turning it off gives the client back.",
                    "- Turning --artifacts-mirror off keeps what it has already cached: `qits targets "
                            + "reset-mirror --mirror artifacts` deletes it.",
                    "- Turning --image-mirror off keeps what it has already cached: `qits targets "
                            + "reset-mirror --mirror images` deletes it."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class UpdateCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetsCommand targets;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @CommandLine.Option(names = "--reserved-workspace", paramLabel = "<n>",
                description = "Slots reserved for workspaces.")
        Integer reservedWorkspace;

        @CommandLine.Option(names = "--reserved-desk", paramLabel = "<n>",
                description = "Slots reserved for the desk.")
        Integer reservedDesk;

        @CommandLine.Option(names = "--max-workspace", paramLabel = "<n>|none",
                description = "Maximum slots this target ever runs for workspace leases; `none` clears it, leaving "
                        + "no ceiling.")
        String maxWorkspace;

        @CommandLine.Option(names = "--max-desk", paramLabel = "<n>|none",
                description = "Maximum slots this target ever runs for desk leases; `none` clears it, leaving no "
                        + "ceiling.")
        String maxDesk;

        @CommandLine.Option(names = "--node-memory-reserve", paramLabel = "<size>|none",
                description = "Memory the placement holds back on this target for the node's own processes, "
                        + "instead of the global reserve (2g): for a node that also runs the platform's own "
                        + "services, such as the platform host. A docker size (10g, 512m; b, k, m or g, binary "
                        + "multiples) or a number of bytes; `none` puts it back on the global reserve.")
        String nodeMemoryReserve;

        @CommandLine.Option(names = "--slots", paramLabel = "<n>|none",
                description = "The operator's ceiling on this target's slots total, 0..1024: the total is the "
                        + "smaller of it and what the target's memory holds. `none` clears it, so the memory's "
                        + "figure (or, with no memory reported, the runner's own) is the total again.")
        String slots;

        @CommandLine.Option(names = "--git-mirror", paramLabel = "on|off",
                description = "Whether this target keeps a node mirror (qits-3003): a read-only git mirror its "
                        + "runner runs beside the leases. `on` commissions the mirror's client at qits-idp; `off` "
                        + "gives it back. Left out, it is unchanged.")
        String gitMirror;

        @CommandLine.Option(names = "--artifacts-mirror", paramLabel = "on|off",
                description = "Whether this target's node mirror also caches maven and npm reads for builds, "
                        + "workspaces and CI steps on that node (qits-3004): reads only, since publishing always "
                        + "goes straight to qits-artifacts. `on` turns the cache on; `off` turns it off but keeps "
                        + "what it has already cached (`qits targets reset-mirror --mirror artifacts` deletes it). "
                        + "Left out, it is unchanged.")
        String artifactsMirror;

        @CommandLine.Option(names = "--image-mirror", paramLabel = "on|off",
                description = "Whether this target's node mirror also caches container image reads for builds "
                        + "on that node (qits-3005): reads only, since CI always pushes a built image straight "
                        + "to the registry. `on` turns the cache on; `off` turns it off but keeps what it has "
                        + "already cached (`qits targets reset-mirror --mirror images` deletes it). Left out, "
                        + "it is unchanged.")
        String imageMirror;

        @CommandLine.Option(names = "--host-cleanup", paramLabel = "OWN|NODE",
                description = "What this target's runner may clean on its node (qits-4262): OWN, the default, "
                        + "only dangling images and build cache; NODE also unused, unpinned tagged images and "
                        + "anonymous unused volumes, for a node the platform has to itself. Left out, it is "
                        + "unchanged.")
        String hostCleanup;

        @CommandLine.Option(names = "--release-memory", paramLabel = "<MB>|none",
                description = "The memory this target offers to release work, in MB (qits-3371): 8000 is "
                        + "about 8 GB. At most the target's memory less its node memory reserve. `none` or 0 "
                        + "offers none. Left out, it is unchanged.")
        String releaseMemory;

        @CommandLine.Option(names = "--description", paramLabel = "<text>", description = "Free text.")
        String description;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = targets.json();
            String id = targets.targetId(context, target);
            ObjectNode change = JsonNodeFactory.instance.objectNode();
            if (description != null) {
                change.put("description", description);
            }
            putReservations(change, reservedWorkspace, reservedDesk);
            putMaximums(change, maxWorkspace, maxDesk);
            putNodeMemoryReserve(change, nodeMemoryReserve);
            putSlotsSetting(change, slots);
            putGitMirror(change, gitMirror);
            putArtifactsMirror(change, artifactsMirror);
            putImageMirror(change, imageMirror);
            putReleaseMemory(change, releaseMemory);
            putHostCleanup(change, hostCleanup);
            if (change.isEmpty()) {
                throw new CliFailure("Nothing to change: give --reserved-workspace, --reserved-desk, "
                        + "--max-workspace, --max-desk, --node-memory-reserve, "
                        + "--slots, --git-mirror, --artifacts-mirror, --image-mirror, --host-cleanup, --release-memory or --description.",
                        CliFailure.USAGE);
            }
            JsonNode answer = targets.api(context).patchTarget(id, change);
            if (json) {
                Json.print(context.out(), answer);
                return 0;
            }
            context.out().println("Target " + SafeText.line(text(answer, "name")) + ": " + slots(answer)
                    + " (" + SLOTS_LEGEND + "), "
                    + cell(answer, "description", 100) + ".");
            String release = change.has("releaseMemory") ? releaseMemoryRow(answer) : null;
            if (release != null) {
                context.out().println("Release memory: " + release + ".");
            }
            return 0;
        }
    }

    // --- recalculate (qits-2940) ---

    @CommandLine.Command(name = "recalculate", mixinStandardHelpOptions = true,
            description = {"Work a target's slots total out again now, from its memory, the operator's slots "
                    + "setting and what its runner reported, and print the target as `qits targets show` does. "
                    + "The service does this itself on the runner's hello, on a memory report that moved, on an "
                    + "update and at every boot; this is for when a slot type's price (its last charge there) has "
                    + "moved since. A total that moves is sent to the target's runner and may grant leases that "
                    + "were waiting.",
                    "POST /system/api/targets/{id}/slots/recalculate, no body (HTTP 200, the target). "
                            + Doors.RECALCULATE},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets recalculate --target localhost",
                    "  qits targets recalculate --target localhost -o json",
                    "", "- The slots total is the smaller of the operator's setting (`qits targets update --slots`) "
                            + "and what the target's memory holds, else what its runner reported."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class RecalculateCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetsCommand targets;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = targets.json();
            String id = targets.targetId(context, target);
            JsonNode answer = targets.api(context).recalculateTargetSlots(id);
            if (json) {
                Json.print(context.out(), answer);
                return 0;
            }
            printTarget(context.out(), answer);
            return 0;
        }
    }

    // --- reset-mirror (qits-3021) ---

    @CommandLine.Command(name = "reset-mirror", mixinStandardHelpOptions = true,
            description = {"Reset one of a target's node mirror caches: its runner drops the cache (the git "
                    + "mirror's container and its state volume, or the node's artifacts or image cache) and, while that "
                    + "option is on, starts it again empty, git from a fresh clone. It is always available, whether the option is on or off "
                    + "and whether the target is connected or not: the service records the reset and its runner applies it asynchronously, "
                    + "at once when it is connected, else at its next ack. While the git mirror rebuilds, leases read "
                    + "from githost. --mirror artifacts deletes the node's artifacts cache: the next builds there "
                    + "fetch everything again from qits-artifacts and the upstream mirrors. --mirror images deletes "
                    + "the node's image cache: the next builds there fetch every base layer again from the registry "
                    + "and the platform's image mirror. Turning an option off "
                    + "keeps its cache; this is how to drop it.",
                    "POST /system/api/targets/{id}/node-mirror/reset, {mirror} (HTTP 202, the target). "
                            + Doors.RESET_MIRROR},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets reset-mirror --target localhost --mirror git",
                    "  qits targets reset-mirror --target localhost --mirror artifacts",
                    "  qits targets reset-mirror --target localhost --mirror images",
                    "  qits targets reset-mirror --target localhost --mirror git -o json",
                    "", "- --mirror takes git or artifacts (qits-3004), or images (qits-3005); any other is "
                            + "refused: HTTP 400 UNKNOWN_MIRROR.",
                    "- `qits targets show -o json` reads mirrorResets.<mirror>.generation, the reset asked for; "
                            + "the runner's nodeMirror health check reports the one it applied."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class ResetMirrorCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetsCommand targets;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @CommandLine.Option(names = "--mirror", paramLabel = "git|artifacts|images", required = true,
                description = "The node mirror whose cache to reset: git (its clones, cloned afresh), "
                        + "artifacts (the node's artifacts cache; the next builds there fetch everything again) or "
                        + "images (the node's image cache; the next builds there fetch every base layer again).")
        String mirror;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = targets.json();
            String id = targets.targetId(context, target);
            String option = mirror.strip().toLowerCase(Locale.ROOT);
            JsonNode answer = targets.api(context).resetTargetNodeMirror(id, option);
            if (json) {
                Json.print(context.out(), answer);
                return 0;
            }
            JsonNode generation = answer.path("mirrorResets").path(option).path("generation");
            context.out().println("Asked target " + SafeText.line(target.strip()) + " to reset its "
                    + SafeText.line(option) + " node mirror"
                    + (generation.isNumber() ? " (generation " + generation.asLong() + ")" : "")
                    + ". Its runner applies it asynchronously: at once when it is connected, else at its next "
                    + "ack.");
            return 0;
        }
    }

    /** greenlight, healthcheck and login-check: one POST each, no body, as a person's buttons send it. */
    abstract static class TargetVerb extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetsCommand targets;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        abstract JsonNode call(TargetsApi api, String id) throws CliFailure, InterruptedException;

        abstract String done(String name, JsonNode answer);

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = targets.json();
            String id = targets.targetId(context, target);
            JsonNode answer = call(targets.api(context), id);
            if (json) {
                if (answer != null && !answer.isNull()) {
                    Json.print(context.out(), answer);
                }
                return 0;
            }
            context.out().println(done(SafeText.line(targetName(target)), answer));
            return 0;
        }

        /** The name as given, for the message; `--target` by id still reads back as the id it was given. */
        private static String targetName(String given) {
            return given == null ? "" : given.strip();
        }
    }

    @CommandLine.Command(name = "greenlight", mixinStandardHelpOptions = true,
            description = {"Lift a target's quarantine. The service quarantines a target itself, after a failed "
                    + "health check, or when it registers.",
                    "POST /system/api/targets/{id}/greenlight, no body. " + Doors.ADMIN_ONLY},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets greenlight --target localhost"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class GreenlightCommand extends TargetVerb {
        @Override
        JsonNode call(TargetsApi api, String id) throws CliFailure, InterruptedException {
            return api.greenlightTarget(id);
        }

        @Override
        String done(String name, JsonNode answer) {
            return "Target " + name + (answer != null && answer.path("quarantined").asBoolean(false)
                    ? " is still quarantined." : " is out of quarantine.");
        }
    }

    @CommandLine.Command(name = "healthcheck", mixinStandardHelpOptions = true,
            description = {"Ask a connected target for a health check now. The result arrives with a later "
                    + "`qits targets show`.",
                    "POST /system/api/targets/{id}/healthcheck, no body (HTTP 202 {requestId}). " + Doors.READ},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets healthcheck --target localhost",
                    "", "- A disconnected target is refused: HTTP 409 TARGET_UNAVAILABLE."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class HealthcheckCommand extends TargetVerb {
        @Override
        JsonNode call(TargetsApi api, String id) throws CliFailure, InterruptedException {
            return api.requestTargetHealthCheck(id);
        }

        @Override
        String done(String name, JsonNode answer) {
            return "Queued a health check on target " + name + ".";
        }
    }

    @CommandLine.Command(name = "login-check", mixinStandardHelpOptions = true,
            description = {"Ask a connected target to probe its credential volume's sign-in again. The result "
                    + "shows in a later `qits targets show` or `qits targets list`.",
                    "POST /system/api/targets/{id}/login-check, no body (HTTP 202). " + Doors.ADMIN_ONLY},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets login-check --target localhost",
                    "", "- A disconnected target is refused: HTTP 409 TARGET_UNAVAILABLE."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class LoginCheckCommand extends TargetVerb {
        @Override
        JsonNode call(TargetsApi api, String id) throws CliFailure, InterruptedException {
            return api.requestTargetLoginCheck(id);
        }

        @Override
        String done(String name, JsonNode answer) {
            return "Asked target " + name + " to check its credential volume's sign-in.";
        }
    }

    @CommandLine.Command(name = "delete", mixinStandardHelpOptions = true,
            description = {"Decommission a target: retire its runner and give its credentials back.",
                    "DELETE /system/api/targets/{id}. " + Doors.WRITE},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets delete --target localhost",
                    "", "- A target that still holds a lease that has not ended is refused: HTTP 409 TARGET_BUSY."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class DeleteCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetsCommand targets;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = targets.json();
            String id = targets.targetId(context, target);
            targets.api(context).deleteTarget(id);
            if (!json) {
                context.out().println("Deleted target " + SafeText.line(target.strip()) + ".");
            }
            return 0;
        }
    }

    // --- leases ---

    @CommandLine.Command(name = "leases", mixinStandardHelpOptions = true,
            subcommands = {TargetsCommand.LeasesCommand.ShowLeaseCommand.class,
                    TargetsCommand.LeasesCommand.EndLeaseCommand.class},
            description = {"Leases, oldest first: filter by target, slot type (workspace, desk or "
                    + "release) or state. Each lease shows its work key and, for a release lease, the MB of "
                    + "release memory it takes (a QUEUED one: the MB it waits for). show reads one lease; end "
                    + "ends one.",
                    "GET /system/api/leases?targetId=&slotType=&state=. " + Doors.LEASES},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets leases", "  qits targets leases --target localhost",
                    "  qits targets leases --type workspace --state RUNNING",
                    "  qits targets leases --type release",
                    "  qits targets leases --type release --state QUEUED",
                    "  qits targets leases show 3f2a9c1e-0000-4000-8000-000000000001",
                    "  qits targets leases end 3f2a9c1e-0000-4000-8000-000000000001 --reason 'stuck in ENDING'"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class LeasesCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetsCommand targets;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", description = "Only this target's leases.")
        String target;

        @CommandLine.Option(names = "--type", paramLabel = "workspace|desk|release",
                description = "Only this slot type.")
        String type;

        @CommandLine.Option(names = "--state", paramLabel = "<state>",
                description = "Only this state: QUEUED, GRANTED, RUNNING, EXITED, FAILED, ENDING or ENDED.")
        String state;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = targets.json();
            String targetId = target == null || target.isBlank() ? null : targets.targetId(context, target);
            JsonNode answer = targets.api(context).leases(targetId, type, state);
            if (json) {
                Json.print(context.out(), answer);
                return 0;
            }
            List<List<String>> rows = new ArrayList<>();
            for (JsonNode lease : answer) {
                rows.add(List.of(cell(lease, "id", 36), cell(lease, "slotType", 10),
                        cell(lease, "ownerApp", 16) + "/" + cell(lease, "ownerRef", 30), cell(lease, "workKey", 40),
                        cell(lease, "state", 10), releaseMemoryCell(lease), cell(lease, "detail", 60),
                        resolversCell(lease), Table.time(text(lease, "requestedAt"))));
            }
            if (rows.isEmpty()) {
                context.out().println("No leases.");
                return 0;
            }
            Table.print(context.out(), "",
                    List.of("ID", "TYPE", "OWNER", "WORK", "STATE", "RELEASE MEMORY", "DETAIL", "RESOLVERS", "REQUESTED"),
                    rows);
            return 0;
        }

        /**
         * A lease's release memory (qits-3532): {@code 4000 MB} for a release lease, {@code 0 MB} for its
         * checkout or dependency step, which takes none; {@code -} on every other type, whose {@code
         * releaseMemory} is null, and for an older service that sends no field.
         */
        static String releaseMemoryCell(JsonNode lease) {
            JsonNode mb = lease.path("releaseMemory");
            return mb.isNumber() ? mb.asInt() + " MB" : "-";
        }

        /** A lease's fields, for a person; what {@code show} and {@code end} print. */
        static void printLease(PrintStream out, JsonNode lease) {
            List<List<String>> rows = new ArrayList<>();
            rows.add(List.of("id", cell(lease, "id", 60)));
            rows.add(List.of("slot type", cell(lease, "slotType", 20)));
            rows.add(List.of("owner", cell(lease, "ownerApp", 60) + "/" + cell(lease, "ownerRef", 120)));
            rows.add(List.of("state", cell(lease, "state", 20)));
            rows.add(List.of("detail", cell(lease, "detail", 400)));
            String resolvers = resolversLine(lease);
            if (resolvers != null) {
                rows.add(List.of("resolvers", resolvers));
            }
            if (lease.path("resolversStale").asBoolean(false)) {
                rows.add(List.of("stale", "yes — the node has a resolver this container lacks"));
            }
            rows.add(List.of("target", cell(lease, "targetId", 60)));
            rows.add(List.of("project", cell(lease, "projectId", 60)));
            rows.add(List.of("work", cell(lease, "workKey", 120)));
            if (lease.path("releaseMemory").isNumber()) {
                rows.add(List.of("release memory", releaseMemoryCell(lease)));
            }
            rows.add(List.of("priority", cell(lease, "priority", 10)));
            rows.add(List.of("exit code", cell(lease, "exitCode", 10)));
            rows.add(List.of("oom kills", oomKills(lease)));
            rows.add(List.of("memory peak", memoryPeak(lease)));
            rows.add(List.of("requested", Table.time(text(lease, "requestedAt"))));
            rows.add(List.of("granted", Table.time(text(lease, "grantedAt"))));
            rows.add(List.of("started", Table.time(text(lease, "startedAt"))));
            rows.add(List.of("ended", Table.time(text(lease, "endedAt"))));
            Table.print(out, "  ", null, rows);
        }

        /**
         * A lease's OOM kills (qits-1818): {@code <n> (<scope>)}, with {@code , container OOM-killed}
         * appended when the container's own {@code oomKilled} is true; {@code -} when {@code oomKills}
         * is null (an older service, or a lease no OOM killer ever touched).
         */
        static String oomKills(JsonNode lease) {
            String kills = text(lease, "oomKills");
            if (kills.isEmpty()) {
                return "-";
            }
            String scope = text(lease, "oomScope");
            boolean killed = lease.path("oomKilled").asBoolean(false);
            StringBuilder detail = new StringBuilder(scope);
            if (killed) {
                if (!detail.isEmpty()) {
                    detail.append(", ");
                }
                detail.append("container OOM-killed");
            }
            return detail.isEmpty() ? kills : kills + " (" + detail + ")";
        }

        /** A lease's peak memory (qits-1818), {@code memoryPeakBytes}; {@code -} when it is null. */
        static String memoryPeak(JsonNode lease) {
            String bytes = text(lease, "memoryPeakBytes");
            return bytes.isEmpty() ? "-" : Table.bytes(Long.parseLong(bytes));
        }

        /**
         * A lease's resolvers (qits-2091), for {@code show}: the node tunnel or private edge
         * resolvers the lease's container may use, comma-separated; {@code node default} when the
         * list is empty, meaning the node's own default resolvers. {@code null} when {@code
         * resolvers} is absent (an older service), so the caller leaves the row out rather than
         * printing it empty.
         */
        static String resolversLine(JsonNode lease) {
            JsonNode resolvers = lease.path("resolvers");
            if (!resolvers.isArray()) {
                return null;
            }
            if (resolvers.isEmpty()) {
                return "node default";
            }
            List<String> values = new ArrayList<>();
            resolvers.forEach(value -> values.add(SafeText.line(value.asText())));
            return String.join(", ", values);
        }

        /**
         * A lease's resolvers, for the {@code leases} list: its first resolver, or {@code default}
         * when the list is empty; {@code -} when {@code resolvers} is absent (an older service).
         * Suffixed {@code " !"} when {@code resolversStale} is true: the node now has a resolver
         * (a node tunnel or private edge) this lease's container lacks.
         */
        static String resolversCell(JsonNode lease) {
            JsonNode resolvers = lease.path("resolvers");
            if (!resolvers.isArray()) {
                return "-";
            }
            String first = resolvers.isEmpty() ? "default" : SafeText.line(resolvers.get(0).asText());
            return lease.path("resolversStale").asBoolean(false) ? first + " !" : first;
        }

        static String leaseId(String given) throws CliFailure {
            String wanted = given == null ? "" : given.strip();
            if (!isUuid(wanted)) {
                throw new CliFailure("Name the lease by its id, a UUID (`qits targets leases` shows it).",
                        CliFailure.USAGE);
            }
            return wanted;
        }

        @CommandLine.Command(name = "show", mixinStandardHelpOptions = true,
                description = {"Show one lease: its slot type, owner, state and detail, its resolvers and whether "
                        + "they are stale, its target, its OOM kills and peak memory, and when it was requested, "
                        + "granted, started and ended. A lease the ENDING deadline or an operator ended says so in "
                        + "its detail.",
                        "GET /system/api/leases/{id}. " + Doors.LEASE},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  qits targets leases show 3f2a9c1e-0000-4000-8000-000000000001",
                        "  qits targets leases show 3f2a9c1e-0000-4000-8000-000000000001 -o json"},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
        public static class ShowLeaseCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            LeasesCommand leases;

            @CommandLine.Parameters(index = "0", paramLabel = "<lease id>", description = "The lease's id.")
            String lease;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                boolean json = leases.targets.json();
                JsonNode answer = leases.targets.api(context).getLease(leaseId(lease));
                if (json) {
                    Json.print(context.out(), answer);
                    return 0;
                }
                printLease(context.out(), answer);
                return 0;
            }
        }

        @CommandLine.Command(name = "end", mixinStandardHelpOptions = true,
                description = {"End a lease, then show it. A queued lease, or one with no target, is ENDED at once. "
                        + "A granted or running one goes ENDING: its runner removes the container and reports it "
                        + "gone, and then it is ENDED. A lease already ENDING that an operator ends goes ENDED at "
                        + "once: that is the door for a lease stuck in ENDING because its runner never reported.",
                        "The owning service (qits-release, qits-workspaces) hears of it from the lease's change event and "
                                + "lets go of its run or slot.",
                        "DELETE /system/api/leases/{id}?reason=. " + Doors.END_LEASE},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  qits targets leases end 3f2a9c1e-0000-4000-8000-000000000001",
                        "  qits targets leases end 3f2a9c1e-0000-4000-8000-000000000001 --reason 'runner gone'",
                        "",
                        "- --reason is recorded in the audit row, and in the detail of an ENDING lease it ends.",
                        "- Ending a lease stops what runs in it: a release step, or an agent's workspace container."},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {"0:The lease is ENDING or ENDED; it is printed.", HelpText.REFUSED, HelpText.USAGE})
        public static class EndLeaseCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            LeasesCommand leases;

            @CommandLine.Parameters(index = "0", paramLabel = "<lease id>", description = "The lease's id.")
            String lease;

            @CommandLine.Option(names = "--reason", paramLabel = "<text>",
                    description = "Why it is ended: recorded in the audit row, and in the detail of an ENDING "
                            + "lease.")
            String reason;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                boolean json = leases.targets.json();
                String id = leaseId(lease);
                JsonNode answer = leases.targets.api(context).endLease(id,
                        reason == null || reason.isBlank() ? null : reason.strip());
                if (json) {
                    Json.print(context.out(), answer);
                    return 0;
                }
                context.out().println("Lease " + id + " is " + SafeText.line(text(answer, "state")) + ".");
                printLease(context.out(), answer);
                return 0;
            }
        }
    }

    // --- sign-in ---

    @CommandLine.Command(name = "sign-in", mixinStandardHelpOptions = true,
            description = {"Sign a target's credential volume in for a harness: starts a sign-in on the target (or "
                    + "resumes one with --sign-in), prints its URL and code as the runner reports them, pastes a "
                    + "claude code typed on stdin back to it, and waits for the harness to report signed in.",
                    "GET /system/api/targets/{id}; POST .../sign-ins {harness} (or POST .../sign-ins/{id}/code "
                            + "{code} to resume with --sign-in and --code); then GET .../sign-ins/{id} every 2s "
                            + "until the sign-in ends, then GET /system/api/targets/{id} every 2s until login."
                            + "<harness> is PRESENT, or --timeout passes. " + Doors.ADMIN_ONLY,
                    "Already PRESENT: prints that and exits at once, nothing is started.",
                    "Without --target it starts nothing: it reads GET /system/api/targets and lists each target "
                            + "whose login for --harness is not PRESENT, with its login state and slots, and under "
                            + "each the command that signs it in. With every target signed in it says so. That "
                            + "read is open to any credential, qits:agent included."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets sign-in",
                    "  qits targets sign-in --harness kimi",
                    "  qits targets sign-in --target localhost",
                    "  qits targets sign-in --target localhost --harness kimi --timeout 2h",
                    "  qits targets sign-in --target localhost --sign-in <id> --code 123456",
                    "",
                    "- A claude sign-in pauses at AWAITING_CODE and asks for the code on stdin. With none given "
                            + "(stdin closed or empty), it prints the command that resumes the same sign-in with "
                            + "--sign-in and --code, and exits 1: the sign-in itself keeps running on the target "
                            + "until it expires.",
                    "- --sign-in resumes a sign-in already running, whose URL or code this command already showed; "
                            + "--code needs --sign-in and is a usage error alone.",
                    "- FAILED, EXPIRED or CANCELLED fails naming the state and its detail. --timeout reached "
                            + "deletes the sign-in (best effort) and fails naming the last state.",
                    "- Without --target, the list is the answer: it exits 0 whether or not a target needs a "
                            + "sign-in. --sign-in and --code need --target.",
                    "- --output has no effect here: this command prints notices, never the service's answer."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The harness reports PRESENT (already, or once the sign-in succeeds); or, without "
                    + "--target, the targets that need a sign-in were listed (or none does).",
                    "1:The platform refused or cannot be reached, the sign-in failed, expired or was cancelled, no "
                            + "code was given at AWAITING_CODE, or --timeout passed (the message names the last "
                            + "state, or the command that resumes).",
                    HelpText.USAGE})
    public static class SignInCommand extends PlatformCommand {

        static final Duration POLL = Duration.ofSeconds(2);
        private static final List<String> TERMINAL = List.of("FAILED", "EXPIRED", "CANCELLED");

        @CommandLine.ParentCommand
        TargetsCommand targets;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>",
                description = "The target's name or id. Left out: list the targets that need a sign-in, and start "
                        + "nothing.")
        String target;

        @CommandLine.Option(names = "--harness", paramLabel = "claude|kimi", defaultValue = "claude",
                description = "The harness to sign in, or to list the targets for. Default: claude.")
        String harness;

        @CommandLine.Option(names = "--timeout", paramLabel = "<duration>", defaultValue = "10m",
                description = "How long to wait: 30m, 2h, 1h30m, 1d or ISO-8601 (PT2H). Default: 10m.")
        String timeout;

        @CommandLine.Option(names = "--sign-in", paramLabel = "<id>",
                description = "Resume this sign-in instead of starting a new one.")
        String signIn;

        @CommandLine.Option(names = "--code", paramLabel = "<code>",
                description = "The code the browser showed, posted to --sign-in instead of reading one from stdin.")
        String code;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            if (code != null && signIn == null) {
                throw new CliFailure("--code needs --sign-in: it posts the code to a sign-in already running.",
                        CliFailure.USAGE);
            }
            String chosen = harness(harness);
            if (target == null) {
                if (signIn != null || code != null) {
                    throw new CliFailure((signIn != null ? "--sign-in" : "--code") + " needs --target: it resumes "
                            + "a sign-in on one target.", CliFailure.USAGE);
                }
                return listNeeded(context, targets.api(context), chosen);
            }
            Duration budget = SignInTimeout.parse(timeout);
            String id = targets.targetId(context, target);
            TargetsApi api = targets.api(context);
            JsonNode currentTarget = api.target(id);
            String name = text(currentTarget, "name");
            if ("PRESENT".equals(loginValue(currentTarget, chosen))) {
                context.out().println(SafeText.line(name) + " is already signed in.");
                return 0;
            }
            Instant deadline = context.clock().instant().plus(budget);

            JsonNode signInView = signIn == null ? api.createSignIn(id, chosen)
                    : code != null ? api.postSignInCode(id, signIn, code.strip()) : api.getSignIn(id, signIn);

            BufferedReader stdin = new BufferedReader(new InputStreamReader(context.in(), StandardCharsets.UTF_8));
            Set<String> printed = new HashSet<>();
            // A posted code leaves the view at AWAITING_CODE until the runner has passed it on: asking
            // again then would paste a second code into a login that is already checking the first.
            boolean codePosted = code != null;
            while (true) {
                String signInId = text(signInView, "signInId");
                String state = text(signInView, "state");
                printNotices(context, signInView, printed);

                if ("SUCCEEDED".equals(state)) {
                    return waitForLogin(context, api, id, chosen, name, deadline);
                }
                if (TERMINAL.contains(state)) {
                    String detail = text(signInView, "detail");
                    throw new CliFailure("Sign-in for " + SafeText.line(name) + " " + state
                            + (detail.isEmpty() ? "" : ": " + SafeText.line(detail)) + ".", CliFailure.FAILED);
                }
                if ("AWAITING_CODE".equals(state) && "claude".equals(chosen) && !codePosted) {
                    String pasted = readCode(context, stdin);
                    if (pasted == null) {
                        throw new CliFailure("No code given. Resume with `qits targets sign-in --target "
                                + SafeText.line(target.strip()) + " --sign-in " + SafeText.line(signInId)
                                + " --code <code>`.", CliFailure.FAILED);
                    }
                    signInView = api.postSignInCode(id, signInId, pasted);
                    codePosted = true;
                    continue;
                }
                if (!context.clock().instant().isBefore(deadline)) {
                    try {
                        api.deleteSignIn(id, signInId);
                    } catch (CliFailure ignored) {
                        // Best effort: the sign-in expires on its own if this does not reach the service.
                    }
                    throw new CliFailure("Sign-in for " + SafeText.line(name) + " is still " + state + " after "
                            + timeout.strip() + ".", CliFailure.FAILED);
                }
                context.sleeper().sleep(POLL);
                signInView = api.getSignIn(id, signInId);
            }
        }

        /**
         * Without {@code --target} (qits-2905): one read of {@code listTargets}, and every target whose
         * login for the harness is not PRESENT, with the command that signs it in. Nothing is started,
         * so a person told to "run qits targets sign-in" learns which target and what to type.
         */
        static int listNeeded(CliContext context, TargetsApi api, String harness)
                throws CliFailure, InterruptedException {
            JsonNode all = api.targets();
            if (all == null || all.isEmpty()) {
                context.out().println("No targets.");
                return 0;
            }
            List<JsonNode> needed = new ArrayList<>();
            for (JsonNode each : all) {
                if (!"PRESENT".equals(loginValue(each, harness))) {
                    needed.add(each);
                }
            }
            if (needed.isEmpty()) {
                context.out().println("Every target is signed in for " + harness + ".");
                return 0;
            }
            PrintStream out = context.out();
            out.println(needed.size() == 1 ? "1 target is not signed in for " + harness + ":"
                    : needed.size() + " targets are not signed in for " + harness + ":");
            for (JsonNode each : needed) {
                String name = text(each, "name");
                String named = SafeText.line(name.isEmpty() ? text(each, "id") : name);
                out.println();
                out.println("  " + named + "  login " + SafeText.line(loginValue(each, harness)) + ", slots "
                        + slots(each));
                out.println("    qits targets sign-in --target " + named + " --harness " + harness);
            }
            return 0;
        }

        /** After SUCCEEDED, the runner's own login probe: poll the target until the harness is PRESENT. */
        private int waitForLogin(CliContext context, TargetsApi api, String id, String harness, String name,
                Instant deadline) throws CliFailure, InterruptedException {
            while (true) {
                JsonNode current = api.target(id);
                String state = loginValue(current, harness);
                if ("PRESENT".equals(state)) {
                    context.out().println(SafeText.line(name) + " is signed in.");
                    return 0;
                }
                if (!context.clock().instant().isBefore(deadline)) {
                    throw new CliFailure("Target " + SafeText.line(name) + " is still " + state + " after "
                            + timeout.strip() + ".", CliFailure.FAILED);
                }
                context.sleeper().sleep(POLL);
            }
        }

        /** The URL and, for kimi, the user code: each printed once, the first time it shows up. */
        private static void printNotices(CliContext context, JsonNode signInView, Set<String> printed) {
            String url = text(signInView, "url");
            if (!url.isEmpty() && printed.add("url")) {
                context.out().println("Open this URL in a browser and sign in:");
                context.out().println("  " + SafeText.line(url));
            }
            String userCode = text(signInView, "userCode");
            if (!userCode.isEmpty() && printed.add("userCode")) {
                context.out().println("Enter the code " + SafeText.line(userCode) + " there.");
            }
        }

        /** One trimmed line pasted on stdin; null for an empty line or a closed stdin. */
        private static String readCode(CliContext context, BufferedReader stdin) throws CliFailure {
            context.out().println("Paste the code the browser shows:");
            context.out().flush();
            String line;
            try {
                line = stdin.readLine();
            } catch (IOException e) {
                throw new CliFailure("Cannot read the code from stdin: " + e.getMessage(), CliFailure.USAGE);
            }
            if (line == null || line.strip().isEmpty()) {
                return null;
            }
            return line.strip();
        }
    }
}
