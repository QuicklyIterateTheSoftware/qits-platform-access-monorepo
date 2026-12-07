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
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;
import static eu.wohlben.qits.cli.access.targets.TargetsCommand.cell;

/**
 * {@code qits targets work-volumes}: the volumes that hold a piece of work's state on the target it
 * ran on, qits-system-service's {@code /system/api/work-volumes} operator doors (qits-3212). A lease
 * whose work has such a volume is placed on that volume's target only, so purging the volume is how
 * the work is let go of that target; there is no other un-pin. The nested group follows {@link
 * TargetDockerCommand}: bare, it refuses and asks for a command.
 * <p>
 * The owner's own purge ({@code purgeWorkVolume}, qits:system) is the owning service's, not a
 * command.
 */
@CommandLine.Command(name = "work-volumes", mixinStandardHelpOptions = true,
        subcommands = {TargetWorkVolumesCommand.ListCommand.class, TargetWorkVolumesCommand.PurgeCommand.class},
        description = {"The volumes that keep a piece of work's state on the target it ran on: read them, by owner "
                + "and target, or purge one so that work is free to run on any target again.",
                "A lease whose work has a volume is placed on that volume's target only; a purge is how to undo "
                        + "that."},
        footerHeading = "%nNotes:%n",
        footer = {"- " + Doors.WORK_VOLUMES})
public class TargetWorkVolumesCommand implements Runnable {

    @CommandLine.ParentCommand
    TargetsCommand targets;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    /** The columns of {@code list}: the target by its name where {@code names} knows it, else its id. */
    static List<List<String>> rows(JsonNode volumes, Map<String, String> names) {
        List<List<String>> rows = new ArrayList<>();
        for (JsonNode volume : volumes) {
            String targetId = text(volume, "targetId");
            String target = names.getOrDefault(targetId, targetId);
            String purging = text(volume, "purgeRequestedAt");
            rows.add(List.of(cell(volume, "ownerApp", 30), cell(volume, "workKey", 60), Table.cell(target, 40),
                    cell(volume, "volumeName", 100), purging.isEmpty() ? "-" : Table.time(purging)));
        }
        return rows;
    }

    static final List<String> HEADERS = List.of("OWNER", "WORK KEY", "TARGET", "VOLUME", "PURGING SINCE");

    @TuiCommand(effect = Effect.READ)
    @CommandLine.Command(name = "list", mixinStandardHelpOptions = true,
            description = {"Every work volume, by owner then work key: its owner, work key, target (by name), "
                    + "volume name, and since when a purge is pending, if one is.",
                    "GET /system/api/work-volumes?ownerApp=&targetId=. " + Doors.WORK_VOLUMES},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets work-volumes list",
                    "  qits targets work-volumes list --owner qits-agents",
                    "  qits targets work-volumes list --target localhost -o json",
                    "",
                    "- The TARGET column names the target when `qits targets list` can read it, and shows its id "
                            + "otherwise."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class ListCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetWorkVolumesCommand volumes;

        @CommandLine.Option(names = "--owner", paramLabel = "<app>",
                description = "Only this owner's volumes: qits-workspaces, qits-projects or qits-agents.")
        String owner;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>",
                description = "Only the volumes on this target: its name or id.")
        String target;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            TargetsCommand targets = volumes.targets;
            boolean json = targets.json();
            String targetId = target == null || target.isBlank() ? null : targets.targetId(context, target);
            TargetsApi api = targets.api(context);
            JsonNode answer = api.workVolumes(owner == null || owner.isBlank() ? null : owner.strip(), targetId);
            if (json) {
                TargetsCommand.Json.print(context.out(), answer);
                return 0;
            }
            if (answer == null || answer.isEmpty()) {
                context.out().println("No work volumes.");
                return 0;
            }
            Table.print(context.out(), "", HEADERS, rows(answer, names(api)));
            return 0;
        }

        /** Each target's name by its id; nothing when the targets cannot be read, so the ids show instead. */
        private static Map<String, String> names(TargetsApi api) throws InterruptedException {
            Map<String, String> names = new HashMap<>();
            try {
                for (JsonNode each : api.targets()) {
                    if (!text(each, "name").isEmpty()) {
                        names.put(text(each, "id"), text(each, "name"));
                    }
                }
            } catch (CliFailure unreadable) {
                // The ids are still right; a name is only a convenience.
            }
            return names;
        }
    }

    @CommandLine.Command(name = "purge", mixinStandardHelpOptions = true,
            description = {"Purge one work volume: it is marked, and the runner of its target removes it with the "
                    + "next state it is sent. The work it held is then free to run on any target.",
                    "DELETE /system/api/work-volumes/{ownerApp}/{workKey} (HTTP 202, the volume). "
                            + Doors.WORK_VOLUMES + " Every call is audited (target_audit, WORK_VOLUME_PURGE), a "
                            + "refused one too."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets work-volumes purge qits-agents agent-00000000-0000-4000-8000-000000000003",
                    "  qits targets work-volumes purge qits-workspaces ws-17 -o json",
                    "",
                    "- A purge is the un-pin: a lease whose work has a volume is placed on that volume's target "
                            + "only, and there is no other way to let it go elsewhere.",
                    "- A QUEUED lease of that work does not block a purge: it waits, and is placed afresh once the "
                            + "volume is gone. HTTP 409 WORK_VOLUME_IN_USE while a lease of that work is GRANTED, "
                            + "RUNNING, EXITED, FAILED or ENDING. HTTP 404: that owner has no such volume.",
                    "- A volume on an offline target stays marked until its runner reports again."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The volume is marked for purge; it is printed.", HelpText.REFUSED, HelpText.USAGE})
    public static class PurgeCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetWorkVolumesCommand volumes;

        @CommandLine.Parameters(index = "0", paramLabel = "<ownerApp>",
                description = "The volume's owner: qits-workspaces, qits-projects or qits-agents.")
        String ownerApp;

        @CommandLine.Parameters(index = "1", paramLabel = "<workKey>",
                description = "The volume's work key (`qits targets work-volumes list` shows it).")
        String workKey;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            TargetsCommand targets = volumes.targets;
            boolean json = targets.json();
            String owner = ownerApp == null ? "" : ownerApp.strip();
            String key = workKey == null ? "" : workKey.strip();
            if (owner.isEmpty() || key.isEmpty()) {
                throw new CliFailure("Name the volume: its owner and its work key (`qits targets work-volumes "
                        + "list` shows both).", CliFailure.USAGE);
            }
            JsonNode answer = targets.api(context).purgeWorkVolume(owner, key);
            if (json) {
                TargetsCommand.Json.print(context.out(), answer);
                return 0;
            }
            String since = text(answer, "purgeRequestedAt");
            context.out().println("Work volume " + SafeText.line(text(answer, "volumeName")) + " ("
                    + SafeText.line(text(answer, "ownerApp")) + " " + SafeText.line(text(answer, "workKey"))
                    + ") on target " + SafeText.line(text(answer, "targetId")) + " is marked for purge"
                    + (since.isEmpty() ? "" : " since " + Table.time(since))
                    + ". Its runner removes it with the next state it is sent.");
            return 0;
        }
    }
}
