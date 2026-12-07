package eu.wohlben.qits.cli.access.dns;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.PrintStream;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

/**
 * {@code qits dns} (qits-3268, epic qits-3256): qits-dns, the service that owns every platform DNS
 * record. {@code records} and {@code shadow} read what it serves and what it would change; {@code
 * targets set|delete} is the break-glass override of a private name's target. Every value the
 * service answers comes from deployments, so it goes through {@link SafeText} before it is printed.
 */
@CommandLine.Command(name = "dns", mixinStandardHelpOptions = true,
        subcommands = {DnsCommand.RecordsCommand.class, DnsCommand.ShadowCommand.class,
                DnsCommand.TargetsCommand.class},
        description = {"The platform's DNS records in qits-dns: every name with what it answers in the public "
                + "zone and in its two views, the shadow report of what it would change and where it differs "
                + "from the edges, and the override of where a private name points."},
        footerHeading = "%nNotes:%n",
        footer = {"- The views: overlay (port 53) answers containers on qits-private; tunnel (port 5300) answers "
                + "WireGuard peers through 100.96.0.1. A private name's target is edge (the private edge's address) "
                + "or service (the service's own address).",
                "- Reading takes qits:agent, qits:admin or qits:system. Overrides take qits:admin or qits:system.",
                "- qits-dns is a private app: on a workstation it answers through `qits network-access up`.",
                "- --output and --dns-url may come before or after the command."})
public class DnsCommand implements Runnable {

    @CommandLine.Option(names = "--dns-url", paramLabel = "<url>", scope = CommandLine.ScopeType.INHERIT,
            description = "The dns service's base URL, without /dns. Default: QITS_DNS_URL, else the session's idp "
                    + "address with `idp` swapped for `dns`.")
    String dnsUrl;

