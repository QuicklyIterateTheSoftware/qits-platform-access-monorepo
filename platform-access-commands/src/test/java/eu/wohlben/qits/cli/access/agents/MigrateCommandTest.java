package eu.wohlben.qits.cli.access.agents;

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
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * {@code qits agents migrate} (qits-3212) as a person types it, against a fake edge: the body it
 * sends, the target it resolves by name, what it prints, and how it refuses.
 */
class MigrateCommandTest {

    private static final Instant T0 = Instant.parse("2026-12-07T10:00:00Z");
    private static final ObjectMapper JSON = new ObjectMapper();
    private static final String PATH = "/agents/api/projects/qits/agents/developer/migration";
    private static final String TARGET = "00000000-0000-4000-8000-000000000030";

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
        env.put("QITS_AGENTS_URL", platform.url());
        env.put("QITS_SYSTEM_URL", platform.url());
        new SessionFile(home.resolve("qits")).write(new Session(idp.url(), "qits-cli", FakeIdp.SECRET + "access-0",
                T0.plus(Duration.ofMinutes(10)), idp.issueRefreshToken(), T0.plus(Duration.ofDays(30))));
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

    private static String migration(String state, String pin, boolean force, String findings) {
        return """
                {"id":"00000000-0000-4000-8000-000000000002","state":"%s","pinTargetId":%s,
                 "avoidTargetId":%s,"fromTargetId":"00000000-0000-4000-8000-000000000003","force":%s,
                 "findings":%s,"detail":null,"bundleSessionId":null,"hasBundle":false,"requestedBy":"an-operator",
                 "requestedAt":"2026-12-07T09:00:00Z","updatedAt":"2026-12-07T09:01:00Z"}
                """.formatted(state, pin == null ? "null" : "\"" + pin + "\"",
                pin == null ? "\"00000000-0000-4000-8000-000000000003\"" : "null", force, findings);
    }

    private JsonNode sentBody() throws Exception {
        var posts = platform.requests("POST", PATH);
        assertThat(posts).hasSize(1);
        String body = posts.getFirst().body();
        return JSON.readTree(body == null || body.isBlank() ? "null" : body);
    }

    @Test
    void withNeitherTargetNorForceTheBodyIsEmptyAndTheMoveIsPrinted() throws Exception {
        platform.answer("POST", PATH, 202, migration("REQUESTED", null, false, "[]"));

        Result result = run("agents", "migrate", "--project", "qits", "--name", "developer");

        assertThat(result.exit()).as(result.err()).isZero();
        JsonNode body = sentBody();
        assertThat(body.isObject()).isTrue();
        assertThat(body.isEmpty()).as(body.toString()).isTrue();
        assertThat(result.out()).contains("Asked to move agent developer of project qits")
                .contains("--status` reads where it stands")
                .containsPattern("state\\s+REQUESTED")
                .containsPattern("away from target\\s+00000000-0000-4000-8000-000000000003")
                .containsPattern("requested by\\s+an-operator")
                .doesNotContain("to target ").doesNotContain("forced").doesNotContain("findings");
    }

    @Test
    void aTargetByNameIsResolvedAndForceIsSentOnlyWhenGiven() throws Exception {
        platform.answer("GET", "/system/api/targets",
                "[{\"id\":\"" + TARGET + "\",\"name\":\"buildbox\"},"
                        + "{\"id\":\"00000000-0000-4000-8000-000000000031\",\"name\":\"other\"}]");
        platform.answer("POST", PATH, 202, migration("REQUESTED", TARGET, false, "[]"));

        Result result = run("agents", "migrate", "--project", "qits", "--name", "developer", "--target", "buildbox");

        assertThat(result.exit()).as(result.err()).isZero();
        JsonNode body = sentBody();
        assertThat(body.path("targetId").asText()).isEqualTo(TARGET);
        assertThat(body.has("force")).isFalse();
        assertThat(result.out()).containsPattern("to target\\s+" + TARGET);
    }

    @Test
    void forceAndATargetIdGoAsTheyAre() throws Exception {
        platform.answer("POST", PATH, 202, migration("REQUESTED", TARGET, true, "[]"));

        Result result = run("agents", "migrate", "--project", "qits", "--name", "developer", "--target", TARGET,
                "--force", "-o", "json");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(platform.requests("GET", "/system/api/targets")).isEmpty();
        JsonNode body = sentBody();
        assertThat(body.path("targetId").asText()).isEqualTo(TARGET);
        assertThat(body.path("force").asBoolean()).isTrue();
        assertThat(body.size()).isEqualTo(2);
        assertThat(JSON.readTree(result.out()).path("force").asBoolean()).isTrue();
    }

    @Test
    void anUnknownTargetNameIsAUsageError() {
        platform.answer("GET", "/system/api/targets", "[{\"id\":\"" + TARGET + "\",\"name\":\"buildbox\"}]");

        Result result = run("agents", "migrate", "--project", "qits", "--name", "developer", "--target", "nowhere");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("No target named 'nowhere'.");
        assertThat(platform.requests("POST", PATH)).isEmpty();
    }

    @Test
    void aRefusalPrintsTheServicesCodeAndExits1() {
        platform.answer("POST", PATH, 409, "{\"error\":\"AGENT_BUSY: developer is in the middle of a turn\"}");

        Result result = run("agents", "migrate", "--project", "qits", "--name", "developer");

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("HTTP 409").contains("AGENT_BUSY: developer is in the middle of a turn");
        assertThat(result.out()).isEmpty();
    }

    @Test
    void statusReadsTheNewestMoveWithItsFindings() {
        platform.answer("GET", PATH, migration("REFUSED", TARGET, false,
                "[\"uncommitted work in qits-ci\",\"an unpushed branch ticket/qits-1\"]"));

        Result result = run("agents", "migrate", "--project", "qits", "--name", "developer", "--status");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(platform.requests("POST", PATH)).isEmpty();
        assertThat(result.out()).doesNotContain("Asked to move")
                .containsPattern("state\\s+REFUSED")
                .containsPattern("findings\\s+uncommitted work in qits-ci")
                .containsPattern("\\n\\s+an unpushed branch ticket/qits-1");
    }

    @Test
    void statusWithNoMoveYetSaysSoAndExits1() {
        platform.answer("GET", PATH, 404, "{\"error\":\"agent developer was never moved\"}");

        Result result = run("agents", "migrate", "--project", "qits", "--name", "developer", "--status");

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("No migration of developer yet.");
    }

    @Test
    void statusForAnAgentTheProjectDoesNotDeclareKeepsTheServicesWords() {
        platform.answer("GET", PATH, 404, "{\"error\":\"project qits declares no agent developer\"}");

        Result result = run("agents", "migrate", "--project", "qits", "--name", "developer", "--status");

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("HTTP 404").contains("declares no agent developer");
    }

    @Test
    void statusTakesNoTargetOrForce() {
        Result result = run("agents", "migrate", "--project", "qits", "--name", "developer", "--status", "--force");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("--status reads the newest move");
        assertThat(platform.requests).isEmpty();
    }
}
