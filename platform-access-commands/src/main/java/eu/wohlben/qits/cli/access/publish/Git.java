package eu.wohlben.qits.cli.access.publish;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.concurrent.TimeUnit;

/**
 * {@code git}, run in a checkout directory, inheriting the step's environment so its
 * {@code GIT_CONFIG_GLOBAL} authenticates any git operation and nothing here knows a credential.
 * Never prompts, and never waits longer than it is given.
 */
final class Git {

    static final Duration TIMEOUT = Duration.ofSeconds(60);

    /** What git answered. {@code out} is stdout, {@code err} stderr, both as UTF-8. */
    record Result(int exit, byte[] out, String err) {

        boolean ok() {
            return exit == 0;
        }

        String text() {
            return new String(out, StandardCharsets.UTF_8);
        }
    }

    /** Git did not run, or did not finish in time. */
    static final class Failure extends Exception {
        Failure(String message) {
            super(message);
        }
    }

    private final Path directory;
    private final String executable;
    private final Duration timeout;

    Git(Path directory) {
        this(directory, "git", TIMEOUT);
    }

    /** With another executable and timeout: a test's way to run a git that is missing or fails. */
    Git(Path directory, String executable, Duration timeout) {
        this.directory = directory;
        this.executable = executable;
        this.timeout = timeout;
    }

    /** Runs {@code git <arguments>} in the directory; stdout and stderr go to files, so neither can block it. */
    Result run(String... arguments) throws Failure, InterruptedException {
        return run(Map.of(), arguments);
    }

    /** {@link #run(String...)} with {@code env} added to the inherited environment. */
    Result run(Map<String, String> env, String... arguments) throws Failure, InterruptedException {
        List<String> command = new ArrayList<>();
        command.add(executable);
        command.add("-c");
        command.add("core.quotePath=false");
        command.addAll(List.of(arguments));
        Path out = null;
        Path err = null;
        Process process = null;
        try {
            out = Files.createTempFile("qits-git-", ".out");
            err = Files.createTempFile("qits-git-", ".err");
            ProcessBuilder builder = new ProcessBuilder(command).directory(directory.toFile())
                    .redirectInput(ProcessBuilder.Redirect.from(nullDevice()))
                    .redirectOutput(out.toFile())
                    .redirectError(err.toFile());
            builder.environment().put("GIT_TERMINAL_PROMPT", "0");
            builder.environment().put("LC_ALL", "C");
            builder.environment().putAll(env);
            process = builder.start();
            if (!process.waitFor(timeout.toMillis(), TimeUnit.MILLISECONDS)) {
                throw new Failure("`git " + arguments[0] + "` did not finish within " + timeout.toSeconds()
                        + " seconds");
            }
            return new Result(process.exitValue(), Files.readAllBytes(out),
                    Files.readString(err, StandardCharsets.UTF_8).strip());
        } catch (IOException cannot) {
            throw new Failure("git could not be run: " + cannot.getMessage());
        } finally {
            if (process != null && process.isAlive()) {
                process.destroyForcibly();
            }
            delete(out);
            delete(err);
        }
    }

    private static java.io.File nullDevice() {
        return new java.io.File(System.getProperty("os.name", "").startsWith("Windows") ? "NUL" : "/dev/null");
    }

    private static void delete(Path file) {
        if (file != null) {
            try {
                Files.deleteIfExists(file);
            } catch (IOException ignored) {
                // A temporary file left behind is no reason to fail.
            }
        }
    }

    /**
     * What git said on stderr, as one line for a warning: its first {@code fatal:} or {@code error:}
     * line (the advice after it is the same every time), else its last line.
     */
    static String said(Result result) {
        String last = null;
        for (String line : result.err().split("\\R")) {
            String text = line.strip();
            if (text.startsWith("fatal:") || text.startsWith("error:")) {
                return text;
            }
            if (!text.isEmpty()) {
                last = text;
            }
        }
        return last != null ? last : "git exited " + result.exit();
    }
}
