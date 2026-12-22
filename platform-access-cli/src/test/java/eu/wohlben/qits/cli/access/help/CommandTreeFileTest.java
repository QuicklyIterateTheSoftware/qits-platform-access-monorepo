package eu.wohlben.qits.cli.access.help;

import com.fasterxml.jackson.annotation.JsonInclude;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.json.JsonMapper;
import eu.wohlben.qits.cli.access.AccessCli;
import eu.wohlben.qits.cli.access.QitsCommandLine;
import eu.wohlben.qits.cli.access.complete.ProjectSource;
import eu.wohlben.qits.cli.access.complete.ReleaseRequestSource;
import eu.wohlben.qits.cli.access.complete.RepositorySource;
import eu.wohlben.qits.cli.access.complete.StepSource;
import eu.wohlben.qits.cli.tui.api.CompletionSource;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.Input;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommands;
import eu.wohlben.qits.cli.tui.model.CommandNode;
import eu.wohlben.qits.cli.tui.model.OptionRow;
import org.junit.jupiter.api.Test;
import picocli.CommandLine;
import picocli.CommandLine.Model.ArgSpec;
import picocli.CommandLine.Model.CommandSpec;
import picocli.CommandLine.Model.OptionSpec;
import picocli.CommandLine.Model.PositionalParamSpec;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.IllegalFormatException;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.stream.Stream;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * internal/catalog/java.json is the command tree of this CLI for the Go program, whose screen and
 * SKILL.md show the commands that are still Java (qits-4498). This test makes it again and fails when
 * the committed file differs. With {@code -Dqits.skill.update=true} it writes the file first, as
 * SkillDocumentTest does SKILL.md: both show the same tree.
 */
class CommandTreeFileTest {

    private static final Path COMMITTED = Path.of("..", "internal", "catalog", "java.json");
    private static final String REGENERATE = "internal/catalog/java.json differs from the commands. Write it again with "
            + "`./mvnw test -Dtest=SkillDocumentTest,CommandTreeFileTest -Dqits.skill.update=true` and commit it with the change.";

    /** The command that lists what a source offers, and the column with the value; null is the first. */
    private record Lists(String command, String column) {
    }

    private static final Map<Class<? extends CompletionSource>, Lists> SOURCES = Map.of(
            ProjectSource.class, new Lists("projects list", null),
            RepositorySource.class, new Lists("repositories list", null),
            ReleaseRequestSource.class, new Lists("release-request list", null),
            StepSource.class, new Lists("release-request steps", "ID"));

    /** The commands of SOURCES ask for a project in their code; picocli's model does not know it. */
    private static final String NEEDED = "--project";

    /** The field names are those of catalog.Command and catalog.Arg in Go. */
    record Command(String name, List<String> description, String notesTitle, List<String> notes, List<String> exitCodes,
                   boolean runs, String behaves, String stdin, boolean reads, List<Arg> args, List<Command> commands) {
    }

    record Arg(String name, List<String> options, String label, String description, String type, boolean required, boolean needed,
               boolean repeats, boolean inherited, String fallback, List<String> values, String completes, String column) {
    }

    @Test
    void theCommittedTreeIsTheCommands() throws IOException {
        CommandLine qits = QitsCommandLine.withTui(new CommandLine(new AccessCli()));
        ObjectMapper json = JsonMapper.builder().defaultPropertyInclusion(
                JsonInclude.Value.construct(JsonInclude.Include.NON_DEFAULT, JsonInclude.Include.ALWAYS)).build();
        String made = json.writerWithDefaultPrettyPrinter()
                .writeValueAsString(command(qits.getCommandSpec(), CommandNode.of(qits.getCommandSpec()))) + "\n";
        if (Boolean.getBoolean("qits.skill.update")) {
            Files.writeString(COMMITTED, made, StandardCharsets.UTF_8);
        }
        String committed = Files.exists(COMMITTED) ? Files.readString(COMMITTED, StandardCharsets.UTF_8) : "";
        assertThat(committed.equals(made)).as(REGENERATE).isTrue();
    }

