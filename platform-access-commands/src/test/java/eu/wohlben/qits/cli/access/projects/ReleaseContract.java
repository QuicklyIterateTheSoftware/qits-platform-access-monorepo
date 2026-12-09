package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.pact.consumer.GoldenMasters;
import eu.wohlben.qits.pact.consumer.GoldenMasters.Operation;

import java.io.ByteArrayOutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.Map;
import java.util.function.Consumer;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * <b>What {@code qits release-request shadow} asks qits-release, and why</b> (qits-3548, epic qits-3367),
 * through {@link ReleaseApi}, written to {@code pacts/qits-platform-access-monorepo_qits-release-service.json}.
 * <p>
 * The four reads the landing app's shadow pages make (getReleaseRequest, getReleaseRequestStepLog,
 * listShadowPairs, getShadowSummary), so qits-ci's pact parity between the two consumers holds.
 * <p>
 * <b>THE SERVICE PUBLISHES NO GOLDEN MASTERS YET</b>: its document is {@code docs/planned/openapi.yml}
 * until its routes have them, and its {@code .config/qits/release.yml} declares no provider. Until it
 * does, {@code src/test/resources/golden-masters-stand-in/qits-release/} stands in for {@code
 * eu.wohlben.qits:qits-release-golden-masters}, written by hand from the service's Go views ({@code
 * internal/requests/view.go}, {@code internal/checkout/views.go}, {@code internal/shadow/compare.go}) with
 * the state names, ids and values of qits-landing-app's own stand-in ({@code
 * src/testing/release-golden-masters.ts}), so both consumers name the same provider states. When the
 * service records them, pin its golden masters in the root pom, replace {@link #MASTERS} with {@code
 * CliPact.of("qits-release-service", "qits-release")}, delete the stand-in and let the recordings win.
 * <p>
 * Only what each command prints is bound, and only where the recording holds a value in every element: a
 * step's {@code detail}, a request's {@code release} and a gate's {@code detail} are null here, so the
 * commands read them where they are and no row binds them.
 */
public final class ReleaseContract {

    static final String GREEN = "a mirrored release request with a green build";
    static final String FAILED = "a mirrored release request whose build failed";

    /** The stand-in for qits-release's golden masters: see the class comment. */
    static final GoldenMasters MASTERS = GoldenMasters.at("golden-masters-stand-in/qits-release/",
            "qits-release-service", "qits-release");

    private static final CliPact BASE = new CliPact(MASTERS, Map.of(), Map.of(), List.of());

    @FunctionalInterface
    interface Call {
        void run(ReleaseApi api, Map<String, String> params, Operation recorded) throws Exception;
    }

    private static CliRow.Call api(Call call) {
        return (url, recorded) -> call.run(new ReleaseApi(new PlatformClient(Reached.CREDENTIAL), url),
                recorded.params(), recorded);
    }

