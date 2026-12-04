package eu.wohlben.qits.cli.access.report;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.UncheckedIOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.InvalidPathException;
import java.nio.file.Path;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.NavigableMap;
import java.util.Optional;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import java.util.stream.Stream;

/**
 * Go's coverage profile, {@code .qits-reports/go-cover.out} ({@code go test -coverprofile=...}), or
 * one of several, {@code .qits-reports/go-cover-*.out}. A {@code mode: set|count|atomic} line, then
 * one line per block: {@code <import path>/<file>.go:<line>.<col>,<line>.<col> <statements> <count>}.
 * A line is coverable when a block with a statement spans it, and covered when any such block ran
 * (its count is above zero, whatever the mode). The file is named by its import path, which the
 * tree's {@code go.mod} files turn into a path under the root ({@link GoModules}); a file no module
 * in the tree holds is left out.
 * <p>
 * The profile is written by the code the run builds, so it is not trusted: a block whose lines are
 * not in {@code 1..}{@link #MAX_LINE}, that ends before it starts or spans more than
 * {@link #MAX_BLOCK_LINES}, and a profile with more coverable lines than the caps allow (per file and
 * in all), are refused. The coverage kind then skips the file with a warning that names the line.
 */
public final class GoCoverProfileParser implements ReportParser<LineCoverage> {

    static final String FILE = "go-cover.out";
    private static final String PREFIX = "go-cover-";

    private static final Pattern BLOCK = Pattern.compile("^(.+\\.go):(\\d+)\\.\\d+,(\\d+)\\.\\d+ (\\d+) (\\d+)$");
    private static final Pattern MODE = Pattern.compile("^mode: (set|count|atomic)$");

    /** No Go source file has a line beyond this. */
    static final int MAX_LINE = 1_000_000;
    /** A block spanning more lines than this is not a block: the profile is broken there. */
    static final int MAX_BLOCK_LINES = 10_000;
    /** Coverable lines one file may have. */
    static final int MAX_LINES_PER_FILE = 200_000;
    /** Coverable lines the whole profile may have. */
    static final int MAX_LINES_TOTAL = 2_000_000;

    private final int maxLinesPerFile;
    private final int maxLinesTotal;

    public GoCoverProfileParser() {
        this(MAX_LINES_PER_FILE, MAX_LINES_TOTAL);
    }

    /** With other caps, for a test. */
    GoCoverProfileParser(int maxLinesPerFile, int maxLinesTotal) {
        this.maxLinesPerFile = maxLinesPerFile;
        this.maxLinesTotal = maxLinesTotal;
    }

    @Override
    public String kind() {
        return CoverageKind.ID;
    }

    @Override
    public String language() {
        return "go";
    }

    @Override
    public String tool() {
        return "go-cover";
    }

    @Override
    public List<Path> discover(Path root) {
        Path reports = root.resolve(VitestJunitParser.REPORTS);
        if (!Files.isDirectory(reports)) {
            return List.of();
        }
        try (Stream<Path> files = Files.list(reports)) {
            return files.filter(f -> {
                String name = f.getFileName().toString();
                return (name.equals(FILE) || name.startsWith(PREFIX) && name.endsWith(".out"))
                        && Files.isRegularFile(f);
            }).sorted().toList();
        } catch (IOException | UncheckedIOException unreadable) {
            return List.of();
        }
    }

    @Override
    public LineCoverage parse(Path file, StepContext step) throws IOException {
        GoModules modules = GoModules.under(step.root());
        LineCoverage coverage = LineCoverage.of(language(), tool());
        Map<String, Optional<String>> paths = new HashMap<>();
        boolean sawMode = false;
        long total = 0;
        int number = 0;
        try (BufferedReader lines = Files.newBufferedReader(file, StandardCharsets.UTF_8)) {
            String line;
            while ((line = lines.readLine()) != null) {
                number++;
                line = line.strip();
                if (line.isEmpty()) {
                    continue;
                }
                if (line.startsWith("mode:")) {
                    // Profiles of several runs, concatenated, repeat it.
                    if (!MODE.matcher(line).matches()) {
                        throw new IOException("not a Go coverage profile: unknown " + line);
                    }
                    sawMode = true;
                    continue;
                }
                if (!sawMode) {
                    throw new IOException("not a Go coverage profile: no mode line first");
                }
                Matcher block = BLOCK.matcher(line);
                if (!block.matches()) {
                    continue;
                }
                long start = number(block.group(2));
                long end = number(block.group(3));
                if (start < 1 || end > MAX_LINE || end < start || end - start >= MAX_BLOCK_LINES) {
                    throw new IOException("not a Go coverage profile: line " + number + " has a block from line "
                            + block.group(2) + " to " + block.group(3));
                }
                Optional<String> path = paths.computeIfAbsent(block.group(1), p -> relative(step, modules, p));
                if (path.isEmpty() || block.group(4).matches("0+")) {
                    continue;
                }
                boolean covered = !block.group(5).matches("0+");
                int before = coverage.files().getOrDefault(path.get(), EMPTY).size();
                for (int n = (int) start; n <= (int) end; n++) {
                    coverage.line(path.get(), n, covered);
                }
                int after = coverage.files().get(path.get()).size();
                total += after - before;
                if (after > maxLinesPerFile) {
                    throw new IOException("not a Go coverage profile: more than " + maxLinesPerFile
                            + " coverable lines in " + path.get() + " (line " + number + ")");
                }
                if (total > maxLinesTotal) {
                    throw new IOException("not a Go coverage profile: more than " + maxLinesTotal
                            + " coverable lines (line " + number + ")");
                }
            }
        }
        if (!sawMode) {
            throw new IOException("not a Go coverage profile: no mode line");
        }
        return coverage;
    }

    private static final NavigableMap<Integer, Boolean> EMPTY = Collections.emptyNavigableMap();

    /** A line number as the profile wrote it; one too long for a long is out of range all the same. */
    private static long number(String digits) {
        return digits.length() > 18 ? Long.MAX_VALUE : Long.parseLong(digits);
    }

    /**
     * The file under the root: by its import path, or, as {@code go test} writes a file outside any
     * module, an absolute path ({@code _/abs/dir/file.go}). Empty when it is not in the tree.
     */
    private static Optional<String> relative(StepContext step, GoModules modules, String name) {
        Optional<Path> resolved = modules.resolve(name);
        if (resolved.isEmpty() && (name.startsWith("_/") || name.startsWith("/"))) {
            try {
                resolved = Optional.of(Path.of(name.startsWith("_") ? name.substring(1) : name));
            } catch (InvalidPathException notAPath) {
                return Optional.empty();
            }
        }
        Path root = step.root().toAbsolutePath().normalize();
        return resolved.map(p -> p.toAbsolutePath().normalize()).filter(p -> p.startsWith(root) && !p.equals(root))
                .map(step::relative);
    }
}
