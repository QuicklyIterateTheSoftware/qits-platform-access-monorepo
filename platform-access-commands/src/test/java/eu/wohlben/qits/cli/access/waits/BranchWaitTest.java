package eu.wohlben.qits.cli.access.waits;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.cli.access.FakeIdp;
import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.FakeTime;
import eu.wohlben.qits.cli.access.TestCli;
import eu.wohlben.qits.cli.access.idp.TokenClient;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.session.Session;
import eu.wohlben.qits.cli.access.session.SessionFile;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.CsvSource;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import java.time.Duration;
import java.time.Instant;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/** `qits wait branch …` (epic qits-1676, qits-3651) against a fake edge: the door's branch preset, and its answers. */
class BranchWaitTest {

    private static final Instant T0 = Instant.parse("2026-10-28T10:00:00Z");
    private static final ObjectMapper JSON = new ObjectMapper();
    private static final String AGENT = "a9e1c2d3-0000-4000-8000-0000000000a1";
    private static final String WAIT = "7c1e2d3f-0000-4000-8000-000000000001";
    private static final String WAITS = "/workspaces/api/agents/" + AGENT + "/waits";
    private static final String DELIVERIES = "/projects/api/branch-deliveries";
    private static final String BRANCH = "ticket/qits-123";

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
        env.put("QITS_WORKSPACES_URL", platform.url());
        env.put("QITS_PROJECTS_URL", platform.url());
        env.put("QITS_AGENT_ID", AGENT);
        new SessionFile(home.resolve("qits")).write(new Session(idp.url(), "qits-cli", FakeIdp.SECRET + "access-0",
                T0.plus(Duration.ofMinutes(10)), idp.issueRefreshToken(), T0.plus(Duration.ofDays(30))));
        platform.route("POST", WAITS, request -> answer(request, "OPEN", "JOINED", null));
    }

    /** The door's answer: the wait as stored, its label the door's unless one was sent, and where the branch stands. */
    private static FakePlatform.Answer answer(FakePlatform.Request request, String state, String subjectState,
                                              String subjectError) {
        try {
            JsonNode sent = JSON.readTree(request.body());
            var wait = JSON.createObjectNode();
            wait.put("id", WAIT);
            wait.put("agentId", AGENT);
            wait.put("label", sent.hasNonNull("label") ? sent.get("label").asText()
                    : "branch " + sent.path("branch").asText() + " " + sent.path("until").asText() + " everywhere");
            wait.putObject("selection").put("event", "BranchDeliveryChanged");
            wait.put("state", state);
            wait.put("createdAt", "2026-10-28T10:00:00Z");
            wait.put("subjectKind", "BRANCH");
            wait.put("subjectState", subjectState);
            wait.put("subjectError", subjectError);
            if (state.equals("BROKEN")) {
                wait.put("brokenReason", "branch ticket/qits-123 was WITHDRAWN");
            }
            return new FakePlatform.Answer(201, wait.toString(), Map.of());
        } catch (Exception e) {
            throw new IllegalStateException(e);
        }
    }

    @AfterEach
    void stop() {
        platform.close();
        idp.close();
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

    private JsonNode sent() throws Exception {
        List<FakePlatform.Request> posts = platform.requests("POST", WAITS);
        assertThat(posts).hasSize(1);
        return JSON.readTree(posts.getFirst().body());
    }

    // --- the body: the door composes the wait (qits-3651) ---

    @ParameterizedTest
    @CsvSource({"joined", "released", "live", "failed"})
    void theBodyIsTheBranchTheRepositoryAndTheTargetWithNoSelection(String until) throws Exception {
        Result result = run("wait", "branch", " " + BRANCH + " ", "--until", until.toUpperCase(),
                "--repository", "qits-ci-service");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(sent()).isEqualTo(JSON.readTree("""
                {"branch":"%s","repository":"qits-ci-service","until":"%s"}""".formatted(BRANCH, until)));
        assertThat(platform.requests("GET", DELIVERIES)).as("nothing is read first").isEmpty();
    }

    @Test
    void withoutARepositoryNoneIsSent() throws Exception {
        Result result = run("wait", "branch", BRANCH, "--until", "released");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(sent()).isEqualTo(JSON.readTree("""
                {"branch":"%s","until":"released"}""".formatted(BRANCH)));
    }

    @Test
    void aLabelAndATimeoutAreSentOnlyWhenGiven() throws Exception {
        Result result = run("wait", "branch", BRANCH, "--until", "joined", "--label", "my branch in", "--timeout",
                "2h");

        assertThat(result.exit()).as(result.err()).isZero();
        JsonNode sent = sent();
        assertThat(sent.path("label").asText()).isEqualTo("my branch in");
        assertThat(sent.path("timeout").asText()).isEqualTo("PT2H");
        assertThat(sent.has("selection")).isFalse();
    }

    @Test
    void projectIsDeprecatedIgnoredAndSaidSo() throws Exception {
        Result result = run("wait", "branch", BRANCH, "--until", "live", "--project", "nope", "--projects-url",
                "http://nowhere.invalid");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(result.err()).contains("--project and --projects-url are deprecated and ignored");
        assertThat(sent()).isEqualTo(JSON.readTree("""
                {"branch":"%s","until":"live"}""".formatted(BRANCH)));
        assertThat(platform.requests("GET", "/projects/api/projects")).isEmpty();
    }

    // --- the door's answer ---

    @Test
    void openSaysWhereTheBranchStandsAndEndsTheTurn() {
        Result result = run("wait", "branch", BRANCH, "--until", "live");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(result.out()).contains("Wait " + WAIT + ": OPEN")
                .contains("branch ticket/qits-123 is JOINED now; waiting until live.")
                .contains("Declared. End your turn now");
    }

    @Test
    void aFailedBranchIsOldNewsAndWaitsForItsNextOutcome() {
        platform.route("POST", WAITS, request -> answer(request, "OPEN", "FAILED", null));

        Result result = run("wait", "branch", BRANCH, "--until", "live", "--repository", "qits-ci-service");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(result.out()).contains("branch ticket/qits-123 in qits-ci-service is FAILED now; waiting for its "
                + "next outcome.").contains("Declared. End your turn now");
    }

    @Test
    void matchedIsAlreadyReachedAndExitsZeroWithoutEndingTheTurn() {
        platform.route("POST", WAITS, request -> answer(request, "MATCHED", "LIVE", null));

        Result result = run("wait", "branch", BRANCH, "--until", "live");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(result.out()).contains("Wait " + WAIT + ": MATCHED")
                .contains("branch ticket/qits-123 is already LIVE.")
                .contains("Matched already when declared: carry on, there is nothing to wait for.")
                .doesNotContain("End your turn now");
    }

    @Test
    void brokenIsAFailure() {
        platform.route("POST", WAITS, request -> answer(request, "BROKEN", "WITHDRAWN", null));

        Result result = run("wait", "branch", BRANCH, "--until", "live");

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("BROKEN").contains("was WITHDRAWN");
        assertThat(result.out()).doesNotContain("End your turn now");
    }

    @Test
    void jsonPrintsTheDoorsAnswerAsItCame() throws Exception {
        platform.route("POST", WAITS, request -> answer(request, "MATCHED", "LIVE", null));

        Result result = run("wait", "-o", "json", "branch", BRANCH, "--until", "live");

        assertThat(result.exit()).as(result.err()).isZero();
        JsonNode printed = JSON.readTree(result.out());
        assertThat(printed.path("state").asText()).isEqualTo("MATCHED");
        assertThat(printed.path("subjectState").asText()).isEqualTo("LIVE");
    }

    @Test
    void aLookupTheDoorCouldNotMakeIsSaidAndWaitedOnAnyway() {
        platform.route("POST", WAITS, request -> answer(request, "OPEN", null, "qits-projects answered 503"));

        Result result = run("wait", "branch", BRANCH, "--until", "released");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(result.err()).contains("cannot read where branch ticket/qits-123 stands (qits-projects answered "
                + "503); waiting anyway");
        assertThat(result.out()).contains("Declared. End your turn now");
    }

    // --- usage ---

    @Test
    void usageErrorsSendNothing() {
        assertThat(run("wait", "branch", BRANCH).exit()).as("no --until").isEqualTo(2);
        Result wrong = run("wait", "branch", BRANCH, "--until", "merged");
        assertThat(wrong.exit()).isEqualTo(2);
        assertThat(wrong.err()).contains("--until must be joined, released, live or failed");
        Result blank = run("wait", "branch", " ", "--until", "live");
        assertThat(blank.exit()).isEqualTo(2);
        assertThat(blank.err()).contains("Name the branch");
        assertThat(run("wait", "branch", "--until", "live").exit()).as("no branch").isEqualTo(2);
        assertThat(run("wait", "branch", BRANCH, "--until", "live", "--timeout", "soon").exit()).isEqualTo(2);
        assertThat(run("wait", "--after", "1h", "branch", BRANCH, "--until", "live").exit()).isEqualTo(2);
        env.remove("QITS_AGENT_ID");
        Result noHolder = run("wait", "branch", "feature/x", "--until", "live");
        assertThat(noHolder.exit()).as("no holder").isEqualTo(2);
        assertThat(noHolder.err()).contains("No holder: give --agent <id> or --desk <project>, or --work <item> as a "
                + "project's long-running agent.");
        assertThat(platform.requests("POST", WAITS)).isEmpty();
    }

    // --- a project's long-running agent (epic qits-2520) ---

    private static final String PROJECT_AGENT_WAITS = "/workspaces/api/project-agent/waits";

    @Test
    void aTicketBranchLeavesTheItemToTheDoorWhichHoldsTheWaitForIt() throws Exception {
        env.remove("QITS_AGENT_ID");
        platform.answer("POST", PROJECT_AGENT_WAITS, 201, """
                {"id":"%s","state":"OPEN","label":"l","work":"qits-123","selection":{"event":"BranchDeliveryChanged"}}
                """.formatted(WAIT));

        Result result = run("wait", "branch", BRANCH, "--until", "released");

        assertThat(result.exit()).as(result.err()).isZero();
        List<FakePlatform.Request> posts = platform.requests("POST", PROJECT_AGENT_WAITS);
        assertThat(posts).hasSize(1);
        JsonNode sent = JSON.readTree(posts.getFirst().body());
        assertThat(sent).isEqualTo(JSON.readTree("""
                {"branch":"%s","until":"released"}""".formatted(BRANCH)));
        assertThat(result.out()).contains("work").contains("qits-123");
    }

    @Test
    void anEpicBranchIsTheDoorsToNameAndWorkOverridesEither() throws Exception {
        env.remove("QITS_AGENT_ID");
        platform.answer("POST", PROJECT_AGENT_WAITS, 201, "{\"id\":\"" + WAIT + "\",\"state\":\"OPEN\"}");

        assertThat(run("wait", "branch", "epic/qits-2520", "--until", "live").exit()).isZero();
        assertThat(run("wait", "--work", "qits-9", "branch", BRANCH, "--until", "live").exit()).isZero();

        List<FakePlatform.Request> posts = platform.requests("POST", PROJECT_AGENT_WAITS);
        assertThat(JSON.readTree(posts.get(0).body()).has("work")).isFalse();
        assertThat(JSON.readTree(posts.get(1).body()).path("work").asText()).isEqualTo("qits-9");
    }

    @Test
    void workOfReadsTicketAndEpicBranchesOnly() {
        assertThat(BranchWait.workOf("ticket/qits-123")).isEqualTo("qits-123");
        assertThat(BranchWait.workOf("epic/qits-2520")).isEqualTo("qits-2520");
        assertThat(BranchWait.workOf("ticket/")).isNull();
        assertThat(BranchWait.workOf("ticket/qits-1/more")).isNull();
        assertThat(BranchWait.workOf("main")).isNull();
        assertThat(BranchWait.workOf("maintenance/automations/x")).isNull();
    }
}
