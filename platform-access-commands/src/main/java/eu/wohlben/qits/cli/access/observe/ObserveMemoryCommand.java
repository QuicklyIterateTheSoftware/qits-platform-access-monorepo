package eu.wohlben.qits.cli.access.observe;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.maintenance.MaintenanceApi;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.PrintStream;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

import static eu.wohlben.qits.cli.access.observe.ObserveTelemetryCommands.add;
import static eu.wohlben.qits.cli.access.observe.ObserveTelemetryCommands.cell;
import static eu.wohlben.qits.cli.access.observe.ObserveTelemetryCommands.printJson;
import static eu.wohlben.qits.cli.access.observe.ObserveTelemetryCommands.text;

/**
 * {@code qits observe memory} (ticket qits-3830): per service, the container memory limit in force,
 * the peak anon memory over the last days and its share of the limit (qits-4289: the cgroup peak,
 * which includes the page cache, is a column of its own), and the OOM kills and limit hits, out of
 * qits-observability's daily memory table, which outlives the telemetry buffer and a restart of the
 * service. Reads {@code GET /observability/api/memory}.
 */
@TuiCommand(interaction = Interaction.PLAIN, effect = Effect.READ)
@CommandLine.Command(name = "memory", mixinStandardHelpOptions = true,
        description = {"Container memory per service, from the daily memory table qits-observability keeps for "
                + "35 days: the limit in force, the peak anon memory over the last --days days "
                + "(container.memory.anon, the process's own memory) and how much of the limit that is, the cgroup peak "
                + "(container.memory.peak, which includes the page cache) and its day, the OOM kills and how often "
                + "the limit was hit (memory.events max, which counts page cache reclaim too). Days kept before the "
                + "table recorded anon memory show it as unknown. Every service container is read, Java and Go "
                + "alike.",
                "With --service, also that service's deployed versions (peak anon, cgroup peak, limit, kills and hits "
                        + "each) and its days. Reads GET /observability/api/memory; -o json prints the service's "
                        + "answer."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits observe memory",
                "  qits observe memory --days 3",
                "  qits observe memory --service qits-workspaces-goservice",
                "  qits observe memory --service qits-workspaces-goservice -o json",
                "  qits observe memory --limits",
                "  qits observe memory --limits --repository qits-artifacts-goservice",
                "  qits observe memory --limits --service qits-containers -o json"},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE,
                "1:The platform refused (the message names the status), or cannot be reached.",
                "2:Used wrongly (for example --days outside 1 to 35, or --repository without --limits), not "
                        + "signed in, or the session ended."})
public class ObserveMemoryCommand extends ObserveTelemetryCommands.TelemetryRead {

    static final int MAX_DAYS = 35;

    @CommandLine.Option(names = "--days", paramLabel = "<n>", defaultValue = "10",
            description = "How many UTC days back, today included: 1 to 35. Default: 10.")
    int days;

    @CommandLine.Option(names = "--service", paramLabel = "<name>",
            description = "Only this service (its service.name, such as qits-workspaces-goservice), with its versions and days.")
    String service;

    @CommandLine.Option(names = "--limits",
            description = "Instead of the daily table, qits-maintenance's memory-limit decision per deployed "
                    + "application (qits-3831): the declared limit, the ten-day working-set peak the rule judges, "
                    + "the headroom, and the decision (raise, lower, keep, held) with its reason. The rule's window "
                    + "is always ten days, so --days does not apply. --service narrows it to one application. "
                    + "Reads GET /maintenance/api/memory-limits.")
    boolean limits;

    @CommandLine.Option(names = "--repository", paramLabel = "<name>",
            description = "With --limits, only the applications this repository deploys, such as "
                    + "qits-artifacts-goservice.")
    String repository;