    @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json", scope = CommandLine.ScopeType.INHERIT,
            description = "table (the default): for people. json: the service's answer, pretty-printed.")
    String output;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    DnsApi api(CliContext context) throws CliFailure, InterruptedException {
        return new DnsApi(new PlatformClient(context.credential()),
                PlatformUrls.dns(dnsUrl, context.env(), context.idpUrl()));
    }

    boolean json() throws CliFailure {
        if (output == null || output.isBlank() || output.equalsIgnoreCase("table")) {
            return false;
        }
        if (output.equalsIgnoreCase("json")) {
            return true;
        }
        throw new CliFailure("--output is table or json, not '" + output + "'.", CliFailure.USAGE);
    }

    /** The answer, indented, with every control character written as an escape. */
    static void printJson(PrintStream out, JsonNode node) throws CliFailure {
        try {
            out.println(SafeText.JSON.writerWithDefaultPrettyPrinter().writeValueAsString(node));
        } catch (JsonProcessingException impossible) {
            throw new CliFailure("cannot print the answer as JSON", CliFailure.FAILED);
        }
    }

    static String text(JsonNode node, String field) {
        JsonNode value = node.get(field);
        return value == null || value.isNull() || value.isMissingNode() ? "" : SafeText.line(value.asText());
    }

    static String required(String value, String message) throws CliFailure {
        if (value == null || value.isBlank()) {
            throw new CliFailure(message, CliFailure.USAGE);
        }
        return value.strip();
    }

    /** The records: one line per name, with its three answers. */
    static void printRecords(PrintStream out, Iterable<JsonNode> records) {
        List<List<String>> rows = new ArrayList<>();
        for (JsonNode r : records) {
            JsonNode answers = r.path("answers");
            rows.add(List.of(Table.cell(text(r, "name"), 48), Table.cell(text(r, "exposure"), 8),
                    Table.cell(text(r, "environment"), 12), Table.cell(text(r, "application"), 32),
                    Table.cell(text(r, "target"), 8), Table.cell(text(r, "source"), 10),
                    Table.cell(text(answers, "zone"), 40), Table.cell(text(answers, "tunnel"), 40),
                    Table.cell(text(answers, "overlay"), 40)));
        }
        Table.print(out, "", List.of("NAME", "EXPOSURE", "ENV", "APPLICATION", "TARGET", "SOURCE", "ZONE", "TUNNEL",
                "OVERLAY"), rows);
    }

    /** What the shadow report counts: every difference, and those without {@code expected}. */
    record Counts(int zone, int zoneUnexpected, int answers, int answersUnexpected) {

        static Counts of(JsonNode shadow) {
            int zone = 0;
            int zoneUnexpected = 0;
            for (String action : List.of("create", "set", "delete")) {
                for (JsonNode change : shadow.path("zone").path(action)) {
                    zone++;
                    if (!expected(change)) {
                        zoneUnexpected++;
                    }
                }
            }
            int answers = 0;
            int answersUnexpected = 0;
            for (JsonNode mismatch : shadow.path("answers")) {
                answers++;
                if (!expected(mismatch)) {
                    answersUnexpected++;
                }
            }
            return new Counts(zone, zoneUnexpected, answers, answersUnexpected);
        }

        int unexpected() {
            return zoneUnexpected + answersUnexpected;
        }

        /** {@code zone: 3 changes (1 expected); answers: 0 differences. 2 not expected.} */
        String line() {
            return "zone: " + count(zone, "change", "changes") + " (" + (zone - zoneUnexpected) + " expected); "
                    + "answers: " + count(answers, "difference", "differences") + " ("
                    + (answers - answersUnexpected) + " expected). "
                    + (unexpected() == 0 ? "Nothing that is not expected." : unexpected() + " not expected.");
        }

        private static String count(int n, String one, String many) {
            return n + " " + (n == 1 ? one : many);
        }
    }

    static boolean expected(JsonNode entry) {
        JsonNode why = entry.get("expected");
        return why != null && !why.isNull() && !why.asText().isBlank();
    }

    /** The shadow report: mode and times, the zone changes, the answer differences, and the summary line. */
    static void printShadow(PrintStream out, JsonNode shadow) {
        out.println("zone mode     " + text(shadow, "zoneMode"));
        out.println("zone pass     " + Table.time(text(shadow, "at")));
        out.println("answers read  " + Table.time(text(shadow, "answersAt")));
        List<List<String>> zone = new ArrayList<>();
        for (String action : List.of("create", "set", "delete")) {
            for (JsonNode change : shadow.path("zone").path(action)) {
                List<String> values = new ArrayList<>();
                change.path("values").forEach(v -> values.add(v.asText()));
                zone.add(List.of(action, Table.cell(text(change, "name"), 48), Table.cell(text(change, "type"), 6),
                        Table.cell(String.join(",", values), 40), Table.cell(text(change, "exposure"), 8),
                        Table.cell(text(change, "expected"), 60)));
            }
        }
        out.println();
        if (zone.isEmpty()) {
            out.println("No zone change.");
        } else {
            Table.print(out, "", List.of("ZONE", "NAME", "TYPE", "VALUES", "EXPOSURE", "EXPECTED"), zone);
        }
        List<List<String>> answers = new ArrayList<>();
        for (JsonNode mismatch : shadow.path("answers")) {
            answers.add(List.of(Table.cell(text(mismatch, "name"), 48), Table.cell(text(mismatch, "view"), 8),
                    Table.cell(text(mismatch, "dns"), 40), Table.cell(text(mismatch, "edge"), 40),
                    Table.cell(text(mismatch, "expected"), 60)));
        }
        out.println();
        if (answers.isEmpty()) {
            out.println("No answer differs from the edges'.");
        } else {
            Table.print(out, "", List.of("NAME", "VIEW", "DNS", "EDGE", "EXPECTED"), answers);
        }
        out.println();
        out.println(Counts.of(shadow).line());
    }

    @CommandLine.Command(name = "records", mixinStandardHelpOptions = true,
            description = {"List every name qits-dns knows, sorted by name: its exposure, environment and "
                    + "application, its target (edge or service) and where that came from (platform, deployment or "
                    + "override), and what it answers in the public zone, the tunnel view and the overlay view.",
                    "Sends GET /dns/api/records."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits dns records",
                    "  qits dns records --application qits-ci",
                    "  qits dns records -o json",
                    "",
                    "- An answer is \"A <address>[,...]\", \"CNAME <name>\", or an rcode (SERVFAIL until the service "
                            + "has read its events once). A zone answer of - means nothing is written for the name.",
                    "- HTTP 503: the service has not read its projection yet; try again shortly."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(effect = Effect.READ)
    public static class RecordsCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        DnsCommand parent;

        @CommandLine.Option(names = "--application", paramLabel = "<application>",
                description = "Only the names of this application, as its deployments.yml names it. The service "
                        + "answers every name; the filter is applied here, and not to the json form.")
        String application;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = parent.json();
            JsonNode records = parent.api(context).records();
            if (json) {
                printJson(context.out(), records);
                return 0;
            }
            List<JsonNode> shown = new ArrayList<>();
            String wanted = application == null || application.isBlank() ? null : application.strip();
            for (JsonNode r : records) {
                if (wanted == null || wanted.equals(r.path("application").asText(null))) {
                    shown.add(r);
                }
            }
            if (shown.isEmpty()) {
                context.out().println(wanted == null ? "No names." : "No names of " + SafeText.line(wanted) + ".");
                return 0;
            }
            printRecords(context.out(), shown);
            return 0;
        }
    }

    @CommandLine.Command(name = "shadow", mixinStandardHelpOptions = true,
            description = {"Show the shadow report: what the last zone pass wrote (write mode) or would write "
                    + "(shadow mode), and every name whose answer differs from the edges' (the overlay view against "
                    + "qits-edge-overlay, the tunnel view against qits-edge-private). An entry with EXPECTED is a "
                    + "known, accepted difference. The last line counts the differences and those not expected.",
                    "The zone-writer cutover waits for a report with nothing that is not expected.",
                    "Sends GET /dns/api/shadow."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits dns shadow",
                    "  qits dns shadow --check && echo ready for write mode",
                    "  qits dns shadow -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:Done; with --check, every difference is expected.",
                    HelpText.REFUSED, HelpText.USAGE,
                    "3:With --check: at least one difference is not expected. The report is printed as without it."})
    @TuiCommand(effect = Effect.READ)
    public static class ShadowCommand extends PlatformCommand {

        static final int UNEXPECTED = 3;

        @CommandLine.ParentCommand
        DnsCommand parent;

        @CommandLine.Option(names = "--check",
                description = "Exit with 3 when a difference is not expected, for a script or a gate.")
        boolean check;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = parent.json();
            JsonNode shadow = parent.api(context).shadow();
            if (json) {
                printJson(context.out(), shadow);
            } else {
                printShadow(context.out(), shadow);
            }
            return check && Counts.of(shadow).unexpected() > 0 ? UNEXPECTED : 0;
        }
    }

    @CommandLine.Command(name = "targets", mixinStandardHelpOptions = true,
            subcommands = {SetTargetCommand.class, DeleteTargetCommand.class},
            description = {"Override where an application's private names point, beating the target its "
                    + "deployment declares (ingress: direct is service, else edge). Break-glass and pilots: the "
                    + "override is stored in qits-dns and changes the answers within 5 seconds."})
    public static class TargetsCommand implements Runnable {

        @CommandLine.Spec
        CommandLine.Model.CommandSpec spec;

        @Override
        public void run() {
            throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
        }
    }

    @CommandLine.Command(name = "set", mixinStandardHelpOptions = true,
            description = {"Set the target of one application's private names: edge (the private edge's address) or "
                    + "service (the service's own address). Without --environment it holds in every environment.",
                    "Sends PUT /dns/api/targets/{application} with {environment?, target, reason} (HTTP 204)."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits dns targets set qits-ci --target service --reason \"the private edge is down\"",
                    "  qits dns targets set qits-ci --target edge --environment dev --reason \"pilot over\"",
                    "",
                    "- HTTP 400: not an application name, a target other than edge or service, or no reason.",
                    "- `qits dns records --application <name>` shows the new answers, SOURCE override."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class SetTargetCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetsCommand targets;

        @CommandLine.Parameters(index = "0", paramLabel = "<application>",
                description = "The application, as its deployments.yml names it (qits-ci).")
        String application;

        @CommandLine.Option(names = "--target", paramLabel = "edge|service", required = true,
                description = "edge: the private edge's address. service: the service's own address.")
        String target;

        @CommandLine.Option(names = "--environment", paramLabel = "<env>",
                description = "The environment the override holds in. Default: every environment.")
        String environment;

        @CommandLine.Option(names = "--reason", paramLabel = "<text>", required = true,
                description = "Why, stored with the override.")
        String reason;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            DnsCommand parent = (DnsCommand) targets.spec.parent().userObject();
            String app = required(application, "Name the application: qits dns targets set <application>.");
            String to = required(target, "Name the target: --target edge|service.").toLowerCase(Locale.ROOT);
            if (!to.equals("edge") && !to.equals("service")) {
                throw new CliFailure("--target is edge or service, not '" + SafeText.line(target) + "'.",
                        CliFailure.USAGE);
            }
            String why = required(reason, "Say why: --reason <text>.");
            String env = environment == null || environment.isBlank() ? null : environment.strip();
            parent.api(context).setTarget(app, env, to, why);
            context.out().println("The private names of " + SafeText.line(app)
                    + (env == null ? "" : " in " + SafeText.line(env)) + " now point at " + to + ".");
            return 0;
        }
    }

    @CommandLine.Command(name = "delete", mixinStandardHelpOptions = true,
            description = {"Delete an override: the application's deployment decides its target again. Without "
                    + "--environment it deletes the every-environment override, not one set for a single environment.",
                    "Sends DELETE /dns/api/targets/{application}[?environment=<env>] (HTTP 204, also when there "
                            + "was none)."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits dns targets delete qits-ci",
                    "  qits dns targets delete qits-ci --environment dev"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class DeleteTargetCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetsCommand targets;

        @CommandLine.Parameters(index = "0", paramLabel = "<application>",
                description = "The application, as its deployments.yml names it (qits-ci).")
        String application;

        @CommandLine.Option(names = "--environment", paramLabel = "<env>",
                description = "The environment of the override. Default: the every-environment override.")
        String environment;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            DnsCommand parent = (DnsCommand) targets.spec.parent().userObject();
            String app = required(application, "Name the application: qits dns targets delete <application>.");
            String env = environment == null || environment.isBlank() ? null : environment.strip();
            parent.api(context).clearTarget(app, env);
            context.out().println("No override for " + SafeText.line(app)
                    + (env == null ? "" : " in " + SafeText.line(env))
                    + " any more: its deployment decides its target.");
            return 0;
        }
    }
}
