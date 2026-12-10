package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.cli.access.FakeIdp;
import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.FakeTime;
import eu.wohlben.qits.cli.access.TestCli;
import eu.wohlben.qits.cli.access.idp.TokenClient;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.release.ReleaseContract;
import eu.wohlben.qits.cli.access.session.Session;
import eu.wohlben.qits.cli.access.session.SessionFile;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import java.time.Duration;
import java.time.Instant;
import java.util.HashMap;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * {@code qits release-request shadow list|summary|show|step-log} against a fake qits-release (qits-3548),
 * answering with qits-release's own recordings, the golden masters {@link ReleaseContract} binds the pact to
 * (qits-3669).
 */
class ReleaseShadowCommandsTest {

    private static final Instant T0 = Instant.parse("2026-12-08T17:00:00Z");
    private static final ObjectMapper JSON = new ObjectMapper();
    private static final String QITS = "8f1c2d3e-0000-4000-8000-000000000001";
    private static final String REPO = "00000000-0000-4000-8000-000000000002";
    private static final String MIRROR = "00000000-0000-4000-8000-000000000011";
    private static final String PAIRS = "/release/api/shadow/requests";
    private static final String SUMMARY = "/release/api/shadow/summary";
    private static final String REQUEST = "/release/api/repositories/" + REPO + "/release-requests/" + MIRROR;

    @TempDir
    Path home;

    private FakeIdp idp;
    private FakePlatform platform;
    private FakeTime time;
    private final Map<String, String> env = new HashMap<>();

    record Result(int exit, String out, String err) {
    }

    @BeforeEach
    void start() throws Exception {
        idp = new FakeIdp();
        platform = new FakePlatform();
        time = new FakeTime(T0);
        env.put("XDG_CONFIG_HOME", home.toString());
        env.put("QITS_PROJECTS_URL", platform.url());
        env.put("QITS_GITHOST_URL", platform.url());
        env.put("QITS_RELEASE_URL", platform.url());
        new SessionFile(home.resolve("qits")).write(new Session(idp.url(), "qits-cli", FakeIdp.SECRET + "access-0",
                T0.plus(Duration.ofMinutes(10)), idp.issueRefreshToken(), T0.plus(Duration.ofDays(30))));
        platform.answer("GET", "/projects/api/projects", """
                {"entries":[{"project":{"id":"%s","name":"qits platform","slug":"qits","description":"d","dns":null}}]}
                """.formatted(QITS));
        platform.answer("GET", "/githost/api/projects/" + QITS + "/repositories", """
                {"entries":[{"repository":{"id":"%s","name":"contract-suite-app","archetype":"APP","component":"contract",
                  "projectId":"%s"},"declared":true}],
                 "wrapper":{"repositoryId":"w"}}
                """.formatted(REPO, QITS));
    }

    @AfterEach
    void stop() {
        platform.close();
        idp.close();
    }

    private static String recorded(String state, String operationId) {
        return ReleaseContract.MASTERS.body(state, operationId);
    }

