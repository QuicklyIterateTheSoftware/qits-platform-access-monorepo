package eu.wohlben.qits.cli.access.networkaccess;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.ArrayNode;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.util.ArrayList;
import java.util.List;

/**
 * The reads of {@code qits network-access} (qits-3091): what the network-access page shows, so every
 * call that page makes has a command. Unlike up, down and status they touch nothing on this machine,
 * so they run in every home and the MCP service serves them ({@link Interaction#PLAIN} overrides the
 * group's LOCAL). Names, labels and the config text come from people, so they go through
 * {@link SafeText}. {@code delete-edge} (qits-3259) is the one write here, and touches nothing on this
 * machine either.
 */
final class NetworkAccessReads {

    private NetworkAccessReads() {
    }

    /** What every read takes besides the group's address: the output form. */
    abstract static class Read extends PlatformCommand {

        @CommandLine.ParentCommand
        NetworkAccessCommand parent;

        @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json",
                description = "table (the default): aligned columns. json: the service's answer, pretty-printed.")
        String output;

        abstract void print(CliContext context, NetworkAccessApi api, boolean json)
                throws CliFailure, InterruptedException;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            print(context, parent.api(context), json(output));
            return 0;
        }
    }

    /** The answer, indented, with every control character written as an escape. */
    private static void printJson(CliContext context, JsonNode node) throws CliFailure {
        try {
            context.out().println(SafeText.JSON.writerWithDefaultPrettyPrinter().writeValueAsString(node));
        } catch (JsonProcessingException impossible) {
            throw new CliFailure("cannot print the answer as JSON", CliFailure.FAILED);
        }
    }

    private static String text(JsonNode node, String field) {
        JsonNode value = node.get(field);
        return value == null || value.isNull() ? "" : SafeText.line(value.asText());
    }

    @CommandLine.Command(name = "peers", mixinStandardHelpOptions = true,
            description = {"List the network's peers you may see in three lists, by who keeps each one's config "
                    + "current: platform managed (joined nodes, kept by their runner), qits clients (kept by "
                    + "the qits CLI on that machine or the qits app) and managed by hand (a config a person downloaded). Each row "
                    + "says whether the peer's config is current; only a peer managed by hand asks a person to "
                    + "download it again.",
                    "-o json prints the same three lists as {platform, cli, manual}.",
                    "Sends GET /network-access/api/peers."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits network-access peers", "  qits network-access peers -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(interaction = Interaction.PLAIN, effect = Effect.READ)
    public static class PeersCommand extends Read {

        /** The three lists, in the order they print: management, JSON key, heading. */
        static final List<List<String>> LISTS = List.of(
                List.of("PLATFORM", "platform", "Platform managed (nodes; their runner keeps the config current)"),
                List.of("CLI", "cli", "qits clients (the qits CLI or the qits app keeps the config current)"),
                List.of("MANUAL", "manual", "Managed by hand (download the config again when it is not current)"));

        @Override
        void print(CliContext context, NetworkAccessApi api, boolean json) throws CliFailure, InterruptedException {
            JsonNode answer = api.peers();
            if (json) {
                ObjectNode lists = SafeText.JSON.createObjectNode();
                for (List<String> list : LISTS) {
                    ArrayNode peers = lists.putArray(list.get(1));
                    answer.forEach(p -> {
                        if (list.get(0).equals(NetworkAccessCommand.management(p))) {
                            peers.add(p);
                        }
                    });
                }
                printJson(context, lists);
                return;
            }
            boolean first = true;
            for (List<String> list : LISTS) {
                List<List<String>> rows = new ArrayList<>();
                for (JsonNode p : answer) {
                    if (list.get(0).equals(NetworkAccessCommand.management(p))) {
                        rows.add(List.of(Table.cell(text(p, "name"), 40), Table.cell(text(p, "tunnelIp"), 20),
                                Table.cell(text(p, "ownerUserId"), 40), Table.cell(text(p, "status"), 10),
                                config(p, list.get(0)), Table.cell(text(p, "id"), 40)));
                    }
                }
                if (!first) {
                    context.out().println();
                }
                first = false;
                context.out().println(list.get(2));
                if (rows.isEmpty()) {
                    context.out().println("  none");
                } else {
                    Table.print(context.out(), "", List.of("NAME", "TUNNEL IP", "OWNER", "STATUS", "CONFIG", "ID"),
                            rows);
                }
            }
        }

        /**
         * Whether the peer's config is current, and who acts when it is not: only a peer managed by
         * hand asks a person to download it again. A revoked peer needs nothing.
         */
        static String config(JsonNode peer, String management) {
            if (!"ACTIVE".equals(peer.path("status").asText("ACTIVE"))) {
                return "-";
            }
            if (!peer.has("configCurrent") || peer.path("configCurrent").asBoolean(true)) {
                return "current";
            }
            return switch (management) {
                case "PLATFORM" -> "not current: its runner updates it";
                case "CLI" -> "not current: the qits client on that machine updates it (the CLI at its next up or status)";
                default -> "not current: download it again";
            };
        }
    }

    @CommandLine.Command(name = "nodes", mixinStandardHelpOptions = true,
            description = {"List the execution targets joined to the private network: name, tunnel address, when "
                    + "each last joined, and its target id.",
                    "Sends GET /network-access/api/nodes."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits network-access nodes", "  qits network-access nodes -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(interaction = Interaction.PLAIN, effect = Effect.READ)
    public static class NodesCommand extends Read {

        @Override
        void print(CliContext context, NetworkAccessApi api, boolean json) throws CliFailure, InterruptedException {
            JsonNode answer = api.nodes();
            if (json) {
                printJson(context, answer);
                return;
            }
            List<List<String>> rows = new ArrayList<>();
            for (JsonNode n : answer) {
                rows.add(List.of(Table.cell(text(n, "name"), 40), Table.cell(text(n.path("peer"), "tunnelIp"), 20),
                        Table.time(text(n, "lastJoinedAt")), Table.cell(text(n, "targetId"), 40)));
            }
            if (rows.isEmpty()) {
                context.out().println("No nodes have joined.");
                return;
            }
            Table.print(context.out(), "", List.of("NAME", "TUNNEL IP", "LAST JOINED", "TARGET"), rows);
        }
    }

    @CommandLine.Command(name = "edge", mixinStandardHelpOptions = true,
            description = {"Show the WireGuard gateway the network runs through (qits-gateway): its public address "
                    + "and port, its "
                    + "WireGuard key, the tunnel network, its DNS address, MTU and domain, and when it last "
                    + "announced itself.",
                    "Sends GET /network-access/api/private-edge."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits network-access edge", "  qits network-access edge -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE,
                    "1:The platform refused (for example no gateway has announced itself, HTTP 404), or cannot be "
                            + "reached.",
                    HelpText.USAGE})
    @TuiCommand(interaction = Interaction.PLAIN, effect = Effect.READ)
    public static class EdgeCommand extends Read {

        @Override
        void print(CliContext context, NetworkAccessApi api, boolean json) throws CliFailure, InterruptedException {
            JsonNode edge = api.privateEdge();
            if (json) {
                printJson(context, edge);
                return;
            }
            List<List<String>> rows = new ArrayList<>();
            for (String field : List.of("application", "publicAddress", "listenPort", "publicKey", "tunnelAddress",
                    "tunnelCidr", "dnsAddress", "mtu", "domain")) {
                rows.add(List.of(field, Table.cell(text(edge, field), 120)));
            }
            rows.add(List.of("announcedAt", Table.time(text(edge, "announcedAt"))));
            Table.print(context.out(), "", null, rows);
        }
    }

    @CommandLine.Command(name = "config", mixinStandardHelpOptions = true,
            description = {"Print a device peer's WireGuard config, as the page's download does, for a device that "
                    + "joins without the companion. Put the device's own private key where it says "
                    + "<PRIVATE_KEY>: the service never holds it.",
                    "Sends GET /network-access/api/peers/{peer}/config, the form for wg-quick on Linux, or with "
                            + "--app GET .../app-config, the form for the WireGuard apps."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits network-access config --peer 3f0c... > qits.conf",
                    "  qits network-access config --peer 3f0c... --app"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE,
                    "1:The platform refused (for example your roles or another person's device, HTTP 403, or no such "
                            + "peer, HTTP 404), or cannot be reached.",
                    "2:Used wrongly (for example no --peer), not signed in, or the session ended."})
    @TuiCommand(interaction = Interaction.PLAIN, effect = Effect.READ)
    public static class ConfigCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        NetworkAccessCommand parent;

        @CommandLine.Option(names = "--peer", paramLabel = "<peer>", description = "The device peer (required): its id.")
        String peer;

        @CommandLine.Option(names = "--app", description = "The form for the WireGuard apps: plain DNS, no wg-quick "
                + "hooks.")
        boolean app;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            if (peer == null || peer.isBlank()) {
                throw new CliFailure("Name the peer: --peer <id>.", CliFailure.USAGE);
            }
            NetworkAccessApi api = parent.api(context);
            String config = app ? api.peerAppConfig(peer.strip()) : api.peerConfig(peer.strip());
            config.lines().forEach(line -> context.out().println(SafeText.line(line)));
            return 0;
        }
    }

    @CommandLine.Command(name = "delete-edge", mixinStandardHelpOptions = true,
            description = {"Delete one tunnel endpoint row in qits-network-access. Every WireGuard config and tunnel answer is rendered against the row that wins: "
                    + "qits-gateway's while it has one, else the newest announced. The edges are retired, so the "
                    + "only use left is clearing a stale row; never delete qits-gateway's: the rows left behind "
                    + "would point at an address that no longer answers.",
                    "It changes no tunnel that is up: a device or node keeps the config it holds until it fetches "
                            + "a new one (`qits network-access up` again, a node's next join, or a config downloaded "
                            + "again). A gateway that announces itself again writes its row back.",
                    "Sends DELETE /network-access/api/private-edges/{application} (HTTP 204)."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits network-access delete-edge <application>",
                    "  qits network-access edge",
                    "",
                    "- The second line shows the gateway configs render against now.",
                    "- HTTP 404: no row for that application. HTTP 400: not a DNS label.",
                    "- Takes qits:admin or qits:system."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE,
                    "1:The platform refused (for example your roles, HTTP 403, or no such row, HTTP 404), or cannot be "
                            + "reached.",
                    "2:Used wrongly (for example no application), not signed in, or the session ended."})
    @TuiCommand(interaction = Interaction.PLAIN)
    public static class DeleteEdgeCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        NetworkAccessCommand parent;

        @CommandLine.Parameters(index = "0", paramLabel = "<application>",
                description = "The row's application, as `edge` names it.")
        String application;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            if (application == null || application.isBlank()) {
                throw new CliFailure("Name the row: qits network-access delete-edge <application>.", CliFailure.USAGE);
            }
            String edge = application.strip();
            parent.api(context).deletePrivateEdge(edge);
            context.out().println("The tunnel endpoint row " + SafeText.line(edge) + " is deleted. New configs "
                    + "render against the remaining row: `qits network-access edge` shows it.");
            return 0;
        }
    }
}
