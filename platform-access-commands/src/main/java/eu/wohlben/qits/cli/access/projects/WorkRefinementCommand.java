package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.Table;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.Input;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.PrintStream;
import java.util.ArrayList;
import java.util.List;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * {@code qits work refinement}: an epic's or a ticket's refinement room itself, the one the Refine
 * button opens. {@code open} does what the page does, the open and then the bring-up of the room's
 * container, because a room whose container was never brought up has nothing running in it. The
 * room's label and status come from the service, so a table shows them through {@link SafeText},
 * and the JSON form goes through {@link SafeJson}.
 */
@CommandLine.Command(name = "refinement", mixinStandardHelpOptions = true,
        subcommands = {WorkRefinementCommand.OpenCommand.class, WorkRefinementCommand.ShowCommand.class,
                WorkRefinementCommand.DiscardCommand.class, WorkRefinementCommand.StartCommand.class,
                WorkRefinementCommand.StopCommand.class, WorkRefinementCommand.PromptCommand.class,
                WorkRefinementCommand.ImagesCommand.class},
        description = {"An epic's or a ticket's refinement room: the workspace with its own container and its own "
                + "refining/<slug> branch where the item's scope is worked out, and where its designs live. open "
                + "opens the room and brings its container up, show shows it, discard tears it down.",
                "start and stop start and stop the agent session in the room. prompt is the room's unsent prompt "
                        + "(show, save, discard), images the images it carries (list, add, replace, delete).",
                "An item has at most one room, opened only while the item is at REPORTED and never for a "
                        + "feature or a task. The move from REPORTED to REFINED is the gate on the plan; the room "
                        + "stays until it is discarded or the item reaches a final status."},
        footerHeading = "%nNotes:%n",
        footer = {
                "- --entity is the epic or the ticket, not the room. The room's own id is in show's ID column.",
                "- show takes qits:admin, qits:admin-agent, qits:desk-admin or qits:agent. open and discard take "
                        + "qits:admin, qits:admin-agent or qits:desk-admin; an agent with qits:agent alone is refused "
                        + "(HTTP 403).",
                "- Every command but open finds the room through GET /projects/api/work/{entity}/refinement "
                        + "first; an item with no room is exit 1."})
public class WorkRefinementCommand implements Runnable {