    private Result run(String... args) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        CliContext context = new CliContext(Map.copyOf(env), InputStream.nullInputStream(),
                new PrintStream(out, true, StandardCharsets.UTF_8), new PrintStream(err, true, StandardCharsets.UTF_8),
                time, time, TokenClient::new, stop -> { });
        int exit = TestCli.execute(context, args);
        Result result = new Result(exit, out.toString(StandardCharsets.UTF_8), err.toString(StandardCharsets.UTF_8));
        assertThat(result.out() + result.err()).doesNotContain(FakeIdp.SECRET);
        return result;
    }

    @Test
    void listIsTheWholeRunWithoutARepositoryAndNeedsNoProject() {
        platform.answer("GET", PAIRS, recorded(ReleaseContract.RUN_GREEN, "listShadowPairs"));

        Result r = run("release-request", "shadow", "list");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out().lines().findFirst().orElseThrow()).startsWith("REPOSITORY")
                .contains("QITS-RELEASE", "BUILD", "SAME");
        assertThat(r.out()).contains("contract-suite-app-rr-1", "csa-rr-1", "GREEN", "500s", "310s", "yes");
        assertThat(platform.requests("GET", PAIRS).getFirst().query()).isNull();
    }

    @Test
    void listOfOneRepositoryAsksByItsIdAndShowsADifferentVerdict() {
        platform.answer("GET", PAIRS, recorded(ReleaseContract.FAILED, "listShadowPairs"));

        Result r = run("release-request", "--project", "qits", "--repository", "contract-suite-app", "shadow", "list",
                "--limit", "5");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("RED", "240s", "NO");
        assertThat(platform.requests("GET", PAIRS).getFirst().query()).isEqualTo("repoId=" + REPO + "&limit=5");
    }

    @Test
    void listRefusesALimitOutOfRangeAndSaysWhenThereIsNoPair() {
        assertThat(run("release-request", "shadow", "list", "--limit", "0").exit()).isEqualTo(2);
        platform.answer("GET", PAIRS, "{\"pairs\":[]}");

        Result r = run("release-request", "shadow", "list");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("No mirrored release request in the shadow run yet.");
    }

    @Test
    void summaryPrintsTheCountsAndEachFlowsTimes() {
        platform.answer("GET", SUMMARY, recorded(ReleaseContract.GREEN, "getShadowSummary"));

        Result r = run("release-request", "shadow", "summary");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("pairs", "sameVerdict", "releaseFirst", "FLOW", "java", "qits-release", "310s");
    }

    @Test
    void showFindsTheMirrorByTheJavaRequestsNameAndPrintsTheCheckout() throws Exception {
        platform.answer("GET", PAIRS, recorded(ReleaseContract.GREEN, "listShadowPairs"));
        platform.answer("GET", REQUEST, recorded(ReleaseContract.GREEN, "getReleaseRequest"));

        Result r = run("release-request", "--project", "qits", "--repository", "contract-suite-app", "shadow", "show",
                "--request", "CONTRACT-SUITE-APP-RR-1");

        assertThat(r.exit()).as(r.err()).isZero();
        // A green verdict has no reason (null): the line ends at the time, with no empty parenthesis.
        assertThat(r.out()).contains("csa-rr-1", "READY",
                        "GREEN on 0000000000000000000000000000000000000003, ", "GATE", "Approval",
                "rel-csa-rr-1 HELD", "00000000-0000-4000-8000-000000000001", "WORKTREE", "ticket/qits-12",
                "STEP", "npm test", "2048 MB")
                .doesNotContain("()", "(null)");
        // The lookup is the pacted read: the repository's pairs, with no limit.
        assertThat(platform.requests("GET", PAIRS).getFirst().query()).isEqualTo("repoId=" + REPO);

        Result json = run("release-request", "--project", "qits", "--repository", "contract-suite-app", "shadow", "show",
                "--request", MIRROR, "-o", "json");
        assertThat(JSON.readTree(json.out()).path("request").path("id").asText()).isEqualTo(MIRROR);
        // A whole uuid needs no lookup.
        assertThat(platform.requests("GET", PAIRS)).hasSize(1);
    }

    @Test
    void showRefusesARequestTheRunDoesNotHave() {
        platform.answer("GET", PAIRS, recorded(ReleaseContract.GREEN, "listShadowPairs"));

        Result r = run("release-request", "--project", "qits", "--repository", "contract-suite-app", "shadow", "show",
                "--request", "csa-rr-9");

        assertThat(r.exit()).isEqualTo(2);
        assertThat(r.err()).contains("has no request 'csa-rr-9'", "shadow list");
    }

    @Test
    void stepLogPrintsThePageAndNamesTheNextOneWhenThereIsMore() {
        String log = REQUEST + "/steps/104/log";
        platform.answer("GET", PAIRS, recorded(ReleaseContract.FAILED, "listShadowPairs"));
        platform.answer("GET", log, recorded(ReleaseContract.FAILED, "getReleaseRequestStepLog"));

        Result r = run("release-request", "--project", "qits", "--repository", "contract-suite-app", "shadow",
                "step-log", "--request", "csa-rr-1", "--step", "104");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("> npm test", "Killed").doesNotContain("(more:");
        assertThat(platform.requests("GET", log).getFirst().query()).isNull();

        platform.answer("GET", log, """
                {"stepRunId":104,"text":"2026-12-08T16:53:01Z \\u001b[31mred\\u001b[0m\\n","truncated":true,
                 "next":"2026-12-08T16:53:01Z","source":"LEASE"}""");
        Result more = run("release-request", "--project", "qits", "--repository", "contract-suite-app", "shadow",
                "step-log", "--request", MIRROR, "--step", "104", "--after", "2026-12-08T16:50:00Z");
        assertThat(more.exit()).as(more.err()).isZero();
        assertThat(more.out()).contains("red", "(more: --after 2026-12-08T16:53:01Z)").doesNotContain("\u001b");
        assertThat(platform.requests("GET", log).getLast().query()).isEqualTo("after=2026-12-08T16%3A50%3A00Z");
    }
}
