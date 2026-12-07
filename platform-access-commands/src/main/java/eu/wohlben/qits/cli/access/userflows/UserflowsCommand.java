package eu.wohlben.qits.cli.access.userflows;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.maintenance.MaintenanceApi;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.IOException;
import java.io.PrintStream;
import java.util.ArrayList;
import java.util.List;

/**
 * {@code qits userflows} (task qits-3317, epic qits-3178): what a repository's UI interactions set off
 * on the platform, read from qits-maintenance's trace door ({@code GET
 * /maintenance/api/userflows/traces}), which joins the deployed pacts and the providers' golden masters.
 * <p>
 * The group's and the command's descriptions name no other command group: the TUI's search matches
 * descriptions, and a tape that searches for a group by name would find this one as well.
 */
@CommandLine.Command(name = "userflows", mixinStandardHelpOptions = true,
        subcommands = {UserflowsCommand.TraceCommand.class},
        description = {"What a repository's UI sets off on the platform: trace shows, for each UI interaction, "
                + "the calls it makes, the calls behind them and the domain event names they publish."},
        footerHeading = "%nNotes:%n",
        footer = {"- --output and --maintenance-url may come before or after the command."})
public class UserflowsCommand implements Runnable {

    @CommandLine.Option(names = "--maintenance-url", paramLabel = "<url>", scope = CommandLine.ScopeType.INHERIT,
            description = "The maintenance service's base URL, without /maintenance. Default: QITS_MAINTENANCE_URL, "
                    + "else the session's idp address with `idp` swapped for `maintenance`.")
    String maintenanceUrl;

