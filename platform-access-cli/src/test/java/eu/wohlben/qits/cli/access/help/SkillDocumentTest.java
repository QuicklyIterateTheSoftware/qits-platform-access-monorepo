package eu.wohlben.qits.cli.access.help;

import eu.wohlben.qits.cli.access.AccessCli;
import eu.wohlben.qits.cli.access.QitsCommandLine;
import org.junit.jupiter.api.Test;
import picocli.CommandLine;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.Callable;
import java.util.regex.Pattern;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * SKILL.md at the repository root is the commands' help, rendered. This test renders it again and
 * fails when the committed file differs, so a help change and its SKILL.md travel in one commit.
 * With {@code -Dqits.skill.update=true} it writes the file first, the way the services'
 * OpenApiSchemaExportTest writes docs/openapi.yml.
 */
class SkillDocumentTest {

    /**
     * SKILL.md at the REPOSITORY root, resolved one directory up from this module's basedir.
     *
     * <p>The reactor split of 2026-09-17 moved the module's basedir under the repository root — the
     * sources went to {@code platform-access-cli/}, and surefire runs a module in its own basedir —
     * and SKILL.md deliberately did not follow. It is the repository's user-facing surface: README
     * and AGENTS.md name it at the top, and it is the file a person copies into
     * {@code ~/.claude/skills/qits/}. A reader should find it there, not two directories down.
     *
     * <p>One constant for both the read and the {@code -Dqits.skill.update=true} write, so the two
     * cannot drift onto different files — a write that landed on a module-local copy would make
     * this test pass against a file nobody ships. The path is deterministic: surefire's working
     * directory is always this module's basedir, from the root reactor and from {@code -pl} alike.
     */
    private static final Path COMMITTED = Path.of("..", "SKILL.md");
    private static final String REGENERATE = "SKILL.md differs from the commands' help. Write it again with "
            + "`./mvnw test -Dtest=SkillDocumentTest -Dqits.skill.update=true` "
            + "(or `platform-access-cli/target/qits help skill > SKILL.md`), "
            + "read the diff, and commit it with the help change.";

    /** The binary's tree: the library's commands with {@code qits tui} in its place. */
    private static String rendered() {
        return SkillDocument.render(QitsCommandLine.withTui(new CommandLine(new AccessCli())).getCommandSpec());
    }

    @Test
    void theCommittedSkillIsTheHelp() throws IOException {
        String rendered = rendered();
        if (Boolean.getBoolean("qits.skill.update")) {
            Files.writeString(COMMITTED, rendered, StandardCharsets.UTF_8);
        }
        String committed = Files.exists(COMMITTED) ? Files.readString(COMMITTED, StandardCharsets.UTF_8) : "";
        assertThat(committed).as(REGENERATE).isEqualTo(rendered);
    }

    /** docs/commands.md (qits-4629) has one line for each command that runs; the hidden help and Go's own `mcp` are not checked. */
    @Test
    void theCommandsListHasEveryCommandOnce() throws IOException {
        List<String> runnable = new ArrayList<>();
        collect(QitsCommandLine.withTui(new CommandLine(new AccessCli())), runnable);
        List<String> listed = Pattern.compile("^\\| `([^`]+)` \\|", Pattern.MULTILINE)
                .matcher(Files.readString(Path.of("..", "docs", "commands.md"), StandardCharsets.UTF_8))
                .results().map(row -> row.group(1))
                .filter(name -> !name.startsWith("help ") && !name.equals("mcp")).toList();
        assertThat(listed).as("docs/commands.md: one line per command").containsExactlyInAnyOrderElementsOf(runnable);
    }

    private static void collect(CommandLine command, List<String> runnable) {
        if (command.getCommand() instanceof Callable) {
            runnable.add(command.getCommandSpec().qualifiedName().substring("qits ".length()));
        }
        command.getSubcommands().values().stream().filter(sub -> !sub.getCommandSpec().usageMessage().hidden())
                .forEach(sub -> collect(sub, runnable));
    }

    @Test
    void theSkillIsStableAsciiAndLeavesTheHiddenCommandOut() {
        String rendered = rendered();

        assertThat(rendered()).isEqualTo(rendered);
        assertThat(rendered.chars()).as("ASCII only, so every terminal and locale prints the same bytes")
                .allMatch(c -> c < 128);
        assertThat(rendered).startsWith("---\nname: qits\ndescription: \"Use for any work on the qits platform from a "
                + "terminal:");
        assertThat(rendered).contains("\n## Platform rules\n").contains("\n## qits release-request join\n")
                .contains("| `--request <id>` | Required. ").contains("\n### Exit codes\n")
                .doesNotContain("## qits help").doesNotContain("`-h, --help`").doesNotContain("\r");
    }
}
