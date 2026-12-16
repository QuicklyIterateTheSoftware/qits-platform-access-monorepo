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

/** `qits wait …` as an agent types it, in this process, against a fake edge (workspaces and projects). */
class WaitCommandsTest {

    private static final Instant T0 = Instant.parse("2026-10-10T10:00:00Z");
    private static final ObjectMapper JSON = new ObjectMapper();
    private static final String AGENT = "a9e1c2d3-0000-4000-8000-0000000000a1";
    private static final String OTHER_AGENT = "b9e1c2d3-0000-4000-8000-0000000000b2";
    private static final String WAIT = "7c1e2d3f-0000-4000-8000-000000000001";
    private static final String REQUEST = "4f2a91c0-1d2e-4c3b-9a8f-0123456789ab";
    private static final String ENTITY = "45a14f8e-f550-45bb-a117-6b34d8c472e3";
    private static final String PROJECT = "c9e1c2d3-0000-4000-8000-0000000000c3";
    private static final String WAITS = "/workspaces/api/agents/" + AGENT + "/waits";
    private static final String DESK_WAITS = "/workspaces/api/desks/" + PROJECT + "/waits";
    private static final char ESC = 0x1B;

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
        // The service answers with the wait it stored: the selection as sent, and its own fields.
        platform.route("POST", WAITS, request -> {
            try {
                JsonNode sent = JSON.readTree(request.body());
                var wait = JSON.createObjectNode();
                wait.put("id", WAIT);
                wait.put("agentId", AGENT);
                wait.set("label", sent.path("label").isMissingNode() ? null : sent.get("label"));
                wait.set("selection", sent.get("selection"));
                wait.put("state", "OPEN");
                wait.put("createdAt", "2026-10-10T10:00:00Z");
                if (sent.has("timeout")) {
                    wait.put("expiresAt", "2026-10-10T12:00:00Z");
                }
                return new FakePlatform.Answer(201, wait.toString(), Map.of());
            } catch (Exception e) {
                throw new IllegalStateException(e);
            }
        });
        platform.answer("GET", "/projects/api/work/qits-123", """
                {"id":"%s","archetype":"TICKET","qualifiedId":"qits-123","status":"IMPLEMENTING","title":"t"}
                """.formatted(ENTITY));
        platform.answer("GET", "/projects/api/work/qits-456", """
                {"id":"%s","archetype":"ISSUE","qualifiedId":"qits-456","status":"OPEN","title":"i"}
                """.formatted(ISSUE));
        platform.answer("GET", "/projects/api/work/archetypes", REGISTRY);
        platform.answer("GET", "/projects/api/projects", """
                {"entries":[{"project":{"id":"%s","name":"qits platform","slug":"qits","description":"d","dns":null}}]}
                """.formatted(PROJECT));
        // The service answers the same shape on the desk door as it does on the agent one.
        platform.route("POST", DESK_WAITS, request -> {
            try {
                JsonNode sent = JSON.readTree(request.body());
                var wait = JSON.createObjectNode();
                wait.put("id", WAIT);
                wait.put("projectId", PROJECT);
                wait.set("label", sent.path("label").isMissingNode() ? null : sent.get("label"));
                wait.set("selection", sent.get("selection"));
                wait.put("state", "OPEN");
                wait.put("createdAt", "2026-10-10T10:00:00Z");
                return new FakePlatform.Answer(201, wait.toString(), Map.of());
            } catch (Exception e) {
                throw new IllegalStateException(e);
            }
        });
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
        assertThat(posts.getFirst().contentType()).startsWith("application/json");
        assertThat(posts.getFirst().authorization()).startsWith("Bearer ");
        return JSON.readTree(posts.getFirst().body());
    }

    // --- the generic form ---

    @Test
    void theGenericFormSendsTheSelectionTheTimeoutAndTheLabel() throws Exception {
        Result result = run("wait", "--event", "BuildFailed", "--when", "repoName=qits-ci-service branch^=release/",
                "--when", "triggerEventId? !phase", "--timeout", "2h", "--label", "main to break");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(sent()).isEqualTo(JSON.readTree("""
                {"label":"main to break",
                 "selection":{"event":"BuildFailed","when":[
                   [{"path":"repoName","op":"exact","value":"qits-ci-service"},
                    {"path":"branch","op":"prefix","value":"release/"}],
                   [{"path":"triggerEventId","op":"exists","value":true},{"path":"phase","op":"exists","value":false}]]},
                 "timeout":"PT2H"}
                """));
        assertThat(result.out()).contains("Wait " + WAIT + ": OPEN")
                .contains("event    BuildFailed")
                .contains("when     repoName=qits-ci-service branch^=release/")
                .contains("or       triggerEventId? !phase")
                .contains("expires")
                .contains("End your turn now");
    }

    /** {@code qits wait --event X} with {@code count} groups, {@code --when a=1} to {@code --when a=<count>}. */
    private static String[] groups(int count) {
        List<String> args = new java.util.ArrayList<>(List.of("wait", "--event", "X"));
        for (int i = 1; i <= count; i++) {
            args.add("--when");
            args.add("a=" + i);
        }
        return args.toArray(String[]::new);
    }

    @Test
    void sixteenGroupsAreSentAsGiven() throws Exception {
        Result result = run(groups(16));

        assertThat(result.exit()).as(result.err()).isZero();
        JsonNode when = sent().path("selection").path("when");
        assertThat(when.size()).isEqualTo(16);
        assertThat(when.get(15).get(0).path("value").asText()).isEqualTo("16");
    }

    @Test
    void withoutATimeoutOrALabelNeitherIsSent() throws Exception {
        Result result = run("wait", "--event", "BuildFailed", "--when", "repoName=x");

        assertThat(result.exit()).as(result.err()).isZero();
        JsonNode body = sent();
        assertThat(body.has("timeout")).isFalse();
        assertThat(body.has("label")).isFalse();
    }

    @Test
    void withoutAWhenEveryEventOfTheNameFits() throws Exception {
        Result result = run("wait", "--event", "SCMRelease");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(sent()).isEqualTo(JSON.readTree("{\"selection\":{\"event\":\"SCMRelease\",\"when\":[]}}"));
    }

    @Test
    void agentOverridesTheEnvironment() {
        platform.answer("POST", "/workspaces/api/agents/" + OTHER_AGENT + "/waits", 201, "{\"id\":\"w\",\"state\":\"OPEN\"}");

        Result result = run("wait", "--agent", OTHER_AGENT, "--event", "BuildFailed", "--when", "repoName=x");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(platform.requests("POST", "/workspaces/api/agents/" + OTHER_AGENT + "/waits")).hasSize(1);
        assertThat(platform.requests("POST", WAITS)).isEmpty();
    }

    // --- the desk holder (qits-1618) ---

    @Test
    void deskByIdSendsToTheDeskDoor() {
        Result result = run("wait", "--desk", PROJECT, "--event", "BuildFailed", "--when", "repoName=x");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(platform.requests("POST", DESK_WAITS)).hasSize(1);
        assertThat(platform.requests("POST", WAITS)).isEmpty();
    }

    @Test
    void deskAcceptsASlugOrName() {
        assertThat(run("wait", "--desk", "qits", "--event", "BuildFailed", "--when", "repoName=x").exit()).isZero();
        assertThat(platform.requests("POST", DESK_WAITS)).hasSize(1);

        assertThat(run("wait", "--desk", "qits platform", "--event", "BuildFailed", "--when", "repoName=x").exit())
                .isZero();
        assertThat(platform.requests("POST", DESK_WAITS)).hasSize(2);
    }

    @Test
    void deskOverridesTheAgentEnvironment() {
        Result result = run("wait", "--desk", PROJECT, "--event", "BuildFailed", "--when", "repoName=x");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(platform.requests("POST", WAITS)).isEmpty();
    }

    @Test
    void theDeskEnvironmentIsUsedAsGivenWithNoLookup() {
        env.remove("QITS_AGENT_ID");
        env.put("QITS_DESK_PROJECT", PROJECT);

        Result result = run("wait", "--event", "BuildFailed", "--when", "repoName=x");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(platform.requests("POST", DESK_WAITS)).hasSize(1);
        assertThat(platform.requests("GET", "/projects/api/projects")).isEmpty();
    }

    @Test
    void agentAndDeskAreMutuallyExclusive() {
        Result result = run("wait", "--agent", AGENT, "--desk", PROJECT, "--event", "BuildFailed", "--when", "repoName=x");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("--agent and --desk are mutually exclusive");
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void withNoHolderAtAllItNamesAllFour() {
        env.remove("QITS_AGENT_ID");

        Result result = run("wait", "--event", "BuildFailed", "--when", "repoName=x");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("--agent").contains("--desk").contains("QITS_AGENT_ID")
                .contains("QITS_DESK_PROJECT");
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void listAndCancelUseTheDeskHolderToo() {
        platform.answer("GET", DESK_WAITS, "[]");
        assertThat(run("wait", "--desk", PROJECT, "list").out()).contains("No waits.");

        platform.answer("DELETE", DESK_WAITS + "/" + WAIT, 204, "");
        Result cancel = run("wait", "--desk", PROJECT, "cancel", WAIT);
        assertThat(cancel.exit()).as(cancel.err()).isZero();
        assertThat(platform.requests("DELETE", DESK_WAITS + "/" + WAIT)).hasSize(1);
    }

    @Test
    void jsonPrintsTheServicesAnswer() throws Exception {
        Result result = run("wait", "--event", "BuildFailed", "--when", "repoName=x", "-o", "json");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(JSON.readTree(result.out()).path("id").asText()).isEqualTo(WAIT);
        assertThat(result.out()).doesNotContain("End your turn");
    }

    // --- usage errors: exit 2, and nothing sent ---

    @Test
    void withoutAnAgentItRefusesWithExitTwo() {
        env.remove("QITS_AGENT_ID");

        Result result = run("wait", "--event", "BuildFailed", "--when", "repoName=x");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("QITS_AGENT_ID").contains("--agent");
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void usageErrorsSendNothing() {
        assertThat(run("wait").err()).contains("--event").contains("--after").contains("--until");
        assertThat(run("wait", "--event", "BuildFailed", "--when", "a^=\"\"").err()).contains("empty prefix");
        assertThat(run("wait", "--event", "E".repeat(129)).err()).contains("not an event name");
        assertThat(run(groups(17)).err()).contains("There are 17 --when groups; the most is 16");
        assertThat(run("wait", "--event", "Build Failed", "--when", "a=b").err()).contains("not an event name");
        assertThat(run("wait", "--event", "BuildFailed", "--when", "a==b").err()).contains("--when: 'a==b'");
        assertThat(run("wait", "--event", "BuildFailed", "--when", "a=b", "--timeout", "soon").err())
                .contains("--timeout");
        assertThat(run("wait", "--event", "BuildFailed", "--when", "a=b", "-o", "yaml").err()).contains("--output");
        for (String[] args : List.of(new String[] {"wait"}, new String[] {"wait", "--event", "BuildFailed", "--when", "1a=b"},
                new String[] {"wait", "--event", "X", "--when", "a==b"},
                new String[] {"wait", "release-request", "4f2a91c0"},
                new String[] {"wait", "work", "qits-123"},
                new String[] {"wait", "list", "--state", "DONE"})) {
            assertThat(run(args).exit()).as(String.join(" ", args)).isEqualTo(2);
        }
        assertThat(platform.requests).isEmpty();
    }

    // --- timers (qits-2309) ---

    @Test
    void afterSendsATimerWithNoSelection() throws Exception {
        Result result = run("wait", "--after", "2h", "--label", "sweep cancelled runs");

        assertThat(result.exit()).as(result.err()).isZero();
        JsonNode body = sent();
        assertThat(body).isEqualTo(JSON.readTree("{\"label\":\"sweep cancelled runs\",\"timeout\":\"PT2H\"}"));
        assertThat(body.has("selection")).isFalse();
        assertThat(result.out()).contains("Wait " + WAIT + ": OPEN").contains("event    timer").contains("expires")
                .doesNotContain("  when ").contains("End your turn now: you get a new turn when the time comes.");
    }

    @Test
    void afterIsHeldToTheCeilingByThePlatformAsTimeoutIs() throws Exception {
        assertThat(run("wait", "--after", "25h").exit()).isZero();
        assertThat(sent()).isEqualTo(JSON.readTree("{\"timeout\":\"PT25H\"}"));
    }

    @Test
    void untilSendsTheTimeLeftFromNow() throws Exception {
        Result result = run("wait", "--until", "2026-10-10T13:05:00Z", "--label", "03:00 GC run");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(sent()).isEqualTo(JSON.readTree("{\"label\":\"03:00 GC run\",\"timeout\":\"PT3H5M\"}"));
    }

    @Test
    void untilTakesAnOffsetAndRoundsUpToWholeSeconds() throws Exception {
        assertThat(WaitCommand.untilTimeout("2026-10-10T14:05:00+01:00", time)).isEqualTo("PT3H5M");
        assertThat(WaitCommand.untilTimeout("2026-10-10T10:00:00.001Z", time)).isEqualTo("PT1S");
        assertThat(WaitCommand.untilTimeout("2026-10-10T10:00:01.5Z", time)).isEqualTo("PT2S");
        assertThat(WaitCommand.untilTimeout(" 2026-10-11T10:00:00Z ", time)).as("exactly 24h").isEqualTo("PT24H");
    }

    @Test
    void untilInThePastOrOverADayAwayIsRefused() {
        Result past = run("wait", "--until", "2026-10-10T09:59:59Z");
        assertThat(past.exit()).isEqualTo(2);
        assertThat(past.err()).contains("--until 2026-10-10T09:59:59Z is not in the future");
        assertThat(run("wait", "--until", "2026-10-10T10:00:00Z").exit()).as("now").isEqualTo(2);
        Result far = run("wait", "--until", "2026-10-11T10:00:01Z");
        assertThat(far.exit()).isEqualTo(2);
        assertThat(far.err()).contains("is more than 24h away");
        Result local = run("wait", "--until", "2026-10-10T12:00:00");
        assertThat(local.exit()).isEqualTo(2);
        assertThat(local.err()).contains("is not an instant").contains("with a zone");
        assertThat(run("wait", "--until", "tomorrow").exit()).isEqualTo(2);
        Result unreadable = run("wait", "--after", "soon");
        assertThat(unreadable.exit()).isEqualTo(2);
        assertThat(unreadable.err()).contains("--after 'soon' is not a duration");
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void aTimerTakesNoSelectionNoTimeoutAndNotBoth() {
        Result both = run("wait", "--after", "2h", "--until", "2026-10-10T12:00:00Z");
        assertThat(both.exit()).isEqualTo(2);
        assertThat(both.err()).contains("--after and --until are mutually exclusive");
        Result event = run("wait", "--after", "2h", "--event", "BuildFailed");
        assertThat(event.exit()).isEqualTo(2);
        assertThat(event.err()).contains("--after declares a timer, which takes no --event");
        Result when = run("wait", "--until", "2026-10-10T12:00:00Z", "--when", "a=b");
        assertThat(when.exit()).isEqualTo(2);
        assertThat(when.err()).contains("--until declares a timer, which takes no --when");
        Result timeout = run("wait", "--after", "2h", "--timeout", "3h");
        assertThat(timeout.exit()).isEqualTo(2);
        assertThat(timeout.err()).contains("--after declares a timer, which takes no --timeout");
        for (String[] args : List.of(new String[] {"wait", "--until", "2026-10-10T12:00:00Z", "--event", "X"},
                new String[] {"wait", "--after", "2h", "--when", "a=b"},
                new String[] {"wait", "--until", "2026-10-10T12:00:00Z", "--timeout", "1h"})) {
            assertThat(run(args).exit()).as(String.join(" ", args)).isEqualTo(2);
        }
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void aTimerBeforeAPresetsNameIsRefusedRatherThanDropped() {
        Result result = run("wait", "--after", "2h", "release-request", REQUEST);

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("a preset takes neither");
        assertThat(platform.requests).isEmpty();
    }

    // --- presets ---

    @Test
    void releaseRequestSendsTheRequestForTheDoorToCompose() throws Exception {
        Result result = run("wait", "release-request", REQUEST.toUpperCase(), "--timeout", "2h");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(sent()).isEqualTo(JSON.readTree("""
                {"releaseRequest":"%s","timeout":"PT2H"}""".formatted(REQUEST)));
    }

    @Test
    void releaseRequestRefusesTheStartOfAnId() {
        Result result = run("wait", "release-request", "4f2a91c0");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("'4f2a91c0' is neither a release request's id (qits-ci-service-rr-12) nor a "
                + "whole uuid").contains("`qits release-request list` shows the ids.");
        assertThat(run("wait", "release-request", "qits-ci-service-rr-").exit()).isEqualTo(2);
        assertThat(run("wait", "release-request", "qits-ci-service").exit()).isEqualTo(2);
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void releaseRequestByItsLogicalIdSendsItAsGivenWithALabelOnlyWhenGiven() throws Exception {
        Result result = run("wait", "release-request", " qits-ci-service-rr-12 ", "--label", "my fold");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(sent()).isEqualTo(JSON.readTree("""
                {"label":"my fold","releaseRequest":"qits-ci-service-rr-12"}"""));
    }

    private void requestStands(String state, String subjectState) {
        platform.route("POST", WAITS, request -> new FakePlatform.Answer(201, """
                {"id":"%s","state":"%s","label":"release request qits-ci-service-rr-12 to end",
                 "selection":{"event":"ReleaseRequestStateChanged"},"subjectKind":"RELEASE_REQUEST",
                 "subjectState":"%s","subjectError":null}
                """.formatted(WAIT, state, subjectState), Map.of()));
    }

    @Test
    void aPendingRequestIsWaitedOnForItsOutcome() {
        requestStands("OPEN", "PENDING");

        Result result = run("wait", "release-request", "qits-ci-service-rr-12");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(result.out()).contains("qits-ci-service-rr-12 is PENDING now; waiting for its outcome.")
                .contains("Declared. End your turn now");
    }

    @Test
    void aRejectedRequestIsOldNewsAndWaitsForItsNextOutcome() {
        requestStands("OPEN", "REJECTED");

        Result result = run("wait", "release-request", "qits-ci-service-rr-12");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(result.out()).contains("qits-ci-service-rr-12 is REJECTED now; waiting for its next outcome.")
                .contains("Declared. End your turn now");
    }

    @Test
    void aFinalizedRequestIsAlreadyReached() {
        requestStands("MATCHED", "FINALIZED");

        Result result = run("wait", "release-request", REQUEST);

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(result.out()).contains("release request 4f2a91c0 is already FINALIZED.")
                .contains("Matched already when declared").doesNotContain("End your turn now");
    }

    // --- a wait that comes back already decided (qits-2470) ---

    @Test
    void aBrokenWaitFailsOnTheReason() throws Exception {
        platform.route("POST", WAITS, request -> new FakePlatform.Answer(201, """
                {"id":"%s","state":"BROKEN","brokenReason":"the branch was deleted"}
                """.formatted(WAIT), Map.of()));

        Result result = run("wait", "release-request", REQUEST);

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("BROKEN").contains("the branch was deleted");
        assertThat(result.out()).contains("Wait " + WAIT + ": BROKEN").doesNotContain("End your turn now");
    }

    @Test
    void aMatchedWaitCarriesOnWithoutEndingTheTurn() throws Exception {
        platform.route("POST", WAITS, request -> new FakePlatform.Answer(201, """
                {"id":"%s","state":"MATCHED","matchedEventId":"ee1e2d3f-0000-4000-8000-000000000099"}
                """.formatted(WAIT), Map.of()));

        Result result = run("wait", "release-request", REQUEST);

        assertThat(result.exit()).isZero();
        assertThat(result.out()).contains("Wait " + WAIT + ": MATCHED")
                .contains("Matched already when declared: carry on, there is nothing to wait for.")
                .doesNotContain("End your turn now");
        assertThat(result.err()).isEmpty();
    }

    @Test
    void jsonForABrokenWaitIsExitOneWithTheWaitOnStdout() throws Exception {
        platform.route("POST", WAITS, request -> new FakePlatform.Answer(201, """
                {"id":"%s","state":"BROKEN",
                 "brokenReason":"release request %s does not exist"}
                """.formatted(WAIT, REQUEST), Map.of()));

        Result result = run("wait", "release-request", REQUEST, "-o", "json");

        assertThat(result.exit()).isEqualTo(1);
        assertThat(JSON.readTree(result.out()).path("state").asText()).isEqualTo("BROKEN");
        assertThat(result.out()).doesNotContain("End your turn now");
        assertThat(result.err()).contains("BROKEN").contains("does not exist");
    }

    @Test
    void workResolvesTheQualifiedIdAndWaitsForTheStatus() throws Exception {
        Result result = run("wait", "work", "qits-123", "--status", "verified", "--label", "my ticket");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(platform.requests("GET", "/projects/api/work/qits-123")).hasSize(1);
        assertThat(sent()).isEqualTo(JSON.readTree("""
                {"label":"my ticket",
                 "selection":{"event":"EntityTransitioned","when":[
                   [{"path":"entities[].entityId","op":"exact","value":"%s"},
                    {"path":"entities[].status","op":"exact","value":"VERIFIED"}]]}}
                """.formatted(ENTITY)));
        assertThat(result.out()).contains("entities[].entityId=" + ENTITY + " entities[].status=VERIFIED");
    }

    @Test
    void workGivesALabelOfItsOwn() throws Exception {
        assertThat(run("wait", "work", "qits-123", "--status", "DONE").exit()).isZero();
        assertThat(sent().path("label").asText()).isEqualTo("qits-123 to reach DONE");
    }

    @Test
    void workOnAnItemTheServiceDoesNotKnowIsExitOneAndSendsNoWait() {
        Result result = run("wait", "work", "qits-999", "--status", "DONE");

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("404");
        assertThat(platform.requests("POST", WAITS)).isEmpty();
    }

    // --- the status is a word of the item's lifecycle (qits-4017) ---

    /** The registry as the service states it: a ticket's nine words, an issue's three, a task with none. */
    private static final String REGISTRY = """
            {"archetypes":[
              {"archetype":"TICKET","lifecycle":["REPORTED","REFINED","READY_FOR_DEV","IMPLEMENTING","IMPLEMENTED",
                "VERIFYING","VERIFIED","DONE","DROPPED"]},
              {"archetype":"ISSUE","lifecycle":["OPEN","RESOLVED","OBSOLETE"]},
              {"archetype":"TASK","lifecycle":[]}]}
            """;

    private static final String ISSUE = "01a28029-0000-7000-8000-000000000456";

    @Test
    void workOnATicketTakesEveryWordOfItsLifecycle() {
        for (String status : List.of("REFINED", "IMPLEMENTED", "VERIFIED", "DONE", "dropped")) {
            Result result = run("wait", "work", "qits-123", "--status", status);
            assertThat(result.exit()).as(status + ": " + result.err()).isZero();
        }
        assertThat(platform.requests("GET", "/projects/api/work/archetypes")).hasSize(5);
    }

    @Test
    void workOnATicketRefusesAnIssueWordAndSendsNoWait() {
        Result result = run("wait", "work", "qits-123", "--status", "RESOLVED");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("qits-123 is a TICKET, which has no status RESOLVED")
                .contains("REPORTED, REFINED, READY_FOR_DEV, IMPLEMENTING, IMPLEMENTED, VERIFYING, VERIFIED, DONE, "
                        + "DROPPED");
        assertThat(platform.requests("POST", WAITS)).isEmpty();
    }

    @Test
    void workOnAnIssueTakesItsOwnWords() throws Exception {
        Result result = run("wait", "work", "qits-456", "--status", "resolved");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(sent().path("selection").path("when").get(0).get(1).path("value").asText()).isEqualTo("RESOLVED");
    }

    @Test
    void workOnAnIssueRefusesClosedAndNamesTheLegalStatuses() {
        Result result = run("wait", "work", "qits-456", "--status", "CLOSED");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("qits-456 is a ISSUE, which has no status CLOSED")
                .contains("OPEN, RESOLVED, OBSOLETE");
        assertThat(platform.requests("POST", WAITS)).isEmpty();
    }

    @Test
    void workOnAnIssueRefusesATicketWord() {
        Result result = run("wait", "work", "qits-456", "--status", "DONE");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("no status DONE").contains("OPEN, RESOLVED, OBSOLETE");
        assertThat(platform.requests("POST", WAITS)).isEmpty();
    }

    @Test
    void workWaitsForWhicheverOfSeveralStatusesComesFirst() throws Exception {
        Result result = run("wait", "work", "qits-456", "--status", "RESOLVED", "--status", "obsolete",
                "--status", "RESOLVED");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(sent()).isEqualTo(JSON.readTree("""
                {"label":"qits-456 to reach RESOLVED or OBSOLETE",
                 "selection":{"event":"EntityTransitioned","when":[
                   [{"path":"entities[].entityId","op":"exact","value":"%1$s"},
                    {"path":"entities[].status","op":"exact","value":"RESOLVED"}],
                   [{"path":"entities[].entityId","op":"exact","value":"%1$s"},
                    {"path":"entities[].status","op":"exact","value":"OBSOLETE"}]]}}
                """.formatted(ISSUE)));
    }

    @Test
    void workRefusesWhenOneOfSeveralStatusesIsNotInTheLifecycle() {
        Result result = run("wait", "work", "qits-456", "--status", "RESOLVED", "--status", "CLOSED");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("no status CLOSED:");
        assertThat(platform.requests("POST", WAITS)).isEmpty();
    }

    @Test
    void workOnAnArchetypeWithNoLifecycleIsAUsageError() {
        platform.answer("GET", "/projects/api/work/qits-789", """
                {"id":"01a28029-0000-7000-8000-000000000789","archetype":"TASK","qualifiedId":"qits-789","title":"x"}
                """);

        Result result = run("wait", "work", "qits-789", "--status", "DONE");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("qits-789 is a TASK").contains("no lifecycle");
        assertThat(platform.requests("POST", WAITS)).isEmpty();
    }

    // --- a project's long-running agent (epic qits-2520) ---

    private static final String PROJECT_AGENT_WAITS = "/workspaces/api/project-agent/waits";

    /** The project agent's door answers the wait it stored, with the item it is held for. */
    private void projectAgentDoor() {
        platform.route("POST", PROJECT_AGENT_WAITS, request -> {
            try {
                JsonNode sent = JSON.readTree(request.body());
                var wait = JSON.createObjectNode();
                wait.put("id", WAIT);
                wait.set("label", sent.get("label"));
                wait.set("selection", sent.get("selection"));
                wait.put("state", "OPEN");
                wait.put("createdAt", "2026-10-10T10:00:00Z");
                wait.set("work", sent.get("work"));
                wait.put("workId", ENTITY);
                return new FakePlatform.Answer(201, wait.toString(), Map.of());
            } catch (Exception e) {
                throw new IllegalStateException(e);
            }
        });
    }

    private JsonNode sentToTheProjectAgentDoor() throws Exception {
        List<FakePlatform.Request> posts = platform.requests("POST", PROJECT_AGENT_WAITS);
        assertThat(posts).hasSize(1);
        return JSON.readTree(posts.getFirst().body());
    }

    @Test
    void workGoesToTheProjectAgentsDoorWithTheItem() throws Exception {
        env.remove("QITS_AGENT_ID");
        projectAgentDoor();

        Result result = run("wait", "--work", "qits-123", "release-request", REQUEST);

        assertThat(result.exit()).as(result.err()).isZero();
        JsonNode sent = sentToTheProjectAgentDoor();
        assertThat(sent.path("work").asText()).isEqualTo("qits-123");
        assertThat(sent.path("releaseRequest").asText()).isEqualTo(REQUEST);
        assertThat(result.out()).contains("work").contains("qits-123").contains("End your turn");
        assertThat(platform.requests("POST", WAITS)).isEmpty();
    }

    @Test
    void workMayComeAfterThePresetsNameAndATimerTakesItToo() throws Exception {
        env.remove("QITS_AGENT_ID");
        projectAgentDoor();

        assertThat(run("wait", "--after", "2h", "--label", "look again", "--work", "qits-7").exit()).isZero();

        JsonNode sent = sentToTheProjectAgentDoor();
        assertThat(sent.path("work").asText()).isEqualTo("qits-7");
        assertThat(sent.path("timeout").asText()).isEqualTo("PT2H");
        assertThat(sent.has("selection")).isFalse();
    }

    @Test
    void theWorkPresetHoldsTheWaitForItsOwnItem() throws Exception {
        env.remove("QITS_AGENT_ID");
        projectAgentDoor();

        Result result = run("wait", "work", "qits-123", "--status", "VERIFIED");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(sentToTheProjectAgentDoor().path("work").asText()).isEqualTo("qits-123");
    }

    @Test
    void aNamedHolderStillWinsOverWork() throws Exception {
        assertThat(run("wait", "--work", "qits-123", "release-request", REQUEST).exit()).isZero();

        assertThat(sent().has("work")).isFalse();
        assertThat(platform.requests("POST", PROJECT_AGENT_WAITS)).isEmpty();
    }

    @Test
    void noHolderAndNoWorkSaysHowToNameOne() {
        env.remove("QITS_AGENT_ID");

        Result result = run("wait", "release-request", REQUEST);

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("No holder: give --agent <id> or --desk <project>, or --work <item> as a "
                + "project's long-running agent.");
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void aNinthWaitOnOneItemIsTheDoorsRefusal() {
        env.remove("QITS_AGENT_ID");
        platform.answer("POST", PROJECT_AGENT_WAITS, 409,
                "{\"error\":\"TOO_MANY_WAITS\",\"message\":\"8 waits are OPEN on qits-123\"}");

        Result result = run("wait", "--work", "qits-123", "release-request", REQUEST);

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("409");
    }

    @Test
    void listAndCancelWithNoNamedHolderUseTheProjectAgentsDoor() {
        env.remove("QITS_AGENT_ID");
        platform.answer("GET", PROJECT_AGENT_WAITS, """
                {"waits":[{"id":"%s","state":"OPEN","label":"release","work":"qits-123","workId":"%s",
                  "selection":{"event":"ReleaseRequestStateChanged","when":[]},
                  "createdAt":"2026-10-10T10:00:00Z","expiresAt":null},
                  {"id":"x","state":"MATCHED","label":"done","work":"qits-123",
                  "selection":{"event":"BuildStatusChanged","when":[]},"createdAt":"2026-10-10T10:00:00Z"}]}
                """.formatted(WAIT, ENTITY));

        Result open = run("wait", "list", "--work", "qits-123", "--state", "OPEN");
        Result all = run("wait", "list");
        Result matched = run("wait", "list", "--state", "matched");

        assertThat(open.exit()).as(open.err()).isZero();
        List<FakePlatform.Request> gets = platform.requests("GET", PROJECT_AGENT_WAITS);
        assertThat(gets.get(0).query()).isEqualTo("work=qits-123");
        assertThat(gets.get(1).query()).isEqualTo("state=all");
        assertThat(gets.get(2).query()).isEqualTo("state=all");
        assertThat(open.out()).contains("WORK").contains("qits-123").contains(WAIT);
        assertThat(matched.out()).contains("done").doesNotContain(WAIT);

        platform.answer("DELETE", PROJECT_AGENT_WAITS + "/" + WAIT, 204, "");
        Result cancel = run("wait", "cancel", WAIT);
        assertThat(cancel.exit()).as(cancel.err()).isZero();
        assertThat(platform.requests("DELETE", PROJECT_AGENT_WAITS + "/" + WAIT)).hasSize(1);
        assertThat(cancel.out()).contains("Cancelled wait " + WAIT + ".");
    }

    @Test
    void theProjectAgentsDoorRefusingAnyoneElseIsPrintedAsItComes() {
        env.remove("QITS_AGENT_ID");
        platform.answer("GET", PROJECT_AGENT_WAITS, 403, "{\"message\":\"Not a project agent: `qits:agent` "
                + "with `context_kind` project-agent and a `project` claim.\"}");

        Result result = run("wait", "list");

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("Not a project agent");
    }

    @Test
    void aTimeoutBeforeThePresetsNameCountsToo() throws Exception {
        assertThat(run("wait", "--timeout", "30m", "release-request", REQUEST).exit()).isZero();
        assertThat(sent().path("timeout").asText()).isEqualTo("PT30M");
    }

    // --- list and cancel ---

    @Test
    void listShowsTheWaitsAndPassesTheState() {
        platform.answer("GET", WAITS, """
                [{"id":"%s","agentId":"%s","label":"release \\u001b[31mred\\u001b[0m","state":"OPEN",
                  "selection":{"event":"ReleaseRequestStateChanged","when":[]},
                  "createdAt":"2026-10-10T10:00:00Z","expiresAt":null}]
                """.formatted(WAIT, AGENT));

        Result result = run("wait", "list", "--state", "open");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(platform.requests("GET", WAITS).getFirst().query()).isEqualTo("state=OPEN");
        assertThat(result.out()).contains("ID").contains("STATE").contains(WAIT).contains("ReleaseRequestStateChanged")
                .contains("release red").doesNotContain(String.valueOf(ESC));
    }

    @Test
    void listShowsATimerInTheEventColumn() {
        platform.answer("GET", WAITS, """
                [{"id":"%s","agentId":"%s","label":"sweep cancelled runs","state":"OPEN","selection":null,
                  "subjectKind":"TIMER","createdAt":"2026-10-10T10:00:00Z","expiresAt":"2026-10-10T12:00:00Z"}]
                """.formatted(WAIT, AGENT));

        Result result = run("wait", "list");

        assertThat(result.exit()).as(result.err()).isZero();
        String row = result.out().lines().filter(line -> line.startsWith(WAIT)).findFirst().orElseThrow();
        assertThat(row).contains("OPEN").contains("timer").contains("sweep cancelled runs");
    }

    @Test
    void listReadsAnEnvelopeToo() {
        platform.answer("GET", WAITS, "{\"waits\":[{\"id\":\"" + WAIT + "\",\"state\":\"MATCHED\"}]}");

        Result result = run("wait", "list");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(platform.requests("GET", WAITS).getFirst().query()).isNull();
        assertThat(result.out()).contains(WAIT).contains("MATCHED");
    }

    @Test
    void anEmptyListSaysSo() {
        platform.answer("GET", WAITS, "[]");

        assertThat(run("wait", "list", "--state", "OPEN").out()).contains("No OPEN waits.");
    }

    @Test
    void cancelDeletesTheWait() {
        platform.answer("DELETE", WAITS + "/" + WAIT, 204, "");

        Result result = run("wait", "cancel", WAIT);

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(platform.requests("DELETE", WAITS + "/" + WAIT)).hasSize(1);
        assertThat(result.out()).contains("Cancelled wait " + WAIT + ".");
    }

    @Test
    void cancelPrintsTheWaitWhenTheServiceAnswersIt() {
        platform.answer("DELETE", WAITS + "/" + WAIT, 200, """
                {"id":"%s","state":"CANCELLED","selection":{"event":"X","when":[[{"path":"a","op":"exact","value":"b"}]]},
                 "closedAt":"2026-10-10T10:05:00Z"}
                """.formatted(WAIT));

        Result result = run("wait", "cancel", WAIT);

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(result.out()).contains("Wait " + WAIT + ": CANCELLED").contains("when     a=b").contains("closed");
    }

    @Test
    void aRefusalIsExitOne() {
        platform.answer("DELETE", WAITS + "/" + WAIT, 403, "{\"message\":\"an agent cancels only its own waits\"}");

        Result result = run("wait", "cancel", WAIT);

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("403").contains("an agent cancels only its own waits");
    }
}
