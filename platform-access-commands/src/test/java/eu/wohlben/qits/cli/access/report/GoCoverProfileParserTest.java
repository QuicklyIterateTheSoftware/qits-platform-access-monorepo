package eu.wohlben.qits.cli.access.report;

import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.assertj.core.api.Assertions.entry;

/** {@link GoCoverProfileParser} on real go 1.25 {@code -coverprofile} output ({@link Fixtures#goTree}). */
class GoCoverProfileParserTest {

    @TempDir
    Path work;

    private final GoCoverProfileParser parser = new GoCoverProfileParser();

    @Test
    void theProfileIsFoundUnderQitsReports() throws Exception {
        Path root = Fixtures.goTree(work);
        Files.writeString(root.resolve(".qits-reports/go-cover-integration.out"), "mode: set\n");
        Files.writeString(root.resolve(".qits-reports/cover.out"), "mode: set\n");

        assertThat(Fixtures.paths(Fixtures.step(root), parser.discover(root))).containsExactly(
                ".qits-reports/go-cover-integration.out", ".qits-reports/go-cover.out");
        assertThat(parser.language()).isEqualTo("go");
        assertThat(parser.tool()).isEqualTo("go-cover");
        assertThat(parser.discover(work.resolve("ledger"))).isEmpty();
    }

    @Test
    void everyLineOfABlockIsCoverableAndCoveredWhenItRan() throws Exception {
        Path root = Fixtures.goTree(work);

        LineCoverage coverage = parser.parse(root.resolve(".qits-reports/go-cover.out"), Fixtures.step(root));

        assertThat(coverage.files()).containsOnlyKeys("ledger/ledger.go");
        assertThat(coverage.files().get("ledger/ledger.go")).containsExactly(
                entry(6, true), entry(7, true), entry(8, true), entry(9, true), entry(10, true), entry(11, true),
                entry(15, true), entry(16, true), entry(17, true), entry(18, true), entry(19, true),
                entry(23, false), entry(24, false), entry(25, false));
    }

    @Test
    void countAndAtomicModesCountAboveZeroAsCoveredAndAnEmptyBlockIsNotCoverable() throws Exception {
        Path root = Fixtures.goTree(work);
        Path file = root.resolve(".qits-reports/go-cover.out");
        Files.writeString(file, """
                mode: atomic
                example.test/qits-fx-go/ledger/ledger.go:6.33,8.28 2 7
                example.test/qits-fx-go/ledger/ledger.go:23.21,25.2 1 0
                example.test/qits-fx-go/ledger/ledger.go:30.1,31.2 0 0
                mode: atomic
                example.test/qits-fx-go/ledger/ledger.go:23.21,25.2 1 3
                """);

        LineCoverage coverage = parser.parse(file, Fixtures.step(root));

        assertThat(coverage.files().get("ledger/ledger.go")).containsExactly(
                entry(6, true), entry(7, true), entry(8, true), entry(23, true), entry(24, true), entry(25, true));
    }

    @Test
    void aFileNoModuleInTheTreeHoldsIsLeftOut() throws Exception {
        Path root = Fixtures.goTree(work);
        Path file = root.resolve(".qits-reports/go-cover.out");
        Files.writeString(file, """
                mode: set
                github.com/elsewhere/lib/x.go:1.1,2.2 1 1
                _%s/clock/clock.go:4.25,6.2 1 1
                _/elsewhere/y.go:1.1,2.2 1 1
                """.formatted(root.toAbsolutePath()));

        LineCoverage coverage = parser.parse(file, Fixtures.step(root));

        assertThat(coverage.files()).containsOnlyKeys("clock/clock.go");
        assertThat(List.copyOf(coverage.files().get("clock/clock.go").keySet())).containsExactly(4, 5, 6);
    }

    @Test
    void aFileThatIsNotAProfileThrowsSoTheKindSkipsIt() throws IOException {
        Path file = Files.createDirectories(work.resolve(".qits-reports")).resolve("go-cover.out");
        Files.writeString(file, "coverage: 80% of statements\n");

        assertThatThrownBy(() -> parser.parse(file, Fixtures.step(work))).isInstanceOf(IOException.class);
    }

