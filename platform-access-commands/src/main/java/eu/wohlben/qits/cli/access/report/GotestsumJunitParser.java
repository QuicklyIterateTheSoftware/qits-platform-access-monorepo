package eu.wohlben.qits.cli.access.report;

import java.io.IOException;
import java.io.UncheckedIOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.InvalidPathException;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.Optional;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import java.util.stream.Stream;

/**
 * gotestsum's JUnit XML, {@code .qits-reports/go-*.xml} at the root ({@code gotestsum
 * --junitfile .qits-reports/go-unit.xml}). gotestsum 1.13 writes a {@code <testsuite>} per package,
 * named by its import path; a case's {@code classname} is that import path too (by default), and its
 * {@code name} the test with its subtests, {@code TestX/sub_case}, spaces turned into underscores the
 * way {@code go test} names them. A parent test is listed failed beside its failing subtest, as
 * {@code go test} reports it. A package that did not build, or whose {@code TestMain} failed, is one
 * case named {@code TestMain} with an empty classname. The failure's message is always
 * {@code Failed} and its type empty; the output is the body.
 * <p>
 * The package is found on disk through the {@code go.mod} files in the tree ({@link GoModules}), and
 * the test's file is the {@code _test.go} in it that declares {@code func TestX(}.
 */
public final class GotestsumJunitParser implements ReportParser<TestFile> {

    static final String PREFIX = "go-";
    private static final String TEST_MAIN = "TestMain";

    /** A {@code t.Error}/{@code t.Fatal} line in the output: {@code     x_test.go:12: what went wrong}. */
    private static final Pattern REPORTED = Pattern.compile("(?m)^\\s+(\\S+\\.go:\\d+: .*)$");
    private static final Pattern PANIC = Pattern.compile("(?m)^panic: .*$");
    private static final Pattern BUILD_FAILED = Pattern.compile("(?m)^FAIL\\s+\\S+ \\[(build|setup) failed]$");

    @Override
    public String kind() {
        return TestResultsKind.ID;
    }

    @Override
    public String language() {
        return "go";
    }

    @Override
    public String tool() {
        return "gotestsum";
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
                return name.startsWith(PREFIX) && name.endsWith(".xml") && Files.isRegularFile(f);
            }).sorted().toList();
        } catch (IOException | UncheckedIOException unreadable) {
            return List.of();
        }
    }

    @Override
    public TestFile parse(Path file, StepContext step) throws IOException {
        Path project = file.toAbsolutePath().normalize().getParent().getParent();
        GoModules modules = null;
        int tests = 0;
        int failed = 0;
        int errored = 0;
        int skipped = 0;
        long durationMs = 0;
        List<TestResults.Failure> failures = new ArrayList<>();
        for (JunitXml.Suite suite : JunitXml.read(file)) {
            durationMs += suite.durationMs();
            for (JunitXml.Case c : suite.cases()) {
                tests++;
                switch (c.outcome()) {
                    case PASSED -> {
                        continue;
                    }
                    case SKIPPED -> {
                        skipped++;
                        continue;
                    }
                    case FAILED -> failed++;
                    case ERRORED -> errored++;
                }
                if (modules == null) {
                    modules = GoModules.under(step.root());
                }
                failures.add(failure(step, project, modules, suite, c));
            }
        }
        return new TestFile(language(), tool(), MavenTestReports.module(step, project), tests, failed, errored,
                skipped, durationMs, failures);
    }

    private TestResults.Failure failure(StepContext step, Path project, GoModules modules, JunitXml.Suite suite,
                                        JunitXml.Case c) {
        String pkg = Text.orNull(c.classname());
        if (pkg == null) {
            pkg = Text.orNull(suite.name());
        }
        String name = c.name() == null ? "" : c.name().strip();
        String body = c.body() == null ? "" : c.body();
        boolean setup = name.isEmpty() || name.equals(TEST_MAIN);
        String shape = setup ? TestResults.Shape.SETUP
                : JunitXml.namesTimeout(c.type(), c.message()) || body.contains("panic: test timed out")
                ? TestResults.Shape.TIMEOUT
                : PANIC.matcher(body).find() ? TestResults.Shape.ERROR
                : TestResults.Shape.ASSERTION;
        String testName = name.isEmpty() ? MavenTestReports.SETUP_NAME : name;
        TestCoordinates coordinates = new TestCoordinates(language(), tool(), step.repository(), step.commitSha(),
                file(step, project, modules, pkg, testName), pkg, testName, null, null);
        return new TestResults.Failure(coordinates, shape, Text.orNull(c.type()),
                Text.cap(message(body, c.message()), TestResultsKind.MESSAGE_BYTES),
                Text.cap(Text.orNull(body), TestResultsKind.STACK_TRACE_BYTES),
                c.seconds() == null ? null : JunitXml.millis(c.seconds()));
    }

    /**
     * What went wrong in one line: the first {@code t.Error}/{@code t.Fatal} line of the output, else its
     * panic, else the build failure, else what gotestsum wrote ({@code Failed}).
     */
    static String message(String body, String written) {
        for (Pattern p : List.of(REPORTED, PANIC, BUILD_FAILED)) {
            Matcher m = p.matcher(body);
            if (m.find()) {
                return (p == REPORTED ? m.group(1) : m.group()).strip();
            }
        }
        return Text.orNull(written);
    }

    /**
     * The {@code _test.go} declaring the test's top-level function, relative to the root; null when the
     * package is not in the tree, or no file, or more than one, declares it.
     */
    private static String file(StepContext step, Path project, GoModules modules, String pkg, String testName) {
        if (pkg == null) {
            return null;
        }
        Optional<Path> dir = packageDirectory(step, project, modules, pkg);
        if (dir.isEmpty()) {
            return null;
        }
        String function = testName.split("/", 2)[0];
        Pattern declaration = Pattern.compile("(?m)^func\\s+" + Pattern.quote(function) + "\\s*\\(");
        List<Path> declaring = new ArrayList<>();
        try (Stream<Path> files = Files.list(dir.get())) {
            for (Path candidate : files.filter(f -> f.getFileName().toString().endsWith("_test.go")
                    && Files.isRegularFile(f)).sorted().toList()) {
                if (Files.size(candidate) <= 1024 * 1024 && declaration.matcher(
                        Files.readString(candidate, StandardCharsets.UTF_8)).find()) {
                    declaring.add(candidate);
                }
            }
        } catch (IOException | UncheckedIOException unreadable) {
            return null;
        }
        return declaring.size() == 1 ? step.relative(declaring.getFirst()) : null;
    }

    /**
     * The package's directory under the root: by its import path through the tree's modules, or, for
     * gotestsum's {@code relative} classnames, relative to the project or the root.
     */
    static Optional<Path> packageDirectory(StepContext step, Path project, GoModules modules, String pkg) {
        Path root = step.root().toAbsolutePath().normalize();
        List<Path> candidates = new ArrayList<>();
        modules.resolve(pkg).ifPresent(candidates::add);
        try {
            candidates.add(project.resolve(pkg));
            candidates.add(root.resolve(pkg));
        } catch (InvalidPathException notAPath) {
            // Only the module's answer, if any.
        }
        for (Path candidate : candidates) {
            Path normal = candidate.toAbsolutePath().normalize();
            if (normal.startsWith(root) && Files.isDirectory(normal)) {
                return Optional.of(normal);
            }
        }
        return Optional.empty();
    }
}
