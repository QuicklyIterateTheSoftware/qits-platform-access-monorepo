package eu.wohlben.qits.cli.access.report;

import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.nio.file.Files;
import java.nio.file.Path;

import static org.assertj.core.api.Assertions.assertThat;

/** gotestsum 1.13's JUnit XML, from the Go fixture tree ({@link Fixtures#goTree}). */
class GotestsumJunitParserTest {

    @TempDir
    Path work;

    private final GotestsumJunitParser parser = new GotestsumJunitParser();

    @Test
    void findsGoReportsAndNothingElse() throws Exception {
        Path root = Fixtures.goTree(work);
        Files.writeString(root.resolve(".qits-reports/vitest-app.xml"), "<testsuites/>");
        Files.writeString(root.resolve(".qits-reports/go-cover.out"), "mode: set\n");

        assertThat(Fixtures.paths(Fixtures.step(root), parser.discover(root)))
                .containsExactly(".qits-reports/go-unit.xml");
        assertThat(parser.discover(root.resolve("ledger"))).isEmpty();
    }

    @Test
    void countsEveryPackagesCases() throws Exception {
        TestFile file = parse();

        assertThat(file.language()).isEqualTo("go");
        assertThat(file.tool()).isEqualTo("gotestsum");
        assertThat(file.module()).isEqualTo(".");
        // TestMain of broken, TestTick, and ledger's five: the failing subtest and its parent both count.
        assertThat(file.tests()).isEqualTo(7);
        assertThat(file.failed()).isEqualTo(4);
        assertThat(file.errored()).isZero();
        assertThat(file.skipped()).isEqualTo(1);
        assertThat(file.failures()).extracting(f -> f.coordinates().testName()).containsExactly(
                "TestMain", "TestTick", "TestWithdraw/too_much", "TestWithdraw");
    }

    @Test
    void aFailingSubtestNamesItsPackageItsFileAndItsLine() throws Exception {
        TestResults.Failure failure = failure("TestWithdraw/too_much");

        assertThat(failure.coordinates().className()).isEqualTo("example.test/qits-fx-go/ledger");
        assertThat(failure.coordinates().file()).isEqualTo("ledger/ledger_test.go");
        assertThat(failure.coordinates().commitSha()).isEqualTo(Fixtures.COMMIT);
        assertThat(failure.shape()).isEqualTo(TestResults.Shape.ASSERTION);
        assertThat(failure.failureType()).isNull();
        assertThat(failure.message()).isEqualTo("ledger_test.go:19: Withdraw failed: insufficient funds");
        assertThat(failure.stackTrace()).startsWith("=== RUN   TestWithdraw/too_much");
        // The locator: the t.Run("too much", ...) call.
        assertThat(failure.coordinates().lineStart()).isEqualTo(17);
        assertThat(failure.coordinates().lineEnd()).isEqualTo(21);
    }

    @Test
    void theParentOfAFailingSubtestIsItsWholeFunction() throws Exception {
        TestResults.Failure failure = failure("TestWithdraw");

        assertThat(failure.shape()).isEqualTo(TestResults.Shape.ASSERTION);
        assertThat(failure.message()).isEqualTo("Failed");
        assertThat(failure.coordinates().lineStart()).isEqualTo(11);
        assertThat(failure.coordinates().lineEnd()).isEqualTo(22);
    }

    @Test
    void aPanicIsAnError() throws Exception {
        TestResults.Failure failure = failure("TestTick");

        assertThat(failure.shape()).isEqualTo(TestResults.Shape.ERROR);
        assertThat(failure.message()).isEqualTo("panic: assignment to entry in nil map [recovered, repanicked]");
        assertThat(failure.coordinates().file()).isEqualTo("clock/clock_test.go");
        assertThat(failure.coordinates().lineStart()).isEqualTo(5);
        assertThat(failure.coordinates().lineEnd()).isEqualTo(8);
    }

    @Test
    void aPackageThatDidNotBuildIsSetupNamedByItsSuite() throws Exception {
        TestResults.Failure failure = failure("TestMain");

        assertThat(failure.shape()).isEqualTo(TestResults.Shape.SETUP);
        assertThat(failure.coordinates().className()).isEqualTo("example.test/qits-fx-go/broken");
        assertThat(failure.coordinates().file()).isNull();
        assertThat(failure.coordinates().lineStart()).isNull();
        assertThat(failure.message()).isEqualTo("FAIL\texample.test/qits-fx-go/broken [build failed]");
    }

    @Test
    void aPackageOutsideTheTreeHasNoFile() throws Exception {
        Path root = Fixtures.goTree(work);
        Files.delete(root.resolve("go.mod"));

        TestFile file = parser.parse(root.resolve(".qits-reports/go-unit.xml"), Fixtures.step(root));

        assertThat(file.failures()).allSatisfy(f -> assertThat(f.coordinates().file()).isNull());
    }

    @Test
    void aTimeoutIsATimeout() throws Exception {
        Path root = Fixtures.goTree(work);
        Path file = root.resolve(".qits-reports/go-slow.xml");
        Files.writeString(file, """
                <testsuites><testsuite name="example.test/qits-fx-go/clock" tests="1" failures="1" time="600.0">
                <testcase classname="example.test/qits-fx-go/clock" name="TestTick" time="600.0">
                <failure message="Failed" type="">=== RUN   TestTick
                panic: test timed out after 10m0s
                </failure></testcase></testsuite></testsuites>
                """);

        TestResults.Failure failure = parser.parse(file, Fixtures.step(root)).failures().getFirst();

        assertThat(failure.shape()).isEqualTo(TestResults.Shape.TIMEOUT);
        assertThat(failure.message()).isEqualTo("panic: test timed out after 10m0s");
    }

    private TestFile parse() throws Exception {
        Path root = Fixtures.goTree(work);
        return parser.parse(root.resolve(".qits-reports/go-unit.xml"), Fixtures.step(root));
    }

    /** The failure, located the way the test-results kind locates it. */
    private TestResults.Failure failure(String testName) throws Exception {
        Path root = Fixtures.goTree(work);
        StepContext step = Fixtures.step(root);
        TestResults.Failure failure = parser.parse(root.resolve(".qits-reports/go-unit.xml"), step).failures().stream()
                .filter(f -> f.coordinates().testName().equals(testName)).findFirst().orElseThrow();
        return failure.withCoordinates(step.locators().locate(root, failure.coordinates()));
    }
}