    @CommandLine.Option(names = "--maintenance-url", paramLabel = "<url>",
            description = "With --limits, the maintenance service's base URL, without /maintenance. Default: "
                    + "QITS_MAINTENANCE_URL, else the session's idp address with `idp` swapped for `maintenance`.")
    String maintenanceUrl;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = json();
        if (limits) {
            return limits(context, json);
        }
        if (repository != null) {
            throw new CliFailure("--repository narrows --limits; give --limits too, or --service for the daily "
                    + "table.", CliFailure.USAGE);
        }
        if (days < 1 || days > MAX_DAYS) {
            throw new CliFailure("--days must be 1 to " + MAX_DAYS + ", not " + days + ".", CliFailure.USAGE);
        }
        List<String> query = new ArrayList<>();
        add(query, "days", days);
        add(query, "service", service);
        JsonNode answer = memory(context, query);
        if (json) {
            printJson(context.out(), answer);
            return 0;
        }
        print(context.out(), answer, service != null && !service.isBlank());
        return 0;
    }

    /** {@code --limits} (qits-3831): the memory-limit decisions, out of qits-maintenance. */
    private int limits(CliContext context, boolean json) throws CliFailure, InterruptedException {
        CommandLine.ParseResult parsed = spec == null ? null : spec.commandLine().getParseResult();
        if (parsed != null && parsed.hasMatchedOption("--days")) {
            throw new CliFailure("--days does not apply to --limits: the memory-limit rule always judges ten days.",
                    CliFailure.USAGE);
        }
        MaintenanceApi maintenance = new MaintenanceApi(new PlatformClient(context.credential()),
                PlatformUrls.maintenance(maintenanceUrl, context.env(), context.idpUrl()));
        JsonNode answer = ObserveMemoryLimits.only(maintenance.memoryLimits(repository), service);
        if (json) {
            printJson(context.out(), answer);
        } else {
            ObserveMemoryLimits.print(context.out(), answer);
        }
        return 0;
    }

    static void print(PrintStream out, JsonNode answer, boolean detail) {
        String window = text(answer, "from") + " to " + text(answer, "until") + " (UTC)";
        List<List<String>> rows = new ArrayList<>();
        boolean unknown = false;
        for (JsonNode s : answer.path("services")) {
            unknown |= anonUnknown(s);
            rows.add(List.of(cell(text(s, "service"), 60), size(s, "limitBytes"), anon(s), share(s),
                    size(s, "peakBytes"), text(s, "peakDay"), count(s, "oomKills"), count(s, "limitHits"),
                    String.valueOf(s.path("versions").size())));
        }
        if (rows.isEmpty()) {
            out.println("No container memory kept for " + window + ".");
            return;
        }
        out.println("Container memory " + window + ":");
        Table.print(out, "", List.of("SERVICE", "LIMIT", "PEAK ANON", "OF LIMIT", CGROUP_PEAK, "CGROUP PEAK DAY",
                "OOM KILLS", LIMIT_HITS, "VERSIONS"), rows);
        if (detail) {
            for (JsonNode s : answer.path("services")) {
                List<List<String>> versions = new ArrayList<>();
                for (JsonNode v : s.path("versions")) {
                    unknown |= anonUnknown(v);
                    versions.add(List.of(cell(text(v, "version"), 60), size(v, "limitBytes"), anon(v), share(v),
                            size(v, "peakBytes"), count(v, "oomKills"), count(v, "limitHits"),
                            text(v, "firstDay") + " to " + text(v, "lastDay")));
                }
                out.println("versions of " + cell(text(s, "service"), 60) + ":");
                Table.print(out, "  ", List.of("VERSION", "LIMIT", "PEAK ANON", "OF LIMIT", CGROUP_PEAK,
                        "OOM KILLS", LIMIT_HITS, "DAYS"), versions);
                List<List<String>> daily = new ArrayList<>();
                for (JsonNode d : s.path("daily")) {
                    unknown |= anonUnknown(d);
                    daily.add(List.of(text(d, "day"), size(d, "limitBytes"), anon(d), share(d),
                            size(d, "peakBytes"), count(d, "oomKills"), count(d, "limitHits")));
                }
                out.println("days:");
                Table.print(out, "  ", List.of("DAY", "LIMIT", "PEAK ANON", "OF LIMIT", CGROUP_PEAK, "OOM KILLS",
                        LIMIT_HITS), daily);
            }
        }
        out.println("PEAK ANON is the process's own memory (container.memory.anon); OF LIMIT is judged on it. "
                + "The cgroup peak and the limit hits include the page cache the kernel reclaims at the limit.");
        if (unknown) {
            out.println("unknown: no anon memory was kept for those days (the table keeps it since 2026-12-20).");
        }
    }

    /** The cgroup peak's column: memory.peak counts the page cache, which grows until the limit stops it. */
    static final String CGROUP_PEAK = "CGROUP PEAK (INCL. PAGE CACHE)";

    /** memory.events max counts every cache reclaim at the limit too, not only memory pressure. */
    static final String LIMIT_HITS = "LIMIT HITS (INCL. CACHE RECLAIM)";

    /** A byte count for a person; "none" for a limit that is not set. */
    private static String size(JsonNode node, String field) {
        JsonNode value = node.get(field);
        if (value == null || value.isNull() || !value.canConvertToLong()) {
            return "limitBytes".equals(field) ? "none" : "-";
        }
        return Table.bytes(value.asLong());
    }

    /** The peak anon memory; "unknown" when none was kept, which is never zero. */
    private static String anon(JsonNode node) {
        return anonUnknown(node) ? "unknown" : Table.bytes(node.get("workingSetPeakBytes").asLong());
    }

    private static boolean anonUnknown(JsonNode node) {
        JsonNode anon = node.get("workingSetPeakBytes");
        return anon == null || anon.isNull() || !anon.canConvertToLong();
    }

    /**
     * The peak anon memory as a share of the limit, when both are known: the cgroup peak would read
     * ~100% for any service that does file I/O (qits-4289). "unknown" when a limit is set but no anon
     * memory was kept.
     */
    private static String share(JsonNode node) {
        JsonNode limit = node.get("limitBytes");
        if (limit == null || !limit.canConvertToLong() || limit.asLong() <= 0) {
            return "-";
        }
        if (anonUnknown(node)) {
            return "unknown";
        }
        return String.format(Locale.ROOT, "%.0f%%", 100.0 * node.get("workingSetPeakBytes").asLong() / limit.asLong());
    }

    private static String count(JsonNode node, String field) {
        return String.valueOf(node.path(field).asLong());
    }
}
