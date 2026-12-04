package eu.wohlben.qits.cli.access.report.contracts;

import eu.wohlben.qits.cli.access.report.ReportParser;
import eu.wohlben.qits.cli.access.report.StepContext;

import java.io.IOException;
import java.nio.file.Path;
import java.util.List;

/**
 * The provider side for a Go service: the pacts a pact-go v2 provider test verified, from
 * {@code .qits-reports/pact-verification/go-<provider>.json}.
 *
 * <p>pact-go v2 (2.9.1) writes no report of its own: {@code Verifier.VerifyProvider} gives back only
 * an error, and libpact_ffi's JSON result ({@code pactffi_verifier_json}) stays inside it, unexported,
 * and names only the interactions that failed. So the Go provider test writes the report itself, in
 * the shape Pact-JVM's {@code JsonReporter} writes ({@link PactJvmVerificationReportParser}), which is
 * what a reader of either side already knows:
 *
 * <pre>{@code
 * {"provider": {"name": "qits-foo-service"},
 *  "execution": [
 *    {"consumer": {"name": "qits-landing-app"},
 *     "interactions": [
 *       {"interaction": { ...the interaction as the pact file holds it... },
 *        "verification": {"result": "OK"}}]}]}
 * }</pre>
 *
 * One execution per interaction or per consumer, as the test likes; the interaction copied from the
 * pact file it verified; {@code result} {@code OK} when that interaction passed and anything else
 * (Pact-JVM writes {@code failed}) when it did not. A test learns each interaction's result by
 * verifying it on its own ({@code VerifyRequest.FilterDescription}), since pact-go reports only the
 * whole run's. The {@code go-} prefix keeps the file apart from Pact-JVM's {@code <provider>.json}
 * in the same directory.
 */
public final class PactGoVerificationReportParser implements ReportParser<ContractFile> {

    static final String PREFIX = "go-";

    @Override
    public String kind() {
        return ContractsReportKind.ID;
    }

    @Override
    public String language() {
        return "go";
    }

    @Override
    public String tool() {
        return "pact-go";
    }

    @Override
    public List<Path> discover(Path root) {
        return PactFileParser.jsonFiles(root.resolve(PactJvmVerificationReportParser.DIRECTORY)).stream()
                .filter(f -> f.getFileName().toString().startsWith(PREFIX))
                .toList();
    }

    @Override
    public ContractFile parse(Path file, StepContext step) throws IOException {
        return PactJvmVerificationReportParser.read(file, step, language(), tool());
    }
}
