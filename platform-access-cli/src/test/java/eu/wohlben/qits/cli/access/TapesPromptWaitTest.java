package eu.wohlben.qits.cli.access;

import org.junit.jupiter.api.Test;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * Every command a {@code *-cli.tape} types must be waited for on the screen, not on the cursor's
 * line alone (qits-3682, qits-3687). A bare {@code Wait /^\$$/} reads only the line the cursor is
 * on, and vhs types through the browser: while the shell's echo lags behind the keys, that line is
 * still the PREVIOUS command's bare prompt, the wait returns at once, and {@code Show} records the
 * old screen. QA's cli-tapes check then sees a golden that differs from the last play and rejects a
 * release request that never touched the tape.
 *
 * <p>So the first wait after every typed command's {@code Enter} must be a {@code Wait+Screen}, and
 * its regex must not match the screen as it stood before the command was echoed: the prompt the
 * wait could mistake for "done". The usual forms are the command's own echoed line followed by a
 * bare prompt ({@code (?m)^\$ <command>\s*$(?s:.*)^\$\s*$}); for output that runs past the
 * recorded screen (vhs's text frame is the buffer's first rows, so the trailing prompt is never in
 * it), the echoed line alone, with the cursor wait after it; and after a {@code clear}, a screen
 * that is nothing but the prompt ({@code ^\$\s*$}). A command typed below the recorded screen,
 * where no screen wait can see it, says so in a comment directly above its {@code Type} that
 * starts with {@value #BELOW}.
 *
 * <p>The screen is modelled, not played: each command since the last clear leaves its echoed line
 * and a line of output, then a prompt ({@code ^C$} after a {@code Ctrl+C}). No vhs, docker or
 * platform is needed; it only reads the tape files.
 */
class TapesPromptWaitTest {

    static final String BELOW = "# Below the recorded screen:";

    private static final Pattern TYPE = Pattern.compile("^Type (?:\"(.*)\"|`(.*)`)$");
    private static final Pattern WAIT_SCREEN = Pattern.compile("^Wait\\+Screen /(.*)/$");

    @Test
    void everyTypedCommandIsWaitedForOnTheScreen() throws IOException {
        Path tapes = TapesCoverageTest.repositoryRoot().resolve("tapes");
        List<Path> cliTapes;
        try (var files = Files.list(tapes)) {
            cliTapes = files.filter(f -> f.getFileName().toString().endsWith("-cli.tape")).sorted().toList();
        }
        assertThat(cliTapes).as("no *-cli.tape found under tapes/").isNotEmpty();
        List<String> violations = new ArrayList<>();
        for (Path tape : cliTapes) {
            violations.addAll(violationsIn(tape.getFileName().toString(), Files.readAllLines(tape)));
        }
        assertThat(violations).as("a command's first wait must be a Wait+Screen that the screen before it "
                + "cannot match, never a bare `Wait /^\\$$/` that finds the previous prompt (qits-3687)").isEmpty();
    }

    @Test
    void theBareCursorWaitIsCaught() {
        // tapes/egress-cli.tape before qits-3682: the -o json frame could show the table.
        List<String> before = List.of(
                "Hide",
                "Type \"unset PROMPT_COMMAND; export PS1='$ '; clear\"",
                "Enter",
                "Wait+Screen /^\\$\\s*$/",
                "Type \"qits egress grants list\"",
                "Enter",
                "Wait /^\\$$/",
                "Show");
        assertThat(violationsIn("old.tape", before)).containsExactly(
                "old.tape:5 `qits egress grants list` is waited for with `Wait /^\\$$/`");
    }

    @Test
    void aScreenWaitThePreviousScreenAlreadyMatchesIsCaught() {
        List<String> repeated = List.of(
                "Type \"unset PROMPT_COMMAND; export PS1='$ '; clear\"",
                "Enter",
                "Wait+Screen /^\\$\\s*$/",
                "Type \"echo $?\"",
                "Enter",
                "Wait+Screen /(?m)^\\$ echo \\$\\?\\s*$(?s:.*)^\\$\\s*$/",
                "Type \"echo $?\"",
                "Enter",
                "Wait+Screen /(?m)^\\$ echo \\$\\?\\s*$(?s:.*)^\\$\\s*$/",
                "Type \"clear\"",
                "Enter",
                "Wait+Screen /^\\$\\s*$/",
                "Type \"clear\"",
                "Enter",
                "Wait+Screen /^\\$\\s*$/");
        assertThat(violationsIn("repeated.tape", repeated)).containsExactly(
                "repeated.tape:7 `echo $?`'s Wait+Screen already matches the screen before it",
                "repeated.tape:13 `clear`'s Wait+Screen already matches the screen before it");
    }

    static List<String> violationsIn(String name, List<String> lines) {
        List<String> violations = new ArrayList<>();
        List<String> screen = new ArrayList<>();
        String prompt = "bash-5.2$";
        String comment = null;
        for (int i = 0; i < lines.size(); i++) {
            String line = lines.get(i).trim();
            if (line.equals("Ctrl+C")) {
                screen.add("<output>");
                prompt = "^C$";
            }
            Matcher type = TYPE.matcher(line);
            if (type.matches()) {
                String command = type.group(1) != null ? type.group(1) : type.group(2);
                String at = name + ":" + (i + 1) + " `" + command + "`";
                String wait = firstWaitAfter(lines, i);
                List<String> before = new ArrayList<>(screen);
                before.add(prompt);
                Matcher screenWait = WAIT_SCREEN.matcher(wait);
                if (screenWait.matches()) {
                    if (Pattern.compile(screenWait.group(1)).matcher(String.join("\n", before)).find()) {
                        violations.add(at + "'s Wait+Screen already matches the screen before it");
                    }
                } else if (comment == null || !comment.startsWith(BELOW)) {
                    violations.add(at + " is waited for with `" + wait + "`");
                }
                if (command.equals("clear") || command.endsWith("; clear")) {
                    screen.clear();
                } else {
                    screen.add(prompt + " " + command);
                    screen.add("<output>");
                }
                prompt = "$";
            }
            // The comment block directly above a line, by its first line.
            if (!line.startsWith("#")) {
                comment = null;
            } else if (comment == null) {
                comment = line;
            }
        }
        return violations;
    }

    /** The first wait after the command's {@code Enter}; anything else first is no wait at all. */
    private static String firstWaitAfter(List<String> lines, int typeLine) {
        for (int j = typeLine + 1; j < lines.size(); j++) {
            String line = lines.get(j).trim();
            if (line.isEmpty() || line.startsWith("#") || line.equals("Enter")) {
                continue;
            }
            return line.startsWith("Wait") ? line : "no wait (" + line + ")";
        }
        return "no wait";
    }
}