    @CommandLine.ParentCommand
    WorkCommand work;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    @CommandLine.Command(name = "open", mixinStandardHelpOptions = true,
            description = {"Open an epic's or a ticket's refinement room and bring its container up, as the Refine "
                    + "button does. An item that already has a room gets that room back, and its container is "
                    + "brought up again: a stopped one is woken, a running one is left running.",
                    "Sends POST /projects/api/work/{entity}/refinement, then POST "
                            + "/projects/api/refinements/{id}/ensure-container with the room's id. The container "
                            + "comes up in the background; the technical process it prints narrates that. Shows the "
                            + "room's id, its item, its label and its status, which is PROVISIONING while the "
                            + "container comes up."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits work --entity qits-100 refinement open",
                    "  qits work --entity qits-100 refinement open -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The room is open and its container is coming up.",
                    "1:The platform refused (for example your roles, HTTP 403, an item it does not know, HTTP 404, "
                            + "an item that cannot be refined now, such as one not at REPORTED, a feature or a task, "
                            + "HTTP 409, or a branch the git host would not cut, HTTP 502), or the platform cannot "
                            + "be reached.",
                    "2:Used wrongly (for example no --entity), not signed in, or the session ended."})
    @TuiCommand(effect = Effect.WRITE)
    public static class OpenCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        WorkRefinementCommand refinement;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            WorkCommand work = refinement.work;
            boolean json = json(work.options.output);
            ProjectsApi api = work.api(context);
            JsonNode opened = api.openWorkRefinement(work.entity()).path("refinement");
            String id = opened.isObject() ? text(opened, "id") : "";
            if (id.isEmpty()) {
                throw new CliFailure("The platform answered the open with no room.", CliFailure.FAILED);
            }
            JsonNode answer = api.ensureRefinement(id);
            if (json) {
                SafeJson.print(context.out(), answer);
                return 0;
            }
            printRoom(context.out(), answer.path("refinement"));
            context.out().println();
            context.out().println("Technical process: " + SafeText.line(text(answer, "technicalProcessId")));
            return 0;
        }
    }

    @CommandLine.Command(name = "show", mixinStandardHelpOptions = true,
            description = {"Show an epic's or a ticket's refinement room: its id, its item, its label and its status, "
                    + "such as PROVISIONING, RUNNING or STOPPED. An item with no room says so and exits with 0.",
                    "Reads GET /projects/api/work/{entity}/refinement; it never opens a room."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits work --entity qits-100 refinement show",
                    "  qits work --entity qits-100 refinement show -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:Done, also when the item has no room.",
                    "1:The platform refused (for example an item it does not know, HTTP 404), or cannot be reached.",
                    "2:Used wrongly (for example no --entity), not signed in, or the session ended."})
    @TuiCommand(effect = Effect.READ)
    public static class ShowCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        WorkRefinementCommand refinement;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            WorkCommand work = refinement.work;
            boolean json = json(work.options.output);
            String entity = work.entity();
            JsonNode answer = work.api(context).workRefinement(entity);
            if (json) {
                SafeJson.print(context.out(), answer);
                return 0;
            }
            JsonNode room = answer.path("refinement");
            if (!room.isObject()) {
                context.out().println(noRoom(entity));
                return 0;
            }
            printRoom(context.out(), room);
            return 0;
        }
    }

    @CommandLine.Command(name = "discard", mixinStandardHelpOptions = true,
            description = {"Discard an epic's or a ticket's refinement room. This deletes the room's container, its "
                    + "refining/<slug> branch, and its designs, prompt draft and prompt images with it; none of it "
                    + "can be brought back. The work item itself is untouched, and a later open starts a fresh "
                    + "room.",
                    "Reads GET /projects/api/work/{entity}/refinement for the room, then sends POST "
                            + "/projects/api/refinements/{id}/discard."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits work --entity qits-100 refinement discard",
                    "  qits work --entity qits-100 refinement discard -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The room is discarded.",
                    "1:The platform refused (for example your roles, HTTP 403, or an item or room it does not know, "
                            + "HTTP 404), the item has no room, or the platform cannot be reached.",
                    "2:Used wrongly (for example no --entity), not signed in, or the session ended."})
    @TuiCommand(effect = Effect.WRITE)
    public static class DiscardCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        WorkRefinementCommand refinement;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            WorkCommand work = refinement.work;
            boolean json = json(work.options.output);
            String entity = work.entity();
            ProjectsApi api = work.api(context);
            JsonNode answer = api.discardRefinement(WorkDesignCommand.refinement(api, entity, ""));
            if (json) {
                SafeJson.print(context.out(), answer);
                return 0;
            }
            context.out().println("Discarded the refinement room of " + SafeText.line(entity) + ".");
            return 0;
        }
    }

    /** The id of the item's room; a failure when it has none. */
    static String room(ProjectsApi api, String entity) throws CliFailure, InterruptedException {
        return WorkDesignCommand.refinement(api, entity, "");
    }

    @CommandLine.Command(name = "start", mixinStandardHelpOptions = true,
            description = {"Start the agent session in an epic's or a ticket's refinement room, as the room's Start "
                    + "button does. A session that already runs is kept.",
                    "Sends POST /projects/api/refinements/{id}/ensure. Shows the room with its status and its desk "
                            + "status."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits work --entity qits-100 refinement start",
                    "  qits work --entity qits-100 refinement start -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The session is starting or runs.",
                    "1:The platform refused (for example your roles, HTTP 403, or an item or room it does not know, "
                            + "HTTP 404), the item has no room, or the platform cannot be reached.",
                    "2:Used wrongly (for example no --entity), not signed in, or the session ended."})
    public static class StartCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        WorkRefinementCommand refinement;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            WorkCommand work = refinement.work;
            ProjectsApi api = work.api(context);
            printSession(context, json(work.options.output), api.ensureRefinementSession(room(api, work.entity())));
            return 0;
        }
    }

    @CommandLine.Command(name = "stop", mixinStandardHelpOptions = true,
            description = {"Stop the agent session in an epic's or a ticket's refinement room, as the room's Stop "
                    + "button does. The room, its branch and its designs stay.",
                    "Sends POST /projects/api/refinements/{id}/stop. Shows the room with its status and its desk "
                            + "status."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits work --entity qits-100 refinement stop"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The session is stopped.",
                    "1:The platform refused (for example your roles, HTTP 403, or an item or room it does not know, "
                            + "HTTP 404), the item has no room, or the platform cannot be reached.",
                    "2:Used wrongly (for example no --entity), not signed in, or the session ended."})
    public static class StopCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        WorkRefinementCommand refinement;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            WorkCommand work = refinement.work;
            ProjectsApi api = work.api(context);
            printSession(context, json(work.options.output), api.stopRefinementSession(room(api, work.entity())));
            return 0;
        }
    }

    private static void printSession(CliContext context, boolean json, JsonNode answer) throws CliFailure {
        if (json) {
            SafeJson.print(context.out(), answer);
            return;
        }
        JsonNode room = answer.path("refinement");
        Table.print(context.out(), "", List.of("ID", "ENTITY", "LABEL", "STATUS", "DESK"), List.of(List.of(
                WorkEntities.cell(text(room, "id"), 40), WorkEntities.cell(text(room, "entityId"), 40),
                WorkEntities.cell(text(room, "label"), 60), WorkEntities.cell(text(room, "runtimeStatus"), 20),
                WorkEntities.cell(text(room, "deskStatus"), 20))));
    }

    static final String PROMPT_PATH = "/projects/api/refinements/{id}/prompt-draft";

    /** {@code qits work refinement prompt}: the room's unsent prompt, kept between visits. */
    @CommandLine.Command(name = "prompt", mixinStandardHelpOptions = true,
            subcommands = {PromptCommand.ShowCommand.class, PromptCommand.SaveCommand.class,
                    PromptCommand.DiscardCommand.class},
            description = {"The unsent prompt of an epic's or a ticket's refinement room, kept between visits: show "
                    + "reads it, save writes it, discard removes it."})
    public static class PromptCommand implements Runnable {

        @CommandLine.ParentCommand
        WorkRefinementCommand refinement;

        @CommandLine.Spec
        CommandLine.Model.CommandSpec spec;

        @Override
        public void run() {
            throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
        }

        @CommandLine.Command(name = "show", mixinStandardHelpOptions = true,
                description = {"Show the room's unsent prompt: its version, when it changed, and its content, the "
                        + "editor's document as JSON text.",
                        "Sends GET /projects/api/refinements/{id}/prompt-draft."},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  qits work --entity qits-100 refinement prompt show",
                        "  qits work --entity qits-100 refinement prompt show -o json"},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {HelpText.DONE,
                        "1:The platform refused (for example an item or room it does not know, HTTP 404), the item "
                                + "has no room, or the platform cannot be reached.",
                        "2:Used wrongly (for example no --entity), not signed in, or the session ended."})
        @TuiCommand(effect = Effect.READ)
        public static class ShowCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            PromptCommand prompt;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                WorkCommand work = prompt.refinement.work;
                ProjectsApi api = work.api(context);
                printDraft(context, json(work.options.output), api.refinementPromptDraft(room(api, work.entity())));
                return 0;
            }
        }

        @CommandLine.Command(name = "save", mixinStandardHelpOptions = true,
                description = {"Save the room's unsent prompt.",
                        "Reads the payload, {\"content\":\"...\"} with the editor's document as JSON text, on stdin "
                                + "and sends it unchanged to PUT /projects/api/refinements/{id}/prompt-draft.",
                        "With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON "
                                + "schema from the service's OpenAPI document (/projects/q/openapi) and exits with 0."},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  echo '{\"content\":\"{\\\"type\\\":\\\"doc\\\",\\\"content\\\":[]}\"}' | qits work "
                        + "--entity qits-100 refinement prompt save",
                        "  qits work --entity qits-100 refinement prompt save </dev/null"},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {"0:The prompt is saved, or nothing was put in and the schema is printed.",
                        "1:The platform refused (for example a payload it does not take, HTTP 400, your roles, "
                                + "HTTP 403, or an item or room it does not know, HTTP 404), the item has no room, "
                                + "or the platform cannot be reached.",
                        "2:Used wrongly (for example no --entity, or a payload that is not a JSON object), not "
                                + "signed in, or the session ended."})
        @TuiCommand(input = Input.PAYLOAD)
        public static class SaveCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            PromptCommand prompt;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                WorkCommand work = prompt.refinement.work;
                boolean json = json(work.options.output);
                ObjectNode payload = WorkPayload.read(context);
                ProjectsApi api = work.api(context);
                if (payload == null) {
                    WorkPayload.printSchema(context, api, json, "PUT", PROMPT_PATH, List.of("application/json"));
                    return 0;
                }
                printDraft(context, json, api.saveRefinementPromptDraft(room(api, work.entity()), payload));
                return 0;
            }
        }

        @CommandLine.Command(name = "discard", mixinStandardHelpOptions = true,
                description = {"Discard the room's unsent prompt.",
                        "Sends DELETE /projects/api/refinements/{id}/prompt-draft."},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  qits work --entity qits-100 refinement prompt discard"},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {"0:The prompt is gone.",
                        "1:The platform refused (for example your roles, HTTP 403, or an item or room it does not "
                                + "know, HTTP 404), the item has no room, or the platform cannot be reached.",
                        "2:Used wrongly (for example no --entity), not signed in, or the session ended."})
        public static class DiscardCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            PromptCommand prompt;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                WorkCommand work = prompt.refinement.work;
                String entity = work.entity();
                ProjectsApi api = work.api(context);
                JsonNode answer = api.deleteRefinementPromptDraft(room(api, entity));
                if (json(work.options.output)) {
                    SafeJson.print(context.out(), answer);
                    return 0;
                }
                context.out().println("Discarded the prompt of the refinement room of " + SafeText.line(entity) + ".");
                return 0;
            }
        }

        private static void printDraft(CliContext context, boolean json, JsonNode answer) throws CliFailure {
            if (json) {
                SafeJson.print(context.out(), answer);
                return;
            }
            JsonNode draft = answer.path("draft");
            if (!draft.isObject()) {
                context.out().println("The room has no saved prompt.");
                return;
            }
            Table.print(context.out(), "", null, List.of(
                    List.of("version", WorkEntities.cell(draft.path("promptVersion").asText(), 20)),
                    List.of("updated", Table.time(SafeText.line(text(draft, "updatedAt"))))));
            context.out().println();
            WorkEntities.lines(context.out(), "", text(draft, "content"));
        }
    }

    static final String IMAGES_PATH = "/projects/api/refinements/{id}/prompt-attachments";
    static final String IMAGE_PATH = "/projects/api/refinements/{id}/prompt-attachments/{attachmentId}";

    /** {@code qits work refinement images}: the images the room's prompt carries, pasted or sketched. */
    @CommandLine.Command(name = "images", mixinStandardHelpOptions = true,
            subcommands = {ImagesCommand.ListCommand.class, ImagesCommand.AddCommand.class,
                    ImagesCommand.ReplaceCommand.class, ImagesCommand.DeleteCommand.class},
            description = {"The images the unsent prompt of an epic's or a ticket's refinement room carries, pasted "
                    + "or sketched: list shows them, add adds one, replace rewrites one, delete removes one."})
    public static class ImagesCommand implements Runnable {

        @CommandLine.ParentCommand
        WorkRefinementCommand refinement;

        @CommandLine.Spec
        CommandLine.Model.CommandSpec spec;

        @Override
        public void run() {
            throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
        }

        @CommandLine.Command(name = "list", mixinStandardHelpOptions = true,
                description = {"List the room's prompt images: id, label, source (PASTE or SKETCH), type, whether "
                        + "the prompt uses it, and when it was added. -o json carries each image's bytes as "
                        + "base64.",
                        "Sends GET /projects/api/refinements/{id}/prompt-attachments."},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  qits work --entity qits-100 refinement images list",
                        "  qits work --entity qits-100 refinement images list -o json"},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {HelpText.DONE,
                        "1:The platform refused (for example an item or room it does not know, HTTP 404), the item "
                                + "has no room, or the platform cannot be reached.",
                        "2:Used wrongly (for example no --entity), not signed in, or the session ended."})
        @TuiCommand(effect = Effect.READ)
        public static class ListCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            ImagesCommand images;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                WorkCommand work = images.refinement.work;
                ProjectsApi api = work.api(context);
                JsonNode answer = api.refinementPromptAttachments(room(api, work.entity()));
                if (json(work.options.output)) {
                    SafeJson.print(context.out(), answer);
                    return 0;
                }
                List<List<String>> rows = new ArrayList<>();
                for (JsonNode a : answer.path("attachments")) {
                    rows.add(imageRow(a));
                }
                if (rows.isEmpty()) {
                    context.out().println("The room's prompt has no images.");
                    return 0;
                }
                Table.print(context.out(), "", IMAGE_HEADER, rows);
                return 0;
            }
        }

        @CommandLine.Command(name = "add", mixinStandardHelpOptions = true,
                description = {"Add an image to the room's prompt.",
                        "Reads the payload, {\"label\":\"...\",\"source\":\"PASTE\",\"dataBase64\":\"...\"}, on stdin "
                                + "and sends it unchanged to POST /projects/api/refinements/{id}/prompt-attachments. "
                                + "source is PASTE or SKETCH; dataBase64 is the image's bytes.",
                        "With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON "
                                + "schema from the service's OpenAPI document (/projects/q/openapi) and exits with 0."},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  jq -n --arg d \"$(base64 -w0 shot.png)\" '{label:\"Screenshot\", source:\"PASTE\", "
                        + "dataBase64:$d}' | qits work --entity qits-100 refinement images add",
                        "  qits work --entity qits-100 refinement images add </dev/null"},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {"0:The image is added, or nothing was put in and the schema is printed.",
                        "1:The platform refused (for example a payload it does not take, HTTP 400, your roles, "
                                + "HTTP 403, or an item or room it does not know, HTTP 404), the item has no room, "
                                + "or the platform cannot be reached.",
                        "2:Used wrongly (for example no --entity, or a payload that is not a JSON object), not "
                                + "signed in, or the session ended."})
        @TuiCommand(input = Input.PAYLOAD)
        public static class AddCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            ImagesCommand images;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                WorkCommand work = images.refinement.work;
                boolean json = json(work.options.output);
                ObjectNode payload = WorkPayload.read(context);
                ProjectsApi api = work.api(context);
                if (payload == null) {
                    WorkPayload.printSchema(context, api, json, "POST", IMAGES_PATH, List.of("application/json"));
                    return 0;
                }
                printImage(context, json, api.addRefinementPromptAttachment(room(api, work.entity()), payload));
                return 0;
            }
        }

        @CommandLine.Command(name = "replace", mixinStandardHelpOptions = true,
                description = {"Replace one image of the room's prompt, as a sketch's Save does.",
                        "Reads the payload, {\"label\":\"...\",\"source\":\"SKETCH\",\"dataBase64\":\"...\"}, on "
                                + "stdin and sends it unchanged to PUT "
                                + "/projects/api/refinements/{id}/prompt-attachments/{attachmentId}.",
                        "With nothing on stdin (a terminal, or empty) it sends nothing, prints the payload's JSON "
                                + "schema from the service's OpenAPI document (/projects/q/openapi) and exits with 0."},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  jq -n --arg d \"$(base64 -w0 flow.png)\" '{label:\"Data flow\", source:\"SKETCH\", "
                        + "dataBase64:$d}' | qits work --entity qits-100 refinement images replace --image 3f0c...",
                        "  qits work --entity qits-100 refinement images replace </dev/null"},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {"0:The image is replaced, or nothing was put in and the schema is printed.",
                        "1:The platform refused (for example a payload it does not take, HTTP 400, your roles, "
                                + "HTTP 403, or no such item, room or image, HTTP 404), the item has no room, or "
                                + "the platform cannot be reached.",
                        "2:Used wrongly (for example no --entity or --image, or a payload that is not a JSON "
                                + "object), not signed in, or the session ended."})
        @TuiCommand(input = Input.PAYLOAD)
        public static class ReplaceCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            ImagesCommand images;

            @CommandLine.Option(names = "--image", paramLabel = "<image>",
                    description = "The image to replace (required unless nothing is put in): its id.")
            String imageId;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                WorkCommand work = images.refinement.work;
                boolean json = json(work.options.output);
                ObjectNode payload = WorkPayload.read(context);
                ProjectsApi api = work.api(context);
                if (payload == null) {
                    WorkPayload.printSchema(context, api, json, "PUT", IMAGE_PATH, List.of("application/json"));
                    return 0;
                }
                String id = RepositoriesCommand.required(imageId, "Name the image: --image <id>.");
                printImage(context, json, api.replaceRefinementPromptAttachment(room(api, work.entity()), id,
                        payload));
                return 0;
            }
        }

        @CommandLine.Command(name = "delete", mixinStandardHelpOptions = true,
                description = {"Delete one image of the room's prompt.",
                        "Sends DELETE /projects/api/refinements/{id}/prompt-attachments/{attachmentId}."},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  qits work --entity qits-100 refinement images delete --image 3f0c..."},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {"0:The image is gone.",
                        "1:The platform refused (for example your roles, HTTP 403, or no such item, room or image, "
                                + "HTTP 404), the item has no room, or the platform cannot be reached.",
                        "2:Used wrongly (for example no --entity or --image), not signed in, or the session ended."})
        public static class DeleteCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            ImagesCommand images;

            @CommandLine.Option(names = "--image", paramLabel = "<image>",
                    description = "The image to delete (required): its id.")
            String imageId;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                WorkCommand work = images.refinement.work;
                String id = RepositoriesCommand.required(imageId, "Name the image: --image <id>.");
                ProjectsApi api = work.api(context);
                JsonNode answer = api.deleteRefinementPromptAttachment(room(api, work.entity()), id);
                if (json(work.options.output)) {
                    SafeJson.print(context.out(), answer);
                    return 0;
                }
                context.out().println("Deleted image " + SafeText.line(id) + ".");
                return 0;
            }
        }

        static final List<String> IMAGE_HEADER = List.of("ID", "LABEL", "SOURCE", "TYPE", "IN USE", "ADDED");

        static List<String> imageRow(JsonNode a) {
            return List.of(WorkEntities.cell(text(a, "id"), 40), WorkEntities.cell(text(a, "label"), 60),
                    WorkEntities.cell(text(a, "source"), 10), WorkEntities.cell(text(a, "mimeType"), 20),
                    a.path("inUse").asBoolean() ? "yes" : "-", Table.time(SafeText.line(text(a, "createdAt"))));
        }

        private static void printImage(CliContext context, boolean json, JsonNode answer) throws CliFailure {
            if (json) {
                SafeJson.print(context.out(), answer);
                return;
            }
            Table.print(context.out(), "", IMAGE_HEADER, List.of(imageRow(answer)));
        }
    }

    static String noRoom(String entity) {
        return "No refinement is open for " + SafeText.line(entity) + ".";
    }

    /** The room as one row: what a person needs to find it again. */
    static void printRoom(PrintStream out, JsonNode room) {
        Table.print(out, "", List.of("ID", "ENTITY", "LABEL", "STATUS"), List.of(List.of(
                WorkEntities.cell(text(room, "id"), 40), WorkEntities.cell(text(room, "entityId"), 40),
                WorkEntities.cell(text(room, "label"), 60), WorkEntities.cell(text(room, "runtimeStatus"), 20))));
    }
}
