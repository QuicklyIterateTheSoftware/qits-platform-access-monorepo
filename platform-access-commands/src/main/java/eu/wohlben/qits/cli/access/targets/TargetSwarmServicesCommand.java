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

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits targets swarm-services} (qits-3659): the services of the platform's own swarm,
 * qits-system-service's {@code listSwarmServices}, as the landing app's System and Components pages
 * read them. It lives under {@code targets} because {@code targets} is the CLI's group for
 * qits-system's doors; the swarm is not a target.
 */
@CommandLine.Command(name = "swarm-services", mixinStandardHelpOptions = true,
        description = {"List the services of the platform's own swarm: each service's name, mode, running and "
                + "wanted replicas, image, published ports and when it was last updated.",
                "GET /system/api/swarm/services (HTTP 200, a list of {id, name, mode, replicas, image, ports, "
                        + "updatedAt}). These are the platform's services on its swarm, not a target's own "
                        + "containers: `qits targets docker ps` lists those."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits targets swarm-services",
                "  qits targets swarm-services -o json",
                "",
                "- Takes qits:admin, qits:admin-agent, qits:desk-admin, qits:system or qits:agent."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
@TuiCommand(effect = Effect.READ)
public class TargetSwarmServicesCommand extends PlatformCommand {

    static final List<String> HEADERS = List.of("NAME", "MODE", "REPLICAS", "IMAGE", "PORTS", "UPDATED", "ID");

    @CommandLine.ParentCommand
    TargetsCommand targets;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        boolean json = targets.json();
        JsonNode answer = targets.api(context).swarmServices();
        if (json) {
            TargetsCommand.Json.print(context.out(), answer);
            return 0;
        }
        List<List<String>> rows = rows(answer);
        if (rows.isEmpty()) {
            context.out().println("The swarm runs no services.");
            return 0;
        }
        Table.print(context.out(), "", HEADERS, rows);
        return 0;
    }

    /** One row per service, in the order qits-system lists them; a dash for nothing. */
    static List<List<String>> rows(JsonNode services) {
        List<List<String>> rows = new ArrayList<>();
        if (services == null) {
            return rows;
        }
        for (JsonNode service : services) {
            rows.add(List.of(cell(service, "name", 60), cell(service, "mode", 12), cell(service, "replicas", 10),
                    cell(service, "image", 100), cell(service, "ports", 60),
                    Table.time(SafeText.line(text(service, "updatedAt"))), cell(service, "id", 30)));
        }
        return rows;
    }

    private static String cell(JsonNode node, String field, int max) {
        String value = SafeText.line(text(node, field));
        return value.isEmpty() ? "-" : Table.cell(value, max);
    }
}