    private static String printed(Consumer<PrintStream> print) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        print.accept(new PrintStream(bytes, true, StandardCharsets.UTF_8));
        return bytes.toString(StandardCharsets.UTF_8);
    }

    private static final Call ALL_PAIRS = (api, params, recorded) -> {
        JsonNode pairs = api.shadowPairs(null, null).path("pairs");
        assertThat(pairs).isNotEmpty();
        assertThat(printed(out -> ReleaseShadowCommand.printPairs(out, pairs))).startsWith("REPOSITORY")
                .contains(pairs.get(0).path("release").path("qualifiedId").asText());
    };

    private static final Call REPOSITORY_PAIRS = (api, params, recorded) -> {
        JsonNode pairs = api.shadowPairs(params.get("repoId"), null).path("pairs");
        assertThat(pairs).isNotEmpty().allSatisfy(p -> assertThat(p.path("repoId").asText()).isNotBlank());
        assertThat(printed(out -> ReleaseShadowCommand.printPairs(out, pairs))).contains("NO");
    };

    private static final Call SUMMARY = (api, params, recorded) -> {
        JsonNode summary = api.shadowSummary();
        assertThat(summary.path("pairs").asInt()).isPositive();
        assertThat(printed(out -> ReleaseShadowCommand.printSummary(out, summary))).contains("pairs", "qits-release");
    };

    private static final Call REQUEST = (api, params, recorded) -> {
        JsonNode answer = api.request(params.get("repoId"), params.get("requestId"));
        assertThat(answer.path("request").path("id").asText()).isEqualTo(params.get("requestId"));
        assertThat(printed(out -> ReleaseShadowCommand.printRequest(out, answer)))
                .contains("verdict", "GATE", "volume", "target", "WORKTREE", "STEP");
    };

    private static final Call STEP_LOG = (api, params, recorded) -> {
        JsonNode page = api.stepLog(params.get("repoId"), params.get("requestId"),
                Long.parseLong(params.get("stepRunId")), null);
        assertThat(page.path("stepRunId").asLong()).isEqualTo(Long.parseLong(params.get("stepRunId")));
        assertThat(printed(out -> ReleaseShadowCommand.printLog(out, page))).isNotBlank();
    };

    private static final List<String> PAIR = List.of("pairs[].repoId", "pairs[].repoName", "pairs[].openedAt",
            "pairs[].same", "pairs[].java.qualifiedId", "pairs[].java.verdict", "pairs[].java.secondsToVerdict",
            "pairs[].release.id", "pairs[].release.qualifiedId", "pairs[].release.state",
            "pairs[].release.buildState", "pairs[].release.verdict", "pairs[].release.secondsToVerdict");

    private static final List<String> SUMMARY_FIELDS = List.of("pairs", "bothVerdicts", "sameVerdict",
            "differentVerdict", "releaseFirst", "java.medianSecondsToVerdict", "java.meanSecondsToVerdict",
            "release.medianSecondsToVerdict", "release.meanSecondsToVerdict");

    private static final List<String> REQUEST_FIELDS = List.of("request.id", "request.qualifiedId", "request.state",
            "request.mergedSha", "request.createdAt", "request.updatedAt",
            "request.buildVerdict.sha", "request.buildVerdict.state", "request.buildVerdict.reason",
            "request.buildVerdict.updatedAt",
            "request.qualityGates[].kind", "request.qualityGates[].label", "request.qualityGates[].state",
            "checkout.volume.workKey", "checkout.volume.state", "checkout.volume.targetId",
            "checkout.volume.syncedSha", "checkout.volume.attempts",
            "checkout.worktrees[].id", "checkout.worktrees[].kind", "checkout.worktrees[].name",
            "checkout.worktrees[].branch", "checkout.worktrees[].generation", "checkout.worktrees[].sha",
            "checkout.worktrees[].state",
            "checkout.steps[].id", "checkout.steps[].worktreeId", "checkout.steps[].generation",
            "checkout.steps[].phase", "checkout.steps[].step", "checkout.steps[].state", "checkout.steps[].memoryMb",
            "checkout.steps[].targetId", "checkout.steps[].exitCode", "checkout.steps[].oomKilled",
            "checkout.steps[].startedAt", "checkout.steps[].finishedAt");

    static final List<CliRow> ROWS = List.of(
            row("qits release-request shadow list", GREEN, "listShadowPairs", "shadowPairs", ALL_PAIRS)
                    .consumes(PAIR)
                    .anyLength("pairs"),
            row("qits release-request shadow list", FAILED, "listShadowPairs", "shadowPairs", REPOSITORY_PAIRS)
                    .consumes(PAIR)
                    .anyLength("pairs"),
            row("qits release-request shadow summary", GREEN, "getShadowSummary", "shadowSummary", SUMMARY)
                    .consumes(SUMMARY_FIELDS),
            row("qits release-request shadow show", GREEN, "getReleaseRequest", "request", REQUEST)
                    .consumes(REQUEST_FIELDS)
                    .anyLength("request.qualityGates", "checkout.worktrees", "checkout.steps"),
            row("qits release-request shadow step-log", FAILED, "getReleaseRequestStepLog", "stepLog", STEP_LOG)
                    .consumes("stepRunId", "text", "truncated", "next"));

    public static final CliPact CONTRACT = BASE.client(ReleaseApi.class).rows(ROWS);

    private static CliRow row(String command, String state, String operationId, String method, Call call) {
        return CliRow.of(command, state, operationId, "ReleaseApi#" + method, api(call));
    }

    private ReleaseContract() {
    }
}
