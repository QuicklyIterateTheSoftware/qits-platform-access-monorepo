package eu.wohlben.qits.cli.access.report.contracts;

import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.assertj.core.groups.Tuple.tuple;

/**
 * A Go provider test's verification report: Pact-JVM's JSON shape, written by the test itself as
 * {@code go-<provider>.json}, since pact-go v2 writes none.
 */
class PactGoVerificationReportParserTest {

    private static final String DIRECTORY = ".qits-reports/pact-verification/";
    private static final String REPORT = DIRECTORY + "go-qits-fx-service.json";

    @TempDir
    Path root;

    private final PactGoVerificationReportParser parser = new PactGoVerificationReportParser();

    @Test
    void goReportsAndPactJvmReportsShareTheDirectoryButNotTheirFiles() {
        ContractFixtures.copy("contracts/pact-verification/qits-projects-service.json", root,
                DIRECTORY + "qits-projects-service.json");
        ContractFixtures.copy("contracts/pact-verification/qits-projects-service.json", root, REPORT);

        assertThat(parser.discover(root)).containsExactly(root.resolve(REPORT));
        assertThat(new PactJvmVerificationReportParser().discover(root))
                .containsExactly(root.resolve(DIRECTORY + "qits-projects-service.json"));
    }

    @Test
    void eachInteractionCarriesItsResult() throws IOException {
        Path file = root.resolve(REPORT);
        Files.createDirectories(file.getParent());
        Files.writeString(file, """
                {"provider": {"name": "qits-fx-service"},
                 "execution": [
                  {"consumer": {"name": "qits-landing-app"},
                   "interactions": [{"interaction": {"type": "Synchronous/HTTP", "description": "list ledgers",
                       "providerStates": [{"name": "a ledger exists"}],
                       "request": {"method": "GET", "path": "/fx/api/ledgers"},
                       "response": {"status": 200}},
                     "verification": {"result": "OK"}}]},
                  {"consumer": {"name": "qits-landing-app"},
                   "interactions": [{"interaction": {"type": "Synchronous/HTTP", "description": "delete a ledger",
                       "request": {"method": "DELETE", "path": "/fx/api/ledgers/1"},
                       "response": {"status": 204}},
                     "verification": {"result": "failed"}}]}]}
                """);

        ContractFile parsed = parser.parse(file, ContractFixtures.step(root));

        assertThat(parsed.source()).isEqualTo(new ContractSource("go", "pact-go", REPORT, "pact-jvm-json-report"));
        assertThat(parsed.side()).isEqualTo(ContractFile.PROVIDER);
        assertThat(parsed.pacts()).extracting(PactEntry::role, PactEntry::consumer, PactEntry::provider)
                .containsExactly(tuple("PROVIDER", "qits-landing-app", "qits-fx-service"));
        List<InteractionEntry> interactions = parsed.pacts().getFirst().interactions();
        assertThat(interactions).extracting(InteractionEntry::description, InteractionEntry::method,
                        InteractionEntry::path, InteractionEntry::status, InteractionEntry::verified)
                .containsExactly(tuple("list ledgers", "GET", "/fx/api/ledgers", 200, "OK"),
                        tuple("delete a ledger", "DELETE", "/fx/api/ledgers/1", 204, "FAILED"));
        assertThat(interactions.getFirst().providerStates()).containsExactly("a ledger exists");
    }

    @Test
    void aFileThatIsNotAReportIsRefused() throws IOException {
        Path file = root.resolve(REPORT);
        Files.createDirectories(file.getParent());
        Files.writeString(file, "{\"provider\": {\"name\": \"x\"}}");

        assertThatThrownBy(() -> parser.parse(file, ContractFixtures.step(root))).isInstanceOf(IOException.class);
    }
}
