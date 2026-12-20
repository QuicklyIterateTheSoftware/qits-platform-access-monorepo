package eu.wohlben.qits.cli.access.targets;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.ArrayNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.NullNode;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformClient.TextAnswer;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.Table;
import picocli.CommandLine;

import java.io.PrintStream;
import java.math.BigDecimal;
import java.math.MathContext;
import java.math.RoundingMode;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;
import static eu.wohlben.qits.cli.access.targets.TargetsCommand.LeasesCommand.leaseId;
import static eu.wohlben.qits.cli.access.targets.TargetsCommand.cell;

/**
 * {@code qits targets docker}: a target's own docker containers and volumes, read or handled
 * without a shell on it, over qits-system-service's {@code /system/api/targets/{id}/docker} and
 * {@code /leases/{id}/logs} (epic qits-1621, dossier "Docker over the runner socket"). The nested
 * group follows {@code workspaces/WorkspaceAgentsCommand.java}'s pattern: bare, it refuses and asks
 * for a command.
 * <p>
 * Served over MCP like the other {@code targets} verbs: no command here is {@code
 * Interaction.LOCAL}, and nothing here prints a secret, so none needs to be kept out of a
 * transcript the way {@code create} and {@code rotate-token} do.
 */
@CommandLine.Command(name = "docker", mixinStandardHelpOptions = true,
        subcommands = {TargetDockerCommand.PsCommand.class, TargetDockerCommand.InspectCommand.class,
                TargetDockerCommand.LogsCommand.class, TargetDockerCommand.ExecCommand.class,
                TargetDockerCommand.StopCommand.class, TargetDockerCommand.RmCommand.class,
                TargetDockerCommand.VolumesCommand.class, TargetDockerCommand.VolumeCommand.class,
                TargetDockerCommand.DfCommand.class, TargetDockerCommand.GcCommand.class,
                TargetDockerCommand.AuditCommand.class},
        description = {"A target's own docker containers and volumes: list and inspect them, read a container's "
                + "log (or a lease's own, by its id), run a command in one, stop or remove one, read the "
                + "target's disk use, free its disk with the garbage collection doors (gc), and read the target's audit trail.",
                "The runner answers only for resources it owns (named qits-system-runner-*, or labelled "
                        + "qits.system.runner=<targetId>); its own process container refuses exec, stop and rm."},
        footerHeading = "%nNotes:%n",
        footer = {"- " + Doors.DOCKER})
public class TargetDockerCommand implements Runnable {

    @CommandLine.ParentCommand
    TargetsCommand targets;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    /** A log or an exec's output: one line at a time, through {@link SafeText#line}; the runner's output is text. */
    static void printLines(PrintStream out, String text) {
        for (String line : (text == null ? "" : text).split("\n", -1)) {
            out.println(SafeText.line(line));
        }
    }

    // --- containers ---

