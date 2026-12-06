package eu.wohlben.qits.cli.access.worktree;

import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliFailure;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;

/**
 * One git process at a time, for {@code qits worktree}: {@code git -C <dir> ...} with the caller's
 * environment and no terminal prompt, its two streams kept apart. Git's own words are foreign text,
 * so whatever of them reaches a person goes through {@link SafeText#line}.
 */
final class Git {

    private final String dir;
    private final Map<String, String> env;

    Git(String dir, Map<String, String> env) {
        this.dir = dir;
        this.env = env;
    }

    /** The output, stripped. Anything but exit 0 is a failure that names the command and what git said. */
    String run(String... args) throws CliFailure, InterruptedException {
        Result result = attempt(args);
        if (result.exit() != 0) {
            throw new CliFailure(result.describe(), CliFailure.FAILED);
        }
        return result.out().strip();
    }

    /** The output, stripped, or null when git says no: a ref that is not there, a path outside any repository. */
    String ask(String... args) throws CliFailure, InterruptedException {
        Result result = attempt(args);
        return result.exit() == 0 ? result.out().strip() : null;
    }

    /** The whole answer. Only a git that cannot be started at all is a failure. */
    Result attempt(String... args) throws CliFailure, InterruptedException {
        List<String> argv = new ArrayList<>(List.of("git", "-C", dir));
        argv.addAll(List.of(args));
        ProcessBuilder builder = new ProcessBuilder(argv);
        builder.environment().putAll(env);
        // A fetch that wants a password fails and is named, rather than waiting on a prompt nobody sees.
        builder.environment().put("GIT_TERMINAL_PROMPT", "0");
        builder.redirectInput(ProcessBuilder.Redirect.from(new java.io.File("/dev/null")));
        try {
            Process process = builder.start();
            StringBuilder errors = new StringBuilder();
            Thread drain = Thread.ofPlatform().daemon().name("qits-worktree-git").start(() -> {
                try {
                    errors.append(new String(process.getErrorStream().readAllBytes(), StandardCharsets.UTF_8));
                } catch (IOException gone) {
                    // The process ended; the exit code still speaks.
                }
            });
            String out = new String(process.getInputStream().readAllBytes(), StandardCharsets.UTF_8);
            int exit = process.waitFor();
            drain.join();
            return new Result(argv, exit, out, errors.toString());
        } catch (IOException e) {
            throw new CliFailure("Cannot run git: " + SafeText.line(String.valueOf(e.getMessage())), CliFailure.FAILED);
        }
    }

    /** One git process's answer. */
    record Result(List<String> argv, int exit, String out, String err) {

        /** {@code `git ...` failed (exit code n): what git said}, on one line. */
        String describe() {
            String said = SafeText.line((out + " " + err).strip());
            return "`" + SafeText.line(String.join(" ", argv)) + "` failed (exit code " + exit + ")"
                    + (said.isEmpty() ? "" : ": " + said);
        }
    }
}
