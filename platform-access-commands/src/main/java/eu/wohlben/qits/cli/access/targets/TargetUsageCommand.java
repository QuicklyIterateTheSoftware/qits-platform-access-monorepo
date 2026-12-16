package eu.wohlben.qits.cli.access.targets;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits targets usage} (qits-3963): every node's live use, qits-system-service's {@code
 * getTargetsUsage}, the same figures the landing app's nodes panel shows: CPU, memory with the
 * release memory, storage, online state and leases.
 */
@CommandLine.Command(name = "usage", mixinStandardHelpOptions = true,
        description = {"Every target's live use, one row per node: whether its runner is online, CPU busy "
                + "(the share of all its cores, and how many), memory used of total, release memory leased of "
                + "offered, storage used of total (the disk docker keeps its data on), its running and queued "
                + "leases, and when its runner sent the figures. Each runner sends them every 5 seconds; an "
                + "offline target shows its last.",
                "Running leases are its granted, running and ending ones, its standing release preparer left "
                        + "out. Queued leases are the ones that can only run there. A line under the table counts "
                        + "the queued leases any target may take.",
                "GET /system/api/targets/usage. " + Doors.READ},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits targets usage",
                "  qits targets usage -o json",
                "",
                "- A dash is a figure the runner could not read or has not sent since qits-system started.",
                "- -o json prints the service's answer as it is, in bytes and MB."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
@TuiCommand(effect = Effect.READ)
public class TargetUsageCommand extends PlatformCommand {

    static final List<String> HEADERS = List.of("NAME", "ONLINE", "CPU", "MEMORY", "RELEASE MEMORY", "STORAGE",
            "LEASES", "SAMPLED");

    @CommandLine.ParentCommand
    TargetsCommand targets;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = targets.json();
        JsonNode answer = targets.api(context).usage();
        if (json) {
            TargetsCommand.Json.print(context.out(), answer);
            return 0;
        }
        List<List<String>> rows = rows(answer.path("targets"));
        if (rows.isEmpty()) {
            context.out().println("No targets.");
            return 0;
        }
        Table.print(context.out(), "", HEADERS, rows);
        int unplaced = answer.path("unplacedQueued").asInt(0);
        if (unplaced > 0) {
            context.out().println();
            context.out().println(unplaced == 1
                    ? "1 queued lease may run on any target."
                    : unplaced + " queued leases may run on any target.");
        }
        return 0;
    }

    /** One row per target, in the order qits-system lists them (by name). */
    static List<List<String>> rows(JsonNode targets) {
        List<List<String>> rows = new ArrayList<>();
        for (JsonNode target : targets) {
            rows.add(List.of(
                    Table.cell(text(target, "name"), 30),
                    online(target),
                    cpu(target.path("cpu")),
                    usedOfTotal(target.path("memory")),
                    TargetsCommand.releaseMemory(target),
                    usedOfTotal(target.path("storage")),
                    leases(target.path("leases")),
                    Table.time(SafeText.line(text(target, "sampledAt")))));
        }
        return rows;
    }

    /** {@code yes}, {@code upgrading} or {@code no}, as {@code qits targets list}'s CONNECTED. */
    static String online(JsonNode target) {
        return TargetsCommand.connection(target);
    }

    /** {@code 42.5% of 16 cores}; the share alone, or the cores alone, when only one is known. */
    static String cpu(JsonNode cpu) {
        JsonNode busy = cpu.path("busyPercent");
        JsonNode cores = cpu.path("cores");
        String share = busy.isNumber() ? String.format(Locale.ROOT, "%.1f%%", busy.asDouble()) : null;
        String count = cores.isNumber() ? cores.asInt() + (cores.asInt() == 1 ? " core" : " cores") : null;
        if (share == null && count == null) {
            return "-";
        }
        if (share == null) {
            return count;
        }
        return count == null ? share : share + " of " + count;
    }

    /** {@code 12.0 GiB/32.0 GiB (38%)}; a dash when either is unknown. */
    static String usedOfTotal(JsonNode figures) {
        JsonNode used = figures.path("usedBytes");
        JsonNode total = figures.path("totalBytes");
        if (!used.isNumber() || !total.isNumber() || total.asLong() <= 0) {
            return "-";
        }
        long percent = Math.round(100.0 * used.asLong() / total.asLong());
        return Table.bytes(used.asLong()) + "/" + Table.bytes(total.asLong()) + " (" + percent + "%)";
    }

    /** {@code 1 running, 2 queued}. */
    static String leases(JsonNode leases) {
        return leases.path("running").asInt(0) + " running, " + leases.path("queued").asInt(0) + " queued";
    }
}
