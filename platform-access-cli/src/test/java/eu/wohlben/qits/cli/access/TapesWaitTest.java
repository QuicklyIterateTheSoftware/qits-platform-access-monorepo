package eu.wohlben.qits.cli.access;

import eu.wohlben.qits.cli.tui.TuiApp;
import eu.wohlben.qits.cli.tui.model.CommandNode;
import eu.wohlben.qits.cli.tui.run.CommandRunner;
import eu.wohlben.qits.cli.tui.screen.Frame;
import eu.wohlben.qits.cli.tui.screen.Glyphs;
import eu.wohlben.qits.cli.tui.screen.Key;
import org.jline.utils.AttributedString;
import org.junit.jupiter.api.DynamicTest;
import org.junit.jupiter.api.TestFactory;
import picocli.CommandLine;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import java.util.stream.Stream;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * Every {@code *-tui.tape}'s keys, played against the real command tree's screen without vhs, up to
 * its first run ({@code Ctrl+R}) or option filter: each {@code Wait+Screen} regex must match the screen at that
 * point. vhs waits 60 s and fails the cli-tapes step on a wait that never matches; this finds the
 * same miss in {@code mvn verify}. A filter that also keeps an earlier command (dns's text appears
 * in the deployments group's description) leaves the cursor on that command, which is what this
 * catches (qits-3268). A run, an option's choices and what follows need the fake platform and stay
 * vhs's.
 */
class TapesWaitTest {

    private static final Pattern TYPE = Pattern.compile("^Type \"(.*)\"$");
    private static final Pattern DOWN = Pattern.compile("^Down(?: (\\d+))?$");
    private static final Pattern WAIT_SCREEN = Pattern.compile("^Wait\\+Screen /(.*)/$");

    /** About what vhs's 930 x 504 terminal at font size 14 holds. */
    private static final int WIDTH = 110;
    private static final int HEIGHT = 30;

    @TestFactory
    Stream<DynamicTest> everyWaitMatchesTheScreenItWaitsFor() throws IOException {
        Path tapes = TapesCoverageTest.repositoryRoot().resolve("tapes");
        List<Path> tuiTapes;
        try (var files = Files.list(tapes)) {
            tuiTapes = files.filter(f -> f.getFileName().toString().endsWith("-tui.tape")).sorted().toList();
        }
        assertThat(tuiTapes).isNotEmpty();
        return tuiTapes.stream().map(tape -> DynamicTest.dynamicTest(tape.getFileName().toString(), () -> play(tape)));
    }

    private static void play(Path tape) throws IOException {
        CommandNode root = CommandNode.of(QitsCommandLine.withTui(new CommandLine(new AccessCli())).getCommandSpec());
        TuiApp app = new TuiApp(root, "qits tui", new CommandRunner("/bin/true"));
        Frame frame = new Frame(Glyphs.UNICODE);
        boolean started = false;
        boolean inTui = false;
        List<String> lines = Files.readAllLines(tape);
        for (int i = 0; i < lines.size(); i++) {
            String line = lines.get(i).trim();
            String at = tape.getFileName() + ":" + (i + 1);
            if (!inTui) {
                // The Enter after `Type "qits tui"` is the shell's: the screen starts at the next wait.
                started = started || line.equals("Type \"qits tui\"");
                inTui = started && line.startsWith("Wait+Screen");
                continue;
            }
            // A run, the end, or an option: an option's choices may come from the platform's
            // completion sources, which only the fake platform answers.
            if (line.startsWith("Ctrl+") || line.equals("Type \"q\"") || line.startsWith("Type \"/--")) {
                return;
            }
            Matcher type = TYPE.matcher(line);
            Matcher down = DOWN.matcher(line);
            Matcher wait = WAIT_SCREEN.matcher(line);
            if (type.matches()) {
                type.group(1).chars().forEach(ch -> app.key(Key.character((char) ch)));
            } else if (down.matches()) {
                int times = down.group(1) == null ? 1 : Integer.parseInt(down.group(1));
                for (int n = 0; n < times; n++) {
                    app.key(Key.of(Key.Kind.DOWN));
                }
            } else if (line.equals("Enter")) {
                app.key(Key.of(Key.Kind.ENTER));
            } else if (line.equals("Escape")) {
                app.key(Key.of(Key.Kind.ESCAPE));
            } else if (wait.matches()) {
                String screen = String.join("\n", frame.render(app.view(), WIDTH, HEIGHT).stream()
                        .map(AttributedString::toString).toList());
                assertThat(Pattern.compile(wait.group(1)).matcher(screen).find())
                        .as("%s waits for /%s/, but the screen is:%n%s", at, wait.group(1), screen).isTrue();
            }
        }
        assertThat(inTui).as(tape + " never starts qits tui").isTrue();
    }
}