    @Test
    void aBlockEndingAtTheLargestIntIsRefusedNotLoopedOver() throws Exception {
        assertRefused("example.test/qits-fx-go/ledger/ledger.go:2147483640.1,2147483647.2 1 1", "line 2 has a block");
        assertRefused("example.test/qits-fx-go/ledger/ledger.go:1.1,2147483647.2 1 1", "line 2 has a block");
        assertRefused("example.test/qits-fx-go/ledger/ledger.go:1.1,99999999999999999999999.2 1 1", "line 2 has a block");
    }

    @Test
    void aBlockThatEndsBeforeItStartsOrStartsAtZeroIsRefused() throws Exception {
        assertRefused("example.test/qits-fx-go/ledger/ledger.go:9.1,8.2 1 1", "from line 9 to 8");
        assertRefused("example.test/qits-fx-go/ledger/ledger.go:0.1,2.2 1 1", "from line 0 to 2");
    }

    @Test
    void aBlockSpanningTooManyLinesIsRefused() throws Exception {
        assertRefused("example.test/qits-fx-go/ledger/ledger.go:1.1,10001.2 1 1", "from line 1 to 10001");
    }

    @Test
    void aProfileOverTheCapsIsRefused() throws Exception {
        Path root = Fixtures.goTree(work);
        Path file = root.resolve(".qits-reports/go-cover.out");
        Files.writeString(file, """
                mode: set
                example.test/qits-fx-go/ledger/ledger.go:1.1,4.2 1 1
                example.test/qits-fx-go/clock/clock.go:1.1,4.2 1 1
                example.test/qits-fx-go/broken/broken.go:1.1,3.2 1 1
                """);
        StepContext step = Fixtures.step(root);

        assertThat(new GoCoverProfileParser(4, 11).parse(file, step).files()).hasSize(3);
        assertThatThrownBy(() -> new GoCoverProfileParser(4, 10).parse(file, step))
                .isInstanceOf(IOException.class).hasMessageContaining("more than 10 coverable lines (line 4)");
        assertThatThrownBy(() -> new GoCoverProfileParser(3, 100).parse(file, step))
                .isInstanceOf(IOException.class)
                .hasMessageContaining("more than 3 coverable lines in ledger/ledger.go (line 2)");
    }

    @Test
    void theCoverageKindWarnsAndSkipsARefusedProfile() throws Exception {
        Path root = Fixtures.goTree(work);
        Files.writeString(root.resolve(".qits-reports/go-cover.out"),
                "mode: set\nexample.test/qits-fx-go/ledger/ledger.go:2147483640.1,2147483647.2 1 1\n");
        List<String> warnings = new java.util.ArrayList<>();

        assertThat(new CoverageKind(warnings::add).collect(Fixtures.step(root),
                List.of(new GoCoverProfileParser()))).isEmpty();
        assertThat(warnings).singleElement().asString()
                .startsWith("coverage: skipped .qits-reports/go-cover.out (go-cover): ")
                .contains("line 2 has a block");
    }

    private void assertRefused(String block, String message) throws Exception {
        Path root = Files.exists(work.resolve("go.mod")) ? work : Fixtures.goTree(work);
        Path file = root.resolve(".qits-reports/go-cover.out");
        Files.writeString(file, "mode: set\n" + block + "\n");

        assertThatThrownBy(() -> parser.parse(file, Fixtures.step(root))).isInstanceOf(IOException.class)
                .hasMessageContaining(message);
    }

    @Test
    void theCoverageKindTakesIt() throws Exception {
        Path root = Fixtures.goTree(work);

        Coverage coverage = new CoverageKind(w -> { }).collect(Fixtures.step(root),
                ReportKinds.standard(w -> { }).parsersOf(CoverageKind.ID)).orElseThrow();

        assertThat(coverage.sources()).containsExactly(new Coverage.Source("go", "go-cover"));
        assertThat(coverage.total().linesCovered()).isEqualTo(11);
        assertThat(coverage.total().linesTotal()).isEqualTo(14);
    }
}
