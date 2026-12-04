package eu.wohlben.qits.cli.access.report;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.UncheckedIOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.InvalidPathException;
import java.nio.file.Path;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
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
 */
public final class GoCoverProfileParser implements ReportParser<LineCoverage> {

    static final String FILE = "go-cover.out";
    private static final String PREFIX = "go-cover-";

    private static final Pattern BLOCK = Pattern.compile("^(.+\\.go):(\\d+)\\.\\d+,(\\d+)\\.\\d+ (\\d+) (\\d+)$");
    private static final Pattern MODE = Pattern.compile("^mode: (set|count|atomic)$");

    /** A block spanning more lines than this is not a block: the profile is broken there. */
    private static final int MAX_BLOCK_LINES = 100_000;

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
        try (BufferedReader lines = Files.newBufferedReader(file, StandardCharsets.UTF_8)) {
            String line;
            while ((line = lines.readLine()) != null) {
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
                Optional<String> path = paths.computeIfAbsent(block.group(1), p -> relative(step, modules, p));
                int start = Integer.parseInt(block.group(2));
                int end = Integer.parseInt(block.group(3));
                if (path.isEmpty() || Long.parseLong(block.group(4)) == 0 || start <= 0 || end < start
                        || end - start > MAX_BLOCK_LINES) {
                    continue;
                }
                boolean covered = !block.group(5).equals("0");
                for (int n = start; n <= end; n++) {
                    coverage.line(path.get(), n, covered);
                }
            }
        } catch (NumberFormatException tooLarge) {
            throw new IOException("not a Go coverage profile: " + tooLarge.getMessage(), tooLarge);
        }
        if (!sawMode) {
            throw new IOException("not a Go coverage profile: no mode line");
        }
        return coverage;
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
