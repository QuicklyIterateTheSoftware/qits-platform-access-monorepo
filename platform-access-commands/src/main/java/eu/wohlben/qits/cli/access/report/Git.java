package eu.wohlben.qits.cli.access.report;

import java.io.BufferedInputStream;
import java.io.EOFException;
import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.ArrayList;
import java.util.Collection;
import java.util.List;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.TimeUnit;

/**
 * {@code git}, run in the step's tree, as the step itself would run it: the step's environment is
 * inherited, so its {@code GIT_CONFIG_GLOBAL} authenticates a fetch to the git host and nothing here
 * knows a credential. Never prompts, and never waits longer than it is given.
 * <p>
 * Public for the kinds in the subpackages ({@code screenshots} reads trees and blobs with it); the
 * baseline's tag still comes only from {@link BaselineTag}.
 */
public final class Git {

    /** What one git command may take, a fetch included. The whole submit has 120 seconds. */
    public static final Duration TIMEOUT = Duration.ofSeconds(60);

    /** What git answered. {@code out} is stdout, {@code err} stderr, both as UTF-8. */
    public record Result(int exit, byte[] out, String err) {

        public boolean ok() {
            return exit == 0;
        }

        public String text() {
            return new String(out, StandardCharsets.UTF_8);
        }
    }

    /** Git did not run, or did not finish in time. */
    public static final class Failure extends Exception {
        public Failure(String message) {
            super(message);
        }
    }

    private final Path directory;
    private final String executable;
    private final Duration timeout;

    public Git(Path directory) {
        this(directory, "git", TIMEOUT);
    }

    /** With another executable and timeout: a test's way to run a git that is missing or fails. */
    public Git(Path directory, String executable, Duration timeout) {
        this.directory = directory;
        this.executable = executable;
        this.timeout = timeout;
    }

    /** Runs {@code git <arguments>} in the directory; stdout and stderr go to files, so neither can block it. */
    public Result run(String... arguments) throws Failure, InterruptedException {
        return run(java.util.Map.of(), arguments);
    }

    /** {@link #run(String...)} with {@code env} added to the inherited environment (a scratch {@code GIT_INDEX_FILE}). */
    public Result run(java.util.Map<String, String> env, String... arguments) throws Failure, InterruptedException {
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

    /** One object of {@link #catFileBatch}, read from the stream while it is open. */
    @FunctionalInterface
    public interface ObjectReader {
        /**
         * @param object the name asked for
         * @param size   its size in bytes
         * @param bytes  exactly its bytes; what the reader leaves unread is skipped
         */
        void read(String object, long size, InputStream bytes) throws IOException;
    }

    /**
     * Each of {@code objects} through one {@code git cat-file --batch}, streamed to {@code reader} one
     * object at a time and never held whole: a baseline tree is thousands of images, hundreds of
     * megabytes. A name git does not have is skipped. Never longer than the timeout in all.
     */
    public void catFileBatch(Collection<String> objects, ObjectReader reader) throws Failure, InterruptedException {
        if (objects.isEmpty()) {
            return;
        }
        Path in = null;
        Path err = null;
        Process process = null;
        try {
            in = Files.createTempFile("qits-git-", ".in");
            err = Files.createTempFile("qits-git-", ".err");
            Files.write(in, (String.join("\n", objects) + "\n").getBytes(StandardCharsets.UTF_8));
            ProcessBuilder builder = new ProcessBuilder(executable, "-c", "core.quotePath=false", "cat-file",
                    "--batch").directory(directory.toFile())
                    .redirectInput(in.toFile())
                    .redirectError(err.toFile());
            builder.environment().put("GIT_TERMINAL_PROMPT", "0");
            builder.environment().put("LC_ALL", "C");
            process = builder.start();
            Process started = process;
            CompletableFuture.delayedExecutor(timeout.toMillis(), TimeUnit.MILLISECONDS)
                    .execute(started::destroyForcibly);
            try (InputStream out = new BufferedInputStream(process.getInputStream())) {
                String header;
                while ((header = line(out)) != null) {
                    String[] parts = header.split(" ");
                    if (parts.length != 3) {
                        continue; // "<name> missing"
                    }
                    long size = Long.parseLong(parts[2]);
                    Bounded bytes = new Bounded(out, size);
                    reader.read(parts[0], size, bytes);
                    bytes.skipRest();
                    out.read(); // the line feed after the contents
                }
            }
            if (!process.waitFor(timeout.toMillis(), TimeUnit.MILLISECONDS) || started.exitValue() != 0) {
                String said = Files.readString(err, StandardCharsets.UTF_8).strip();
                throw new Failure("`git cat-file --batch` failed"
                        + (said.isEmpty() ? " or did not finish within " + timeout.toSeconds() + " seconds"
                        : ": " + said.lines().findFirst().orElse(said)));
            }
        } catch (IOException | NumberFormatException cannot) {
            throw new Failure("`git cat-file --batch` could not be read: " + cannot.getMessage());
        } finally {
            if (process != null && process.isAlive()) {
                process.destroyForcibly();
            }
            delete(in);
            delete(err);
        }
    }

    /** One LF-ended line, or null at the end of the stream. */
    private static String line(InputStream in) throws IOException {
        java.io.ByteArrayOutputStream line = new java.io.ByteArrayOutputStream();
        int b;
        while ((b = in.read()) != -1 && b != '\n') {
            line.write(b);
        }
        return b == -1 && line.size() == 0 ? null : line.toString(StandardCharsets.UTF_8);
    }

    /** At most {@code remaining} bytes of the batch stream: one object's contents. */
    private static final class Bounded extends InputStream {
        private final InputStream in;
        private long remaining;

        Bounded(InputStream in, long remaining) {
            this.in = in;
            this.remaining = remaining;
        }

        @Override
        public int read() throws IOException {
            if (remaining <= 0) {
                return -1;
            }
            int b = in.read();
            if (b == -1) {
                throw new EOFException("the object ended early");
            }
            remaining--;
            return b;
        }

        @Override
        public int read(byte[] buffer, int offset, int length) throws IOException {
            if (remaining <= 0) {
                return -1;
            }
            int read = in.read(buffer, offset, (int) Math.min(length, remaining));
            if (read == -1) {
                throw new EOFException("the object ended early");
            }
            remaining -= read;
            return read;
        }

        void skipRest() throws IOException {
            byte[] buffer = new byte[8192];
            while (read(buffer, 0, buffer.length) != -1) {
                // drained
            }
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
                // A temporary file left behind is no reason to fail a report.
            }
        }
    }

    /**
     * What git said on stderr, as one line for a warning: its first {@code fatal:} or {@code error:}
     * line (the advice after it is the same every time), else its last line.
     */
    public static String said(Result result) {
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