    @CommandLine.Command(name = "ps", mixinStandardHelpOptions = true,
            description = {"The target runner's own containers (docker ps -a).",
                    "GET /system/api/targets/{id}/docker/containers. " + Doors.DOCKER},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets docker ps --target localhost", "  qits targets docker ps --target localhost -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class PsCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetDockerCommand docker;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = docker.targets.json();
            String id = docker.targets.targetId(context, target);
            JsonNode answer = docker.targets.api(context).containers(id);
            if (json) {
                TargetsCommand.Json.print(context.out(), answer);
                return 0;
            }
            List<List<String>> rows = new ArrayList<>();
            for (JsonNode row : answer) {
                rows.add(List.of(cell(row, "Names", 60), cell(row, "Image", 60), cell(row, "Status", 60)));
            }
            if (rows.isEmpty()) {
                context.out().println("No containers.");
                return 0;
            }
            Table.print(context.out(), "", List.of("NAME", "IMAGE", "STATUS"), rows);
            return 0;
        }
    }

    @CommandLine.Command(name = "inspect", mixinStandardHelpOptions = true,
            description = {"docker inspect of one of the runner's containers, secrets redacted.",
                    "GET /system/api/targets/{id}/docker/containers/{name}. " + Doors.DOCKER},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets docker inspect --target localhost qits-system-runner-work-ws-1-a1b2c3d4",
                    "", "- HTTP 404: no such target, or no such container of its runner."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class InspectCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetDockerCommand docker;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @CommandLine.Parameters(index = "0", paramLabel = "<name>", description = "The container's name.")
        String name;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            String id = docker.targets.targetId(context, target);
            JsonNode answer = docker.targets.api(context).container(id, containerName(name));
            TargetsCommand.Json.print(context.out(), answer);
            return 0;
        }
    }

    @CommandLine.Command(name = "logs", mixinStandardHelpOptions = true,
            description = {"A container's log: either --target and its name, or --lease and the lease ends up on "
                    + "its own container.",
                    "GET /system/api/targets/{id}/docker/containers/{name}/logs?tail=&since=, or GET "
                            + "/system/api/leases/{id}/logs?tail=&since= for --lease. text/plain. " + Doors.DOCKER},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets docker logs --target localhost qits-system-runner-work-ws-1-a1b2c3d4",
                    "  qits targets docker logs --target localhost qits-system-runner-work-ws-1-a1b2c3d4 --tail 50",
                    "  qits targets docker logs --lease 3f2a9c1e-0000-4000-8000-000000000001",
                    "",
                    "- --tail defaults to 200 and is capped at 5000 by the service; the output is capped at 1 MiB, "
                            + "and a notice on stderr says so when the service cut it.",
                    "- --lease reads the lease's own container, resolved by its target and the "
                            + "qits.system.runner.lease label; HTTP 404: no such lease, it is on no target, or its "
                            + "container is gone. HTTP 409 TARGET_UNAVAILABLE: its target is not connected.",
                    "- -o json has no effect here: the log is always printed as text."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class LogsCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetDockerCommand docker;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>",
                description = "The target's name or id; needs the container's name too.")
        String target;

        @CommandLine.Option(names = "--lease", paramLabel = "<id>",
                description = "A lease's id: reads its own container's log, on its target.")
        String lease;

        @CommandLine.Parameters(index = "0", arity = "0..1", paramLabel = "<name>",
                description = "The container's name; required with --target, and not given with --lease.")
        String name;

        @CommandLine.Option(names = "--tail", paramLabel = "<n>", description = "The newest lines to read.")
        Integer tail;

        @CommandLine.Option(names = "--since", paramLabel = "<s>", description = "Only lines at or after this time.")
        String since;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean byTarget = target != null && !target.isBlank();
            boolean byLease = lease != null && !lease.isBlank();
            if (byTarget == byLease) {
                throw new CliFailure("Give --target <name|id> <container>, or --lease <id>, not both or neither.",
                        CliFailure.USAGE);
            }
            TextAnswer answer;
            if (byTarget) {
                String id = docker.targets.targetId(context, target);
                answer = docker.targets.api(context).containerLogs(id, containerName(name), tail, since);
            } else {
                if (name != null && !name.isBlank()) {
                    throw new CliFailure("--lease reads its own container; it takes no container name.",
                            CliFailure.USAGE);
                }
                answer = docker.targets.api(context).leaseLogs(leaseId(lease), tail, since);
            }
            printLines(context.out(), answer.body());
            if (answer.truncated()) {
                context.err().println("The log was cut off at 1 MiB; --since or a smaller --tail reads less of it.");
            }
            return 0;
        }
    }

    @CommandLine.Command(name = "exec", mixinStandardHelpOptions = true,
            description = {"docker exec in one of the runner's containers: no TTY, no stdin.",
                    "POST /system/api/targets/{id}/docker/containers/{name}/exec {argv, timeoutSeconds?}. "
                            + Doors.DOCKER},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets docker exec --target localhost qits-system-runner-work-ws-1-a1b2c3d4 -- ls -la",
                    "  qits targets docker exec --target localhost qits-system-runner-work-ws-1-a1b2c3d4 --timeout "
                            + "60 -- cat /etc/hostname",
                    "",
                    "- --timeout defaults to 30 and is capped at 120 by the service; stdout and stderr are capped "
                            + "at 1 MiB each, each with its own truncation notice on stderr.",
                    "- The exit code is the command run in the container's, printed and also this command's own "
                            + "exit code when it is 0..125 (a shell's reserved range above that prints but is not "
                            + "repeated as this command's exit, to keep it inside this CLI's own codes).",
                    "- HTTP 403 DOCKER_REFUSED: the runner's own process container."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0-125:The command ran, with this exit code.",
                    "126,127:The command ran; its own exit code is printed, but not repeated here.", HelpText.REFUSED,
                    HelpText.USAGE})
    public static class ExecCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetDockerCommand docker;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @CommandLine.Parameters(index = "0", paramLabel = "<name>", description = "The container's name.")
        String name;

        @CommandLine.Option(names = "--timeout", paramLabel = "<seconds>",
                description = "How long it may run; default 30, at most 120.")
        Integer timeout;

        @CommandLine.Parameters(index = "1..*", paramLabel = "<argv>",
                description = "The command and its arguments, after --; no shell is put in front.")
        List<String> argv;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            if (argv == null || argv.isEmpty()) {
                throw new CliFailure("Name the command to run, after --: `qits targets docker exec --target "
                        + "<t> <name> -- <argv...>`.", CliFailure.USAGE);
            }
            String id = docker.targets.targetId(context, target);
            JsonNode answer = docker.targets.api(context)
                    .execInContainer(id, containerName(name), argv, timeout);
            boolean json = docker.targets.json();
            if (json) {
                TargetsCommand.Json.print(context.out(), answer);
            } else {
                printLines(context.out(), text(answer, "stdout"));
                printLines(context.err(), text(answer, "stderr"));
                if (answer.path("truncated").asBoolean(false)) {
                    context.err().println("stdout or stderr was cut off at 1 MiB.");
                }
            }
            int exitCode = answer.path("exitCode").asInt(-1);
            return exitCode >= 0 && exitCode <= 125 ? exitCode : 0;
        }
    }

    @CommandLine.Command(name = "stop", mixinStandardHelpOptions = true,
            description = {"docker stop -t 10 of one of the runner's containers.",
                    "POST /system/api/targets/{id}/docker/containers/{name}/stop, no body. " + Doors.DOCKER},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets docker stop --target localhost qits-system-runner-work-ws-1-a1b2c3d4",
                    "", "- HTTP 403 DOCKER_REFUSED: the runner's own process container."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class StopCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetDockerCommand docker;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @CommandLine.Parameters(index = "0", paramLabel = "<name>", description = "The container's name.")
        String name;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = docker.targets.json();
            String id = docker.targets.targetId(context, target);
            String container = containerName(name);
            JsonNode answer = docker.targets.api(context).stopContainer(id, container);
            if (json) {
                TargetsCommand.Json.print(context.out(), answer);
                return 0;
            }
            context.out().println("Stopped " + SafeText.line(container) + ".");
            return 0;
        }
    }

    @CommandLine.Command(name = "rm", mixinStandardHelpOptions = true,
            description = {"docker rm -f of one of the runner's containers.",
                    "DELETE /system/api/targets/{id}/docker/containers/{name}. " + Doors.DOCKER},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets docker rm --target localhost qits-system-runner-work-ws-1-a1b2c3d4",
                    "", "- HTTP 403 DOCKER_REFUSED: the runner's own process container."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class RmCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetDockerCommand docker;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @CommandLine.Parameters(index = "0", paramLabel = "<name>", description = "The container's name.")
        String name;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = docker.targets.json();
            String id = docker.targets.targetId(context, target);
            String container = containerName(name);
            JsonNode answer = docker.targets.api(context).removeContainer(id, container);
            if (json) {
                TargetsCommand.Json.print(context.out(), answer);
                return 0;
            }
            context.out().println("Removed " + SafeText.line(container) + ".");
            return 0;
        }
    }

    // --- volumes ---

    @CommandLine.Command(name = "volumes", mixinStandardHelpOptions = true,
            description = {"The target runner's own volumes (docker volume ls): those carrying its owner label, and those a container it owns mounts.",
                    "GET /system/api/targets/{id}/docker/volumes; with --size also "
                            + "GET /system/api/targets/{id}/docker/volume-sizes. " + Doors.DOCKER},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets docker volumes --target localhost",
                    "  qits targets docker volumes --target localhost --size",
                    "",
                    "- OWNED BY says why the runner counts a volume as its own: label (it carries the runner's "
                            + "owner label) or mirror (the target's node mirror holds it). A dash: the service did not say.",
                    "- --size adds a SIZE column from docker system df -v, in docker's decimal units (1.5GB). "
                            + "A dash: docker did not measure that volume, or did not list it. Measuring walks "
                            + "every volume, so it can take a while: the service waits up to 135 s for the runner, "
                            + "and this command up to 150 s.",
                    "- When the sizes cannot be read (HTTP 403, 502 DOCKER_FAILED, 504 because the runner did not "
                            + "answer in time, or no answer within 150 s), the listing is printed without them and "
                            + "one line on stderr says why. -o json with --size adds sizeBytes and links to each row."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class VolumesCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetDockerCommand docker;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @CommandLine.Option(names = "--size",
                description = "Also read each volume's size (docker system df -v), which can take up to 150 s.")
        boolean size;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = docker.targets.json();
            String id = docker.targets.targetId(context, target);
            TargetsApi api = docker.targets.api(context);
            JsonNode answer = api.volumes(id);
            Map<String, JsonNode> sizes = null;
            if (size) {
                try {
                    JsonNode measured = api.volumeSizes(id);
                    sizes = sizesByName(measured);
                    if (measured.path("truncated").asBoolean(false)) {
                        context.err().println("docker's size answer was cut off: a volume it did not list shows "
                                + (json ? "null." : "a dash."));
                    }
                } catch (CliFailure failure) {
                    context.err().println("Sizes unavailable: " + sizesUnavailable(failure));
                }
            }
            if (json) {
                TargetsCommand.Json.print(context.out(), sizes == null ? answer : withSizes(answer, sizes));
                return 0;
            }
            List<String> header = new ArrayList<>(List.of("NAME", "DRIVER", "SCOPE", "OWNED BY"));
            if (sizes != null) {
                header.add("SIZE");
            }
            List<List<String>> rows = new ArrayList<>();
            for (JsonNode row : answer) {
                List<String> cells = new ArrayList<>(List.of(cell(row, "Name", 80), cell(row, "Driver", 20),
                        cell(row, "Scope", 20), cell(row, "ownedBy", 10)));
                if (sizes != null) {
                    cells.add(humanSize(sizes.get(row.path("Name").asText())));
                }
                rows.add(cells);
            }
            if (rows.isEmpty()) {
                context.out().println("No volumes.");
                return 0;
            }
            Table.print(context.out(), "", header, rows);
            return 0;
        }

        /** {@code targetVolumeSizes}' rows by volume name. */
        static Map<String, JsonNode> sizesByName(JsonNode answer) {
            Map<String, JsonNode> byName = new HashMap<>();
            for (JsonNode row : answer.path("volumes")) {
                byName.put(row.path("name").asText(), row);
            }
            return byName;
        }

        /** Each listing row with the size answer's {@code sizeBytes} and {@code links}, null where it has none. */
        static JsonNode withSizes(JsonNode answer, Map<String, JsonNode> sizes) {
            ArrayNode out = JsonNodeFactory.instance.arrayNode();
            for (JsonNode row : answer) {
                if (!(row instanceof ObjectNode object)) {
                    out.add(row);
                    continue;
                }
                ObjectNode copy = object.deepCopy();
                JsonNode measured = sizes.get(row.path("Name").asText());
                copy.set("sizeBytes", number(measured, "sizeBytes"));
                copy.set("links", number(measured, "links"));
                out.add(copy);
            }
            return out;
        }

        private static JsonNode number(JsonNode measured, String field) {
            return measured != null && measured.path(field).isNumber() ? measured.get(field) : NullNode.getInstance();
        }

        /** The SIZE cell: a size row's {@code sizeBytes} in docker's units, a dash when there is none. */
        static String humanSize(JsonNode measured) {
            if (measured == null || !measured.path("sizeBytes").isNumber()) {
                return "-";
            }
            return humanSize(measured.get("sizeBytes").asLong());
        }

        private static final String[] UNITS = {"B", "kB", "MB", "GB", "TB", "PB", "EB"};

        /**
         * docker's own rendering (go-units' {@code HumanSize}): decimal units, four significant digits,
         * no trailing zeros: {@code 48MB}, {@code 1.5GB}, {@code 1.235MB}, {@code 0B}.
         */
        static String humanSize(long bytes) {
            double size = bytes;
            int unit = 0;
            while (size >= 1000 && unit < UNITS.length - 1) {
                size /= 1000;
                unit++;
            }
            BigDecimal rounded = new BigDecimal(size).round(new MathContext(4, RoundingMode.HALF_EVEN));
            String number = rounded.signum() == 0 ? "0" : rounded.stripTrailingZeros().toPlainString();
            return number + UNITS[unit];
        }

        /** Why {@code --size} printed no sizes, in one line. */
        static String sizesUnavailable(CliFailure failure) {
            return switch (failure.status()) {
                case 403 -> "your roles may list volumes but not read their sizes (HTTP 403).";
                case 502 -> "the runner's answer was not docker's (HTTP 502 DOCKER_FAILED).";
                case 504 -> "the runner did not answer in time (HTTP 504; a runner older than 2026.1211.111608 "
                        + "never does).";
                case 404 -> "the service has no volume sizes for this target (HTTP 404; qits-system-service older "
                        + "than 2026.1211.114629?).";
                default -> SafeText.line(failure.getMessage());
            };
        }
    }

    @CommandLine.Command(name = "volume", mixinStandardHelpOptions = true,
            description = {"docker volume inspect of one of the runner's volumes (labelled, or mounted by a container it owns), secrets redacted. No size: docker system df walks every volume (qits targets docker volumes --size reads it).",
                    "GET /system/api/targets/{id}/docker/volumes/{name}. " + Doors.DOCKER},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets docker volume --target localhost qits-system-runner-work-ws-1-a1b2c3d4",
                    "", "- HTTP 404: no such target, or no such volume of its runner."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class VolumeCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetDockerCommand docker;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @CommandLine.Parameters(index = "0", paramLabel = "<name>", description = "The volume's name.")
        String name;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            String id = docker.targets.targetId(context, target);
            JsonNode answer = docker.targets.api(context).volume(id, containerName(name));
            TargetsCommand.Json.print(context.out(), answer);
            return 0;
        }
    }

    // --- disk use ---

    @CommandLine.Command(name = "df", mixinStandardHelpOptions = true,
            description = {"The target's disk use (docker system df): images, containers, local volumes and the build "
                    + "cache, each with its count, how many are in use, its size and what could be reclaimed.",
                    "GET /system/api/targets/{id}/docker/disk-usage. " + Doors.DOCKER},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets docker df --target localhost", "  qits targets docker df --target localhost -o json",
                    "",
                    "- The whole docker host's use, not only the runner's own resources: docker system df has no "
                            + "filter. Sizes are docker's own strings (2.1GB, 0B), printed as they come.",
                    "- docker system df walks every image, container and volume, so it can take a while: the "
                            + "service waits up to 135 s for the runner, and this command up to 150 s.",
                    "- HTTP 404: no such target. HTTP 409: the target is not connected. HTTP 502 DOCKER_FAILED: "
                            + "the runner's answer was not docker's. HTTP 504: the runner did not answer in time."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class DfCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetDockerCommand docker;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = docker.targets.json();
            String id = docker.targets.targetId(context, target);
            JsonNode answer = docker.targets.api(context).diskUsage(id);
            if (json) {
                TargetsCommand.Json.print(context.out(), answer);
                return 0;
            }
            List<List<String>> rows = new ArrayList<>();
            for (JsonNode row : answer.path("types")) {
                rows.add(List.of(cell(row, "Type", 30), cell(row, "TotalCount", 10), cell(row, "Active", 10),
                        cell(row, "Size", 20), cell(row, "Reclaimable", 30)));
            }
            if (rows.isEmpty()) {
                context.out().println("No disk use reported.");
                return 0;
            }
            Table.print(context.out(), "", List.of("TYPE", "TOTAL", "ACTIVE", "SIZE", "RECLAIMABLE"), rows);
            return 0;
        }
    }

    // --- garbage collection (qits-4262) ---

    /**
     * {@code qits targets docker gc}: the host cleanup doors. A group that, bare, refuses and asks for
     * a command, like {@code docker} above it. What a run may remove is the target's {@code hostCleanup}
     * (OWN or NODE; {@code qits targets update --host-cleanup}), applied by the runner and reported
     * back as {@code scope}.
     */
    @CommandLine.Command(name = "gc", mixinStandardHelpOptions = true,
            subcommands = {GcCommand.ImagesCommand.class, GcCommand.VolumesCommand.class,
                    GcCommand.BuildCacheCommand.class},
            description = {"Free a target's disk: remove its unused images, its unused volumes or prune its build "
                    + "cache, as far as the target's host cleanup scope allows (OWN: dangling images and build "
                    + "cache only; NODE: also unused, unpinned tagged images and anonymous unused volumes; "
                    + "`qits targets update --host-cleanup OWN|NODE`).",
                    "Every command is a DRY RUN unless given --no-dry-run: it reports what would go and removes "
                            + "nothing."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets docker gc images --target localhost",
                    "  qits targets docker gc images --target localhost --no-dry-run --min-age PT6H",
                    "  qits targets docker gc volumes --target localhost --no-dry-run",
                    "  qits targets docker gc build-cache --target localhost --keep-storage-bytes 10737418240",
                    "", "- " + Doors.DOCKER},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class GcCommand implements Runnable {

        @CommandLine.ParentCommand
        TargetDockerCommand docker;

        @CommandLine.Spec
        CommandLine.Model.CommandSpec spec;

        @Override
        public void run() {
            throw new CommandLine.ParameterException(spec.commandLine(), "Name a command: images, volumes or build-cache.");
        }

        private static final String GC_NOTES = "- HTTP 404: no such target. HTTP 409 TARGET_OFFLINE: the target is not "
                + "connected; HTTP 409 RUNNER_TOO_OLD: its runner predates host cleanup. HTTP 400: a bad option. "
                + "HTTP 502 DOCKER_FAILED: the runner failed. HTTP 504 DOCKER_TIMEOUT: no answer within 615 s; "
                + "this command waits up to 620 s.";

        /** The first line of every report: the scope the runner applied, and whether it removed anything. */
        private static void header(PrintStream out, JsonNode report) {
            boolean dry = report.path("dryRun").asBoolean(true);
            out.println("scope: " + cellOf(report, "scope") + "   dry run: " + (dry ? "yes" : "no")
                    + (dry ? " (nothing removed; --no-dry-run removes)" : ""));
        }

        private static String cellOf(JsonNode node, String field) {
            String value = text(node, field);
            return value.isEmpty() ? "-" : SafeText.line(value);
        }

        /** {@code reason -> count} rows of one action, counting each outcome by its {@code reason}. */
        private static void countByReason(List<List<String>> rows, String action, JsonNode outcomes,
                                          JsonNode counts) {
            Map<String, Long> byReason = new java.util.TreeMap<>();
            if (counts != null && counts.isObject()) {
                counts.fields().forEachRemaining(e -> byReason.put(e.getKey(), e.getValue().asLong()));
            } else {
                for (JsonNode outcome : outcomes) {
                    byReason.merge(text(outcome, "reason").isEmpty() ? "-" : text(outcome, "reason"), 1L, Long::sum);
                }
            }
            byReason.forEach((reason, count) -> rows.add(List.of(action, SafeText.line(reason), String.valueOf(count))));
        }

        private static void failures(PrintStream out, JsonNode failed, String idField) {
            if (!failed.isArray() || failed.isEmpty()) {
                return;
            }
            out.println();
            out.println("failed:");
            for (JsonNode failure : failed) {
                out.println("  " + SafeText.line(text(failure, idField)) + ": " + cellOf(failure, "error"));
            }
        }

        private static ObjectNode body(boolean dryRun) {
            ObjectNode body = JsonNodeFactory.instance.objectNode();
            body.put("dryRun", dryRun);
            return body;
        }

        /** An ISO-8601 duration the service would parse; a refusal here is exit 2 rather than a 400. */
        private static void putMinAge(ObjectNode body, String minAge) throws CliFailure {
            if (minAge == null) {
                return;
            }
            try {
                java.time.Duration.parse(minAge.strip());
            } catch (java.time.format.DateTimeParseException notADuration) {
                throw new CliFailure("--min-age must be an ISO-8601 duration such as PT6H or P1D, not '"
                        + minAge.strip() + "'.", CliFailure.USAGE);
            }
            body.put("minAge", minAge.strip());
        }

        private static void putBytes(ObjectNode body, String field, String option, Long value) throws CliFailure {
            if (value == null) {
                return;
            }
            if (value < 0) {
                throw new CliFailure(option + " must be at least 0.", CliFailure.USAGE);
            }
            body.put(field, value);
        }

        // --- images ---

        @CommandLine.Command(name = "images", mixinStandardHelpOptions = true,
                description = {"Remove a target's unused images within its host cleanup scope. OWN removes only "
                        + "dangling images; NODE also removes unused tagged images nothing pins. An image in use, "
                        + "younger than --min-age, or named by --keep or --keep-prefix is always kept.",
                        "A DRY RUN unless given --no-dry-run. "
                                + "POST /system/api/targets/{id}/docker/gc/images with {dryRun, minAge?, keep, "
                                + "keepPrefixes}. " + Doors.DOCKER},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  qits targets docker gc images --target localhost",
                        "  qits targets docker gc images --target localhost --min-age PT6H --keep-prefix "
                                + "registry.qits.wohlben.eu/qits/workspace:2026",
                        "  qits targets docker gc images --target localhost --no-dry-run -o json",
                        "", "- Kept reasons: IN_USE, PROTECTED, PINNED, TOO_YOUNG, OUT_OF_SCOPE. Removed: DANGLING, "
                                + "UNPINNED.",
                        "- The table counts by reason; -o json prints the report, every image included.", GC_NOTES},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
        public static class ImagesCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            GcCommand gc;

            @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                    description = "The target's name or id.")
            String target;

            @CommandLine.Option(names = "--dry-run", negatable = true,
                    description = "Report what would go and remove nothing (the default); --no-dry-run removes.")
            Boolean dryRun;

            @CommandLine.Option(names = "--min-age", paramLabel = "<duration>",
                    description = "An ISO-8601 duration (PT6H, P1D): an image younger than it is kept TOO_YOUNG. "
                            + "Left out, the runner's default.")
            String minAge;

            @CommandLine.Option(names = "--keep", paramLabel = "<ref>",
                    description = "An image reference to keep (PINNED). Repeatable.")
            List<String> keep = new ArrayList<>();

            @CommandLine.Option(names = "--keep-prefix", paramLabel = "<prefix>",
                    description = "A reference prefix whose images are kept (PINNED). Repeatable.")
            List<String> keepPrefixes = new ArrayList<>();

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                boolean json = gc.docker.targets.json();
                ObjectNode body = body(dryRun == null || dryRun);
                putMinAge(body, minAge);
                ArrayNode kept = body.putArray("keep");
                keep.forEach(kept::add);
                ArrayNode prefixes = body.putArray("keepPrefixes");
                keepPrefixes.forEach(prefixes::add);
                String id = gc.docker.targets.targetId(context, target);
                JsonNode report = gc.docker.targets.api(context).gcImages(id, body);
                if (json) {
                    TargetsCommand.Json.print(context.out(), report);
                    return 0;
                }
                PrintStream out = context.out();
                header(out, report);
                out.println("examined: " + report.path("examined").asLong());
                List<List<String>> rows = new ArrayList<>();
                countByReason(rows, "removed", report.path("removed"), null);
                countByReason(rows, "kept", report.path("kept"), null);
                countByReason(rows, "failed", report.path("failed"), null);
                if (!rows.isEmpty()) {
                    Table.print(out, "", List.of("ACTION", "REASON", "COUNT"), rows);
                }
                long size = 0;
                for (JsonNode image : report.path("removed")) {
                    size += image.path("sizeBytes").asLong();
                }
                boolean dry = report.path("dryRun").asBoolean(true);
                out.println(dry ? "would reclaim: " + Table.bytes(size)
                        : "reclaimed: " + Table.bytes(report.path("bytesReclaimed").asLong()));
                failures(out, report.path("failed"), "id");
                return 0;
            }
        }

        // --- volumes ---

        @CommandLine.Command(name = "volumes", mixinStandardHelpOptions = true,
                description = {"Remove a target's anonymous unused volumes, within its host cleanup scope: only "
                        + "NODE removes any. A named volume, a volume in use or one younger than --min-age is "
                        + "kept.",
                        "A DRY RUN unless given --no-dry-run. "
                                + "POST /system/api/targets/{id}/docker/gc/volumes with {dryRun, minAge?}. "
                                + Doors.DOCKER},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  qits targets docker gc volumes --target localhost",
                        "  qits targets docker gc volumes --target localhost --no-dry-run --min-age PT1H",
                        "", "- Kept reasons: IN_USE, NAMED, TOO_YOUNG, OUT_OF_SCOPE. Removed: ANONYMOUS_UNUSED.",
                        "- The table counts by reason; -o json prints the report, every volume included.", GC_NOTES},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
        public static class VolumesCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            GcCommand gc;

            @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                    description = "The target's name or id.")
            String target;

            @CommandLine.Option(names = "--dry-run", negatable = true,
                    description = "Report what would go and remove nothing (the default); --no-dry-run removes.")
            Boolean dryRun;

            @CommandLine.Option(names = "--min-age", paramLabel = "<duration>",
                    description = "An ISO-8601 duration (PT1H, P1D): a volume younger than it is kept TOO_YOUNG. "
                            + "Left out, the runner's default.")
            String minAge;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                boolean json = gc.docker.targets.json();
                ObjectNode body = body(dryRun == null || dryRun);
                putMinAge(body, minAge);
                String id = gc.docker.targets.targetId(context, target);
                JsonNode report = gc.docker.targets.api(context).gcVolumes(id, body);
                if (json) {
                    TargetsCommand.Json.print(context.out(), report);
                    return 0;
                }
                PrintStream out = context.out();
                header(out, report);
                out.println("examined: " + report.path("examined").asLong());
                List<List<String>> rows = new ArrayList<>();
                countByReason(rows, "removed", report.path("removed"), report.path("removedByReason"));
                countByReason(rows, "kept", report.path("kept"), report.path("keptByReason"));
                if (report.path("failed").isArray() && !report.path("failed").isEmpty()) {
                    rows.add(List.of("failed", "-", String.valueOf(report.path("failed").size())));
                }
                if (!rows.isEmpty()) {
                    Table.print(out, "", List.of("ACTION", "REASON", "COUNT"), rows);
                }
                failures(out, report.path("failed"), "name");
                return 0;
            }
        }

        // --- build cache ---

        @CommandLine.Command(name = "build-cache", mixinStandardHelpOptions = true,
                description = {"Prune a target's build cache, the host's and each builder's, down to what "
                        + "--keep-storage-bytes and --builder-keep-storage-bytes leave. It prunes on every host "
                        + "cleanup scope.",
                        "A DRY RUN unless given --no-dry-run. "
                                + "POST /system/api/targets/{id}/docker/gc/build-cache with {dryRun, "
                                + "keepStorageBytes?, builderKeepStorageBytes?}. " + Doors.DOCKER},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  qits targets docker gc build-cache --target localhost",
                        "  qits targets docker gc build-cache --target localhost --no-dry-run "
                                + "--keep-storage-bytes 10737418240",
                        "", "- Left out, each size is the runner's default. A dry run reports what it would "
                                + "prune down to in the detail and reclaims 0 bytes.", GC_NOTES},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
        public static class BuildCacheCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            GcCommand gc;

            @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                    description = "The target's name or id.")
            String target;

            @CommandLine.Option(names = "--dry-run", negatable = true,
                    description = "Report what would go and remove nothing (the default); --no-dry-run removes.")
            Boolean dryRun;

            @CommandLine.Option(names = "--keep-storage-bytes", paramLabel = "<bytes>",
                    description = "What the host's build cache is pruned down to, at least 0. Left out, the "
                            + "runner's default.")
            Long keepStorageBytes;

            @CommandLine.Option(names = "--builder-keep-storage-bytes", paramLabel = "<bytes>",
                    description = "What each builder's cache is pruned down to, at least 0. Left out, the "
                            + "runner's default.")
            Long builderKeepStorageBytes;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                boolean json = gc.docker.targets.json();
                ObjectNode body = body(dryRun == null || dryRun);
                putBytes(body, "keepStorageBytes", "--keep-storage-bytes", keepStorageBytes);
                putBytes(body, "builderKeepStorageBytes", "--builder-keep-storage-bytes", builderKeepStorageBytes);
                String id = gc.docker.targets.targetId(context, target);
                JsonNode report = gc.docker.targets.api(context).gcBuildCache(id, body);
                if (json) {
                    TargetsCommand.Json.print(context.out(), report);
                    return 0;
                }
                PrintStream out = context.out();
                header(out, report);
                List<List<String>> rows = new ArrayList<>();
                rows.add(buildRow("host", report.path("host")));
                for (JsonNode builder : report.path("builders")) {
                    rows.add(buildRow(cellOf(builder, "container"), builder));
                }
                Table.print(out, "", List.of("CACHE", "RECLAIMED", "DETAIL"), rows);
                return 0;
            }

            private static List<String> buildRow(String name, JsonNode row) {
                String error = text(row, "error");
                return List.of(name, Table.bytes(row.path("reclaimedBytes").asLong()),
                        error.isEmpty() ? cell(row, "detail", 100) : "failed: " + Table.cell(error, 100));
            }
        }
    }

    // --- audit ---

    @CommandLine.Command(name = "audit", mixinStandardHelpOptions = true,
            description = {"The target's docker audit rows, newest first: every call this group made against it, "
                    + "refusals and timeouts included.",
                    "GET /system/api/targets/{id}/docker/audit?limit=. " + Doors.DOCKER},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets docker audit --target localhost", "  qits targets docker audit --target "
                    + "localhost --limit 20",
                    "", "- --limit defaults to 100 and is capped at 500 by the service."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class AuditCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetDockerCommand docker;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @CommandLine.Option(names = "--limit", paramLabel = "<n>", description = "At most this many rows.")
        Integer limit;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = docker.targets.json();
            String id = docker.targets.targetId(context, target);
            JsonNode answer = docker.targets.api(context).targetAudit(id, limit);
            if (json) {
                TargetsCommand.Json.print(context.out(), answer);
                return 0;
            }
            List<List<String>> rows = new ArrayList<>();
            for (JsonNode row : answer) {
                rows.add(List.of(Table.time(text(row, "at")), cell(row, "actor", 30), cell(row, "operation", 20),
                        cell(row, "resource", 40), cell(row, "outcome", 14), cell(row, "detail", 80)));
            }
            if (rows.isEmpty()) {
                context.out().println("No audit rows.");
                return 0;
            }
            Table.print(context.out(), "", List.of("AT", "ACTOR", "OPERATION", "RESOURCE", "OUTCOME", "DETAIL"), rows);
            return 0;
        }
    }

    /** The container or volume name as given, trimmed; a usage error when it is blank. */
    private static String containerName(String given) throws CliFailure {
        String name = given == null ? "" : given.strip();
        if (name.isEmpty()) {
            throw new CliFailure("Name the container or volume.", CliFailure.USAGE);
        }
        return name;
    }
}