    @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json", scope = CommandLine.ScopeType.INHERIT,
            description = "table (the default): one indented tree per interaction. json: the service's answer, "
                    + "pretty-printed.")
    String output;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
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

    MaintenanceApi maintenance(CliContext context) throws CliFailure, InterruptedException {
        return new MaintenanceApi(new PlatformClient(context.credential()),
                PlatformUrls.maintenance(maintenanceUrl, context.env(), context.idpUrl()));
    }

    @CommandLine.Command(name = "trace", mixinStandardHelpOptions = true,
            description = {"A trace is what one UI interaction of a repository sets off on the platform, as an "
                    + "indented tree: each call the interaction makes, the calls the provider makes in turn to "
                    + "answer it, and each domain event the provider publishes, with the calls that react to it. "
                    + "The calls and the reactions come from the consumer pacts deployed now, where each "
                    + "interaction names what triggered it (a UI interaction, a door being answered, an event); "
                    + "the event names come from each provider's golden masters, which record what every door "
                    + "publishes while it answers."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits userflows trace --consumer qits-landing-app --interaction transition-work-status",
                    "  qits userflows trace --consumer qits-landing-app -o json",
                    "",
                    "- A line is METHOD PROVIDER OPERATION. `calls` marks a call the provider above makes, "
                            + "`publishes` an event it publishes, and `->` a call that reacts to that event, with "
                            + "the reacting repository in brackets.",
                    "- `events not recorded`: the provider's golden masters do not record what it publishes, so "
                            + "the trace cannot say whether it publishes anything.",
                    "- `(cycle)`: the call or event is already on the path above and is not followed again.",
                    "- `via <repository>`: a library makes the call on the service's behalf.",
                    "- `unresolved: <reason>`: a pact or golden master could not be read and the trace stops "
                            + "there. Reasons that belong to no single call are listed after the trees.",
                    "- Without --interaction every UI interaction of the repository is traced. A repository the "
                            + "platform does not know has none."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(effect = Effect.READ)
    public static class TraceCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        UserflowsCommand parent;

        @CommandLine.Option(names = "--consumer", paramLabel = "<repository>", required = true,
                description = "The repository whose UI interactions are traced, by name: qits-landing-app.")
        String consumer;

        @CommandLine.Option(names = "--interaction", paramLabel = "<slug>",
                description = "One UI interaction, by its slug: transition-work-status. Without it, all of them.")
        String interaction;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = parent.json();
            if (consumer == null || consumer.isBlank()) {
                throw new CliFailure("Name the repository: --consumer <repository>.", CliFailure.USAGE);
            }
            JsonNode answer = parent.maintenance(context).userflowTraces(consumer, interaction);
            if (json) {
                try {
                    context.out().println(SafeText.JSON.writerWithDefaultPrettyPrinter().writeValueAsString(answer));
                } catch (IOException impossible) {
                    throw new CliFailure("cannot print the answer as JSON", CliFailure.FAILED);
                }
                return 0;
            }
            printTraces(context.out(), answer, consumer.strip(), interaction);
            return 0;
        }
    }

    /**
     * The answer as trees: an interaction's line with its routes, then each call indented below it,
     * its published events and its own calls below that, and the answer's top-level unresolved
     * reasons last.
     */
    public static void printTraces(PrintStream out, JsonNode answer, String consumer, String interaction) {
        List<JsonNode> traces = new ArrayList<>();
        answer.path("traces").forEach(traces::add);
        if (traces.isEmpty()) {
            if (interaction != null && !interaction.isBlank()) {
                out.println(SafeText.line(consumer) + " has no traced UI interaction "
                        + SafeText.line(interaction.strip()) + ".");
            } else {
                out.println(SafeText.line(consumer) + " has no traced UI interaction.");
            }
        }
        boolean first = true;
        for (JsonNode trace : traces) {
            if (!first) {
                out.println();
            }
            first = false;
            List<String> routes = new ArrayList<>();
            trace.path("routes").forEach(r -> routes.add(SafeText.line(r.asText(""))));
            String head = SafeText.line(trace.path("interaction").asText(""));
            out.println(routes.isEmpty() ? head : head + "  (" + String.join(", ", routes) + ")");
            for (JsonNode call : trace.path("calls")) {
                printCall(out, call, 1, "", null);
            }
        }
        List<String> unresolved = new ArrayList<>();
        answer.path("unresolved").forEach(u -> unresolved.add(SafeText.line(u.asText(""))));
        if (!unresolved.isEmpty()) {
            out.println();
            unresolved.forEach(reason -> out.println("unresolved: " + reason));
        }
    }

    /** One call's line, then what it publishes and the calls it makes, one level deeper. */
    private static void printCall(PrintStream out, JsonNode call, int depth, String prefix, String reacts) {
        List<String> parts = new ArrayList<>();
        parts.add(prefix + SafeText.line(call.path("method").asText("")) + " "
                + SafeText.line(call.path("provider").asText("")) + " "
                + SafeText.line(call.path("operationId").asText("")));
        if (reacts != null) {
            parts.add("[" + SafeText.line(reacts) + " reacts]");
        }
        String via = text(call, "via");
        if (via != null) {
            parts.add("via " + SafeText.line(via));
        }
        if (!call.path("eventsRecorded").asBoolean(false)) {
            parts.add("events not recorded");
        }
        if (call.path("cycle").asBoolean(false)) {
            parts.add("(cycle)");
        }
        String unresolved = text(call, "unresolved");
        if (unresolved != null) {
            parts.add("unresolved: " + SafeText.line(unresolved));
        }
        out.println(indent(depth) + String.join("  ", parts));
        for (JsonNode event : call.path("publishes")) {
            String line = "publishes " + SafeText.line(event.path("event").asText(""));
            out.println(indent(depth + 1) + (event.path("cycle").asBoolean(false) ? line + "  (cycle)" : line));
            for (JsonNode reaction : event.path("reactions")) {
                printCall(out, reaction, depth + 2, "-> ", reaction.path("consumer").asText(""));
            }
        }
        for (JsonNode inner : call.path("calls")) {
            printCall(out, inner, depth + 1, "calls ", null);
        }
    }

    /** A field's text, or null when it is missing, null or blank. */
    private static String text(JsonNode node, String field) {
        JsonNode value = node.path(field);
        if (!value.isValueNode() || value.isNull()) {
            return null;
        }
        String text = value.asText("");
        return text.isBlank() ? null : text;
    }

    private static String indent(int depth) {
        return "  ".repeat(depth);
    }
}
