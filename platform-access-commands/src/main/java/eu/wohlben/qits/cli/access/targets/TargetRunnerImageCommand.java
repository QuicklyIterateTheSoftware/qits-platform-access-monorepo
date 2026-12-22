package eu.wohlben.qits.cli.access.targets;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.Table;
import picocli.CommandLine;

import java.util.ArrayList;
import java.util.List;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;
import static eu.wohlben.qits.cli.access.targets.TargetsCommand.cell;

/**
 * {@code qits targets runner-image} (qits-4294): the runner image one target is held to, qits-system's
 * {@code /system/api/targets/{id}/runner-image} doors. Without one a target follows the service pin;
 * with one, a connected runner on another version is drained and told to upgrade to it.
 * <p>
 * {@link #rows} is also what {@code qits targets show} prints of the pin. A target from an older service
 * carries neither {@code runnerImage} nor {@code runnerPin}, and reads as no rows.
 */
@CommandLine.Command(name = "runner-image", mixinStandardHelpOptions = true,
        subcommands = {TargetRunnerImageCommand.SetCommand.class, TargetRunnerImageCommand.ClearCommand.class},
        description = {"Pin one target's runner to an image of its own, instead of the version the service pins "
                + "for every target. `set` names the image; `clear` returns the target to the service pin. A "
                + "connected runner on another version is drained (no new leases) and told to upgrade to the "
                + "image before the command answers; a target with no runner connected takes it at its runner's "
                + "next hello. The effective pin is shown by `qits targets show` as `runner pin`: its version, "
                + "its image and its source, TARGET for the target's own image and SERVICE for the service pin.",
                "The image must be a tag of the service pin's repository, "
                        + "<registry>/qits/qits-system-runner:<tag>."},
        footerHeading = "%nNotes:%n",
        footer = {"- set and clear: " + Doors.RUNNER_IMAGE})
public class TargetRunnerImageCommand implements Runnable {

    @CommandLine.ParentCommand
    TargetsCommand targets;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    /**
     * The target's own runner image and the pin its runner is held to, as {@code qits targets show} prints
     * them; empty when the service sends neither.
     */
    static List<List<String>> rows(JsonNode target) {
        List<List<String>> rows = new ArrayList<>();
        JsonNode pin = target.path("runnerPin");
        if (!pin.isObject() && !target.has("runnerImage")) {
            return rows;
        }
        String own = text(target, "runnerImage");
        rows.add(List.of("runner image", own.isEmpty() ? "- (follows the service pin)" : Table.cell(own, 200)));
        if (pin.isObject()) {
            rows.add(List.of("runner pin", cell(pin, "version", 60) + " (" + cell(pin, "source", 20) + ")"));
            rows.add(List.of("runner pin image", cell(pin, "image", 200)));
        }
        return rows;
    }

    /** What both commands print: a line naming the outcome, then the target and its pin. */
    private static void print(CliContext context, JsonNode answer, String given, String outcome) {
        String name = answer == null ? "" : text(answer, "name");
        name = SafeText.line(name.isEmpty() ? (given == null ? "" : given.strip()) : name);
        context.out().println("Target " + name + outcome);
        List<List<String>> rows = new ArrayList<>();
        rows.add(List.of("id", cell(answer, "id", 60)));
        rows.add(List.of("name", cell(answer, "name", 60)));
        rows.add(List.of("runner version", cell(answer, "runnerVersion", 60)));
        rows.addAll(rows(answer));
        Table.print(context.out(), "  ", null, rows);
    }

    // --- set --------------------------------------------------------------------------------------

    @CommandLine.Command(name = "set", mixinStandardHelpOptions = true,
            description = {"Pin a target's runner to an image of its own. Its runner is drained and told to "
                    + "upgrade to it when it runs another version. Setting the image the target already has "
                    + "changes nothing.",
                    "PUT /system/api/targets/{id}/runner-image with {runnerImage} (HTTP 200, the target; 400 for "
                            + "an image that is not a tag of the service pin's repository, 404 for an unknown "
                            + "target). " + Doors.RUNNER_IMAGE},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets runner-image set --target lab --image <registry>/qits/qits-system-runner:<tag>",
                    "  qits targets runner-image set --target lab --image <registry>/qits/qits-system-runner:<tag> -o json",
                    "", "- `qits targets runner-image clear` returns the target to the service pin.",
                    "- -o json prints the target as the service answers it."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class SetCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetRunnerImageCommand runnerImage;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @CommandLine.Option(names = "--image", paramLabel = "<ref>", required = true,
                description = "The runner image: <registry>/qits/qits-system-runner:<tag>, a tag of the "
                        + "service pin's repository.")
        String image;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            TargetsCommand targets = runnerImage.targets;
            boolean json = targets.json();
            String ref = image == null ? "" : image.strip();
            if (ref.isEmpty()) {
                throw new CliFailure("--image must be an image reference such as "
                        + "<registry>/qits/qits-system-runner:<tag>, not blank.", CliFailure.USAGE);
            }
            String id = targets.targetId(context, target);
            JsonNode answer = targets.api(context).setTargetRunnerImage(id, ref);
            if (json) {
                TargetsCommand.Json.print(context.out(), answer);
                return 0;
            }
            print(context, answer, target, " is pinned to its own runner image.");
            return 0;
        }
    }

    // --- clear ------------------------------------------------------------------------------------

    @CommandLine.Command(name = "clear", mixinStandardHelpOptions = true,
            description = {"Clear a target's own runner image: it follows the service pin again. A connected "
                    + "runner on another version than the service pin is drained and told to upgrade to it. "
                    + "Clearing a target that has no image of its own changes nothing and answers the same.",
                    "DELETE /system/api/targets/{id}/runner-image (HTTP 200, the target; 404 for an unknown "
                            + "target). " + Doors.RUNNER_IMAGE},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets runner-image clear --target lab",
                    "  qits targets runner-image clear --target lab -o json",
                    "", "- -o json prints the target as the service answers it."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class ClearCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetRunnerImageCommand runnerImage;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            TargetsCommand targets = runnerImage.targets;
            boolean json = targets.json();
            String id = targets.targetId(context, target);
            JsonNode answer = targets.api(context).clearTargetRunnerImage(id);
            if (json) {
                TargetsCommand.Json.print(context.out(), answer);
                return 0;
            }
            print(context, answer, target, " follows the service pin.");
            return 0;
        }
    }
}
