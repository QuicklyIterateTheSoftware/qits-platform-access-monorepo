package eu.wohlben.qits.cli.access.report.locate;

import eu.wohlben.qits.cli.access.report.LineRange;
import eu.wohlben.qits.cli.access.report.RepositoryRef;
import eu.wohlben.qits.cli.access.report.TestCoordinates;
import org.junit.jupiter.api.Test;

import java.nio.file.Path;
import java.util.Optional;

import static org.assertj.core.api.Assertions.assertThat;

/** Go tests located in {@code src/test/resources/report/locate/go}. */
class GoTestCaseLocatorTest {

    private static final Path ROOT = JUnitTestCaseLocatorTest.fixtures();

    private final GoTestCaseLocator locator = new GoTestCaseLocator();

    @Test
    void supportsGoUnderGotestsum() {
        assertThat(locator.supports("go", "gotestsum")).isTrue();
        assertThat(locator.supports("go", "vitest")).isFalse();
        assertThat(locator.supports("java", "gotestsum")).isFalse();
    }

    @Test
    void aTestIsItsFunction() {
        assertThat(locate("TestTable")).contains(new LineRange(22, 29));
    }

    @Test
    void bracesInLiteralsAndCommentsDoNotCount() {
        assertThat(locate("TestBraces")).contains(new LineRange(15, 20));
        assertThat(locate("TestInComment")).isEmpty();
        assertThat(locate("TestInBlock")).isEmpty();
        assertThat(locate("TestInRaw")).isEmpty();
    }

    @Test
    void aMethodIsNotATest() {
        assertThat(locate("TestMethod")).isEmpty();
    }

    @Test
    void aSubtestIsItsRunCallSegmentBySegment() {
        assertThat(locate("TestNested/outer_case")).contains(new LineRange(32, 36));
        assertThat(locate("TestNested/outer_case/inner")).contains(new LineRange(33, 35));
    }

    @Test
    void aSubtestWithoutALiteralNameOrNamedTwiceStaysAtItsParent() {
        assertThat(locate("TestTable/one")).contains(new LineRange(22, 29));
        assertThat(locate("TestNested/twice#01")).contains(new LineRange(31, 39));
    }

    @Test
    void nothingForAnUnknownTestOrFile() {
        assertThat(locate("TestMissing")).isEmpty();
        assertThat(locator.locate(ROOT, coordinates("go/missing_test.go", "TestTable"))).isEmpty();
        assertThat(locator.locate(ROOT, coordinates(null, "TestTable"))).isEmpty();
    }

    @Test
    void goSpellsSpacesAsUnderscores() {
        assertThat(GoTestCaseLocator.spelled("a b\tc")).isEqualTo("a_b_c");
    }

    private Optional<LineRange> locate(String testName) {
        return locator.locate(ROOT, coordinates("go/tricky_test.go", testName));
    }

    private static TestCoordinates coordinates(String file, String testName) {
        return new TestCoordinates("go", "gotestsum", new RepositoryRef("p", "r"), "sha", file,
                "example.test/tricky", testName, null, null);
    }
}
