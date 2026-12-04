package eu.wohlben.qits.cli.access.report;

import java.io.IOException;
import java.io.UncheckedIOException;
import java.net.URISyntaxException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import java.util.Optional;
import java.util.stream.Stream;

/**
 * The fixture tree under {@code src/test/resources/report/tree}: a maven module whose surefire and
 * failsafe reports are real output of surefire 3.5.4 on JUnit 6 (a pass, a failure, an error, a
 * timeout, a skip, a nested class, a failing {@code @BeforeAll}, an invalid JUnit 4 class and a
 * failing integration test under {@code src/it/java}), with its {@code <properties>} blocks taken
 * out; and the JUnit XML vitest 4.1 wrote for two specs (a failure, a timeout, a skip, a spec that
 * did not load). Kept as {@code target.fixture}, because {@code target/} is ignored by git, and laid
 * out here under its real name.
 */
final class Fixtures {

    static final String COMMIT = "0123456789abcdef0123456789abcdef01234567";
    static final RepositoryRef REPOSITORY = new RepositoryRef("8f1c2d3e-0000-4000-8000-000000000001", "qits-fx-service");

    private Fixtures() {
    }

    /** Where vitest ran when it wrote the coverage tree's {@code coverage-final.json}; the copy puts the root there. */
    static final String VITEST_ROOT = "/builds/qits-fx-app";

    /** The fixture tree, copied to {@code into}, with {@code target.fixture} named {@code target}. */
    static Path tree(Path into) {
        return tree("tree", into);
    }

    /**
     * The coverage tree: an Angular project's {@code coverage/<project>/coverage-final.json}, real
     * output of vitest 4.1's v8 provider for {@code src/app/ledger.ts} (partly tested) and
     * {@code src/app/clock.ts} (never), with its absolute paths pointed at {@code into}.
     */
    static Path coverageTree(Path into) {
        return tree("coverage-tree", into);
    }

    /**
     * The Go tree: module {@code example.test/qits-fx-go} ({@code go.mod.fixture}, named {@code go.mod}
     * on copy so no Go tooling takes this repository for a module), with real gotestsum 1.13 and
     * {@code go test -coverprofile} output of go 1.25 in {@code .qits-reports}: package {@code ledger}
     * (a pass, a failing subtest and so its failing parent, a passing subtest, a skip), {@code clock}
     * (a panic) and {@code broken} (does not build). The panic's paths point at {@code /builds/qits-fx-go}.
     */
    static Path goTree(Path into) {
        return tree("go-tree", into);
    }

    private static Path tree(String name, Path into) {
        Path source;
        try {
            source = Path.of(Fixtures.class.getResource("/report/" + name).toURI());
        } catch (URISyntaxException impossible) {
            throw new IllegalStateException(impossible);
        }
        try (Stream<Path> all = Files.walk(source)) {
            for (Path from : all.toList()) {
                Path to = into.resolve(source.relativize(from).toString().replace("target.fixture", "target")
                        .replace("go.mod.fixture", "go.mod"));
                if (Files.isDirectory(from)) {
                    Files.createDirectories(to);
                } else if (from.getFileName().toString().equals("coverage-final.json")) {
                    Files.writeString(to, Files.readString(from).replace(VITEST_ROOT,
                            into.toAbsolutePath().normalize().toString()));
                } else {
                    Files.copy(from, to);
                }
            }
        } catch (IOException e) {
            throw new UncheckedIOException(e);
        }
        return into;
    }

    static StepContext step(Path root) {
        return step(root, 0, Optional.empty());
    }

    static StepContext step(Path root, int exitCode, Optional<Baseline> baseline) {
        return new StepContext(root, "run-1", 2, REPOSITORY, COMMIT, exitCode, baseline, ChangedLines.unavailable(),
                TestCaseLocators.registered());
    }

    static List<String> paths(StepContext step, List<Path> files) {
        return files.stream().map(step::relative).toList();
    }
}