    /** The screen's model says what runs and what completes; picocli's says the rest. */
    private static Command command(CommandSpec spec, CommandNode node) {
        Object object = spec.userObject();
        Interaction interaction = TuiCommands.interactionOf(object);
        Input input = TuiCommands.inputOf(object);
        List<String> notes = lines(spec.usageMessage().footer());
        String title = String.join("", lines(new String[] {spec.usageMessage().footerHeading()})).strip();
        List<Command> commands = new ArrayList<>();
        for (CommandNode child : node.children()) {
            commands.add(command(spec.subcommands().get(child.name()).getCommandSpec(), child));
        }
        return new Command(spec.name(), Arrays.stream(spec.usageMessage().description())
                .map(CommandTreeFileTest::flat).filter(text -> !text.isEmpty()).toList(),
                none(title.equals("Examples:") || title.isEmpty() ? "" : title.replaceFirst(":$", "")), none(notes),
                none(spec.usageMessage().exitCodeList().entrySet().stream()
                        .map(code -> code.getKey().strip() + ":" + flat(code.getValue())).toList()),
                node.runnable(),
                switch (interaction) {
                    case PLAIN -> null;
                    case CI_ONLY -> "ci";
                    default -> interaction.name().toLowerCase(Locale.ROOT);
                },
                input == Input.NONE ? null : input.name().toLowerCase(Locale.ROOT),
                TuiCommands.effectOf(object) == Effect.READ,
                none(Stream.concat(spec.positionalParameters().stream(), spec.options().stream())
                        .filter(arg -> !arg.hidden() && !(arg instanceof OptionSpec o && (o.usageHelp() || o.versionHelp())))
                        .map(arg -> arg(arg, spec, node)).toList()),
                none(commands));
    }

    private static Arg arg(ArgSpec arg, CommandSpec spec, CommandNode node) {
        OptionSpec option = arg instanceof OptionSpec o ? o : null;
        String name = option != null ? option.longestName() : ((PositionalParamSpec) arg).paramLabel();
        OptionRow row = node.rows().stream().filter(r -> r.name().equals(name)).findFirst().orElseThrow();
        assertThat(arg.interactive()).as("%s: the Go screen gives a secret on stdin, never at a prompt", name).isFalse();
        assertThat(row.flag()).as("%s: a boolean takes no value", name).isEqualTo(option != null && arg.arity().max() == 0);
        Lists lists = row.completed() ? SOURCES.get(row.completionSource()) : null;
        assertThat(row.completed()).as("%s: SOURCES has its source", name).isEqualTo(lists != null);
        return new Arg(name, option == null ? null : List.of(option.names()), row.flag() ? null : arg.paramLabel(),
                flat(String.join(" ", arg.renderedDescription())), type(arg.type()), arg.required(),
                name.equals(NEEDED) && SOURCES.values().stream().anyMatch(source -> spec.qualifiedName().equals("qits " + source.command())),
                arg.isMultiValue(),
                option != null && option.scopeType() == CommandLine.ScopeType.INHERIT, arg.defaultValue(),
                none(row.choices()), lists == null ? null : lists.command(), lists == null ? null : lists.column());
    }

    private static String type(Class<?> type) {
        return switch (type.getSimpleName()) {
            case "boolean", "Boolean" -> "boolean";
            case "int", "Integer", "long", "Long" -> "integer";
            case "double", "Double" -> "number";
            default -> "string";
        };
    }

    private static List<String> lines(String[] texts) {
        return Arrays.stream(texts).filter(text -> text != null)
                .flatMap(text -> Arrays.stream(formatted(text).split("\\R", -1))).toList();
    }

    /** As picocli prints it. */
    private static String formatted(String text) {
        try {
            return String.format(Locale.ROOT, text);
        } catch (IllegalFormatException notAFormat) {
            return text;
        }
    }

    private static String flat(String text) {
        return String.join(" ", lines(new String[] {text})).replaceAll("\\s+", " ").strip();
    }

    private static <T> List<T> none(List<T> list) {
        return list.isEmpty() ? null : list;
    }

    private static String none(String text) {
        return text.isEmpty() ? null : text;
    }
}
