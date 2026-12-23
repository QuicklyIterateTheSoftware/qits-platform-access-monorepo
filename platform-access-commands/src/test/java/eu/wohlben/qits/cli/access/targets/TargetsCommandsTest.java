package eu.wohlben.qits.cli.access.targets;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.cli.access.FakeIdp;
import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.FakeTime;
import eu.wohlben.qits.cli.access.TestCli;
import eu.wohlben.qits.cli.access.idp.TokenClient;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.session.Session;
import eu.wohlben.qits.cli.access.session.SessionFile;
import eu.wohlben.qits.cli.access.session.Times;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.CsvSource;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import java.time.Duration;
import java.time.Instant;
import java.util.HashMap;
import java.util.Map;
import java.util.regex.Pattern;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * {@code qits targets …} as a person types it, against a fake edge (epic qits-1481, tickets
 * qits-1530 and qits-1574).
 */
class TargetsCommandsTest {

    private static final Instant T0 = Instant.parse("2026-10-23T10:00:00Z");
    private static final ObjectMapper JSON = new ObjectMapper();
    private static final String TARGET = "00000000-0000-4000-8000-000000000030";
    private static final String REG_TOKEN = "reg-token-must-only-reach-stdout";
    private static final String INSTALL_LINE =
            "curl -fsSL https://system.qits.example/install.sh | sh -s -- --token " + REG_TOKEN;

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
        return run(InputStream.nullInputStream(), args);
    }

    private Result run(InputStream in, String... args) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        CliContext context = new CliContext(Map.copyOf(env), in,
                new PrintStream(out, true, StandardCharsets.UTF_8), new PrintStream(err, true, StandardCharsets.UTF_8),
                time, time, TokenClient::new, stop -> { });
        int exit = TestCli.execute(context, args);
        Result result = new Result(exit, out.toString(StandardCharsets.UTF_8), err.toString(StandardCharsets.UTF_8));
        assertThat(result.out() + result.err()).doesNotContain(FakeIdp.SECRET);
        return result;
    }

    private static InputStream stdin(String text) {
        return new ByteArrayInputStream(text.getBytes(StandardCharsets.UTF_8));
    }

    private static String target(String login, String loginCommand) {
        return """
                {"id":"%s","name":"localhost","description":"the build box","slotsTotal":6,
                 "reservations":{"workspace":2,"desk":1},"used":{"workspace":1,"desk":0},
                 "login":{"claude":"%s","kimi":"ABSENT","checkedAt":"2026-10-23T09:00:00Z"},
                 "credentialVolume":"qits_shared_dot_claude","loginCommand":%s,"kimiLoginCommand":null,
                 "connected":true,"connectedSince":"2026-10-23T08:00:00Z","quarantined":false,
                 "quarantineReason":null,"quarantinedAt":null,"runnerVersion":"2026.1023.1",
                 "registered":true,"registeredAt":"2026-10-20T00:00:00Z","lastSeenAt":"2026-10-23T09:59:00Z",
                 "lastHealthCheckAt":"2026-10-23T09:00:00Z","lastHealthCheckOk":true,
                 "createdAt":"2026-10-20T00:00:00Z"}
                """.formatted(TARGET, login, loginCommand == null ? "null" : "\"" + loginCommand + "\"");
    }

    @Test
    void theTargetsAreATableForAPersonAndTheServiceAnswersInJson() throws Exception {
        platform.answer("GET", "/system/api/targets", "[" + target("PRESENT", "docker run --rm -it claude") + "]");

        Result table = run("targets", "list");
        assertThat(table.exit()).as(table.err()).isZero();
        assertThat(table.out()).contains("NAME").contains("SLOTS (used/reserved[≤max], total used/total)")
                .contains("LOGIN")
                .containsPattern("localhost\\s+yes\\s+2026.1023.1");
        assertThat(table.out()).contains("ws 1/2, desk 0/1, total 1/6");
        assertThat(table.out()).contains("claude:PRESENT kimi:ABSENT");

        Result json = run("targets", "list", "-o", "json");
        assertThat(JSON.readTree(json.out()).get(0).path("name").asText()).isEqualTo("localhost");
    }

    @Test
    void aReservationIsNotALimit() {
        // workspace uses 5 over 1 reserved while shared slots are free.
        String target = target("PRESENT", null)
                .replace("\"reservations\":{\"workspace\":2,\"desk\":1}",
                        "\"reservations\":{\"workspace\":1,\"desk\":1}")
                .replace("\"used\":{\"workspace\":1,\"desk\":0}",
                        "\"used\":{\"workspace\":5,\"desk\":0}")
                .replace("\"slotsTotal\":6", "\"slotsTotal\":8");
        platform.answer("GET", "/system/api/targets", "[" + target + "]");

        Result table = run("targets", "list");

        assertThat(table.exit()).as(table.err()).isZero();
        assertThat(table.out()).contains("ws 5/1, desk 0/1, total 5/8");
    }

    @Test
    void listShowsTheTrueCapabilityKeysSortedAndADashWhenThereAreNone() {
        String caps = "\"capabilities\":{\"arch\":\"amd64\",\"kvm\":true,\"docker\":true,\"buildkit\":true,"
                + "\"releaseIsolation\":true,\"slots\":2,\"labels\":{}},";
        platform.answer("GET", "/system/api/targets", "[" + target("PRESENT", null).replace("{\"id\"", "{" + caps + "\"id\"")
                + "," + target("PRESENT", null).replace(TARGET, "other").replace("localhost", "other")
                        .replace("{\"id\"", "{\"capabilities\":{\"kvm\":false,\"arch\":\"arm64\"},\"id\"") + "]");

        Result table = run("targets", "list");

        assertThat(table.exit()).as(table.err()).isZero();
        assertThat(table.out()).contains("CAPABILITIES");
        assertThat(table.out()).containsPattern("localhost.*buildkit, docker, kvm, releaseIsolation");
        assertThat(table.out()).containsPattern("other.*\\s-\\s*\\n");
    }

    @Test
    void showPrintsTheWholeCapabilitiesMapUnderAHeading() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null).replace("{\"id\"",
                "{\"capabilities\":{\"arch\":\"amd64\",\"kvm\":true,\"slots\":2},\"id\""));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("capabilities\\n\\s+arch\\s+amd64\\n\\s+kvm\\s+true\\n\\s+slots\\s+2");
    }

    @Test
    void listWithNoTargetsSaysSo() {
        platform.answer("GET", "/system/api/targets", "[]");
        Result empty = run("targets", "list");
        assertThat(empty.exit()).as(empty.err()).isZero();
        assertThat(empty.out()).contains("No targets.");
    }

    @Test
    void showResolvesANameAndPrintsEveryField() {
        platform.answer("GET", "/system/api/targets", "[" + target("PRESENT", "docker run --rm -it claude") + "]");
        platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", "docker run --rm -it claude"));

        Result show = run("targets", "show", "--target", "localhost");

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).contains("credential volume").contains("qits_shared_dot_claude")
                .contains("login command").contains("docker run --rm -it claude")
                .contains("login claude").contains("PRESENT");
        assertThat(platform.requests("GET", "/system/api/targets/" + TARGET)).isNotEmpty();
    }

    @Test
    void showSaysWhenTheLoginWasLastReadAndSinceWhenNothingAnswered() {
        String held = target("PRESENT", null).replace("\"checkedAt\":\"2026-10-23T09:00:00Z\"}",
                "\"checkedAt\":\"2026-10-23T09:00:00Z\",\"readAt\":\"2026-10-23T08:55:00Z\","
                        + "\"unansweredSince\":\"2026-10-23T09:00:00Z\"}");
        platform.answer("GET", "/system/api/targets/" + TARGET, held);

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).contains("login checked").contains("login last read")
                .contains("login unanswered since");

        String never = target("UNKNOWN", null).replace("\"checkedAt\":\"2026-10-23T09:00:00Z\"}",
                "\"checkedAt\":\"2026-10-23T09:00:00Z\",\"readAt\":null,\"unansweredSince\":null}");
        platform.answer("GET", "/system/api/targets/" + TARGET, never);

        Result unread = run("targets", "show", "--target", TARGET);

        assertThat(unread.out()).containsPattern("login last read\\s+never")
                .doesNotContain("login unanswered since");
    }

    @Test
    void showByIdSkipsTheListLookup() throws Exception {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("ABSENT", null));

        Result show = run("targets", "show", "--target", TARGET, "-o", "json");

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(JSON.readTree(show.out()).path("name").asText()).isEqualTo("localhost");
        assertThat(platform.requests("GET", "/system/api/targets")).isEmpty();
    }

    /** The target with {@code fields} (qits-3630's connection state) in place of {@code connected}'s. */
    private static String withConnection(boolean connected, String fields) {
        return target("PRESENT", null).replace("\"connected\":true,",
                "\"connected\":" + connected + "," + fields + ",");
    }

    private static final String UPGRADING = """
            "connectionState":"UPGRADING","upgradingFrom":"2026.1209.102714","upgradingTo":"2026.1209.105353",
            "upgradingSince":"2026-12-09T12:50:38Z\"""";

    @Test
    void theConnectedColumnSaysYesUpgradingOrNo() {
        platform.answer("GET", "/system/api/targets", "["
                + withConnection(true, "\"connectionState\":\"CONNECTED\"").replace("localhost", "up") + ","
                + withConnection(false, UPGRADING).replace("localhost", "draining") + ","
                + withConnection(false, "\"connectionState\":\"DISCONNECTED\"").replace("localhost", "gone")
                + "]");

        Result table = run("targets", "list");

        assertThat(table.exit()).as(table.err()).isZero();
        assertThat(table.out()).containsPattern("up\\s+yes\\s+2026.1023.1")
                .containsPattern("draining\\s+upgrading\\s+2026.1023.1")
                .containsPattern("gone\\s+no\\s+2026.1023.1");
    }

    @Test
    void withoutAConnectionStateTheColumnReadsConnected() {
        platform.answer("GET", "/system/api/targets", "["
                + withConnection(true, "\"upgradingFrom\":null").replace("localhost", "up") + ","
                + withConnection(false, "\"upgradingFrom\":null").replace("localhost", "gone") + "]");

        Result table = run("targets", "list");

        assertThat(table.exit()).as(table.err()).isZero();
        assertThat(table.out()).containsPattern("up\\s+yes\\s+2026.1023.1")
                .containsPattern("gone\\s+no\\s+2026.1023.1");
    }

    @Test
    void showSaysWhichVersionsAnUpgradingRunnerMovesBetween() {
        platform.answer("GET", "/system/api/targets/" + TARGET, withConnection(false, UPGRADING));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("connected\\s+upgrading from 2026.1209.102714 to 2026.1209.105353 since "
                + Pattern.quote(Times.local(Instant.parse("2026-12-09T12:50:38Z"))) + " \\(finishes its leases first\\)");
    }

    @Test
    void showLeavesOutTheTimeAnUpgradeDoesNotName() {
        platform.answer("GET", "/system/api/targets/" + TARGET, withConnection(false,
                UPGRADING.replace("\"upgradingSince\":\"2026-12-09T12:50:38Z\"", "\"upgradingSince\":null")));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern(
                "connected\\s+upgrading from 2026.1209.102714 to 2026.1209.105353 \\(finishes its leases first\\)");
    }

    @Test
    void showSaysYesOrNoSinceTheNewestConnectionOtherwise() {
        String since = Pattern.quote(Times.local(Instant.parse("2026-10-23T08:00:00Z")));
        platform.answer("GET", "/system/api/targets/" + TARGET,
                withConnection(false, "\"connectionState\":\"DISCONNECTED\""));
        Result gone = run("targets", "show", "--target", TARGET);
        assertThat(gone.exit()).as(gone.err()).isZero();
        assertThat(gone.out()).containsPattern("connected\\s+no since " + since);

        platform.answer("GET", "/system/api/targets/" + TARGET,
                withConnection(true, "\"connectionState\":\"CONNECTED\""));
        Result up = run("targets", "show", "--target", TARGET);
        assertThat(up.exit()).as(up.err()).isZero();
        assertThat(up.out()).containsPattern("connected\\s+yes since " + since);

        platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null));
        Result older = run("targets", "show", "--target", TARGET);
        assertThat(older.exit()).as(older.err()).isZero();
        assertThat(older.out()).containsPattern("connected\\s+yes since " + since);
    }

    @Test
    void anUnknownNameIsRefused() {
        platform.answer("GET", "/system/api/targets", "[]");
        Result show = run("targets", "show", "--target", "nowhere");
        assertThat(show.exit()).isEqualTo(2);
        assertThat(show.err()).contains("No target named 'nowhere'");
    }

    @Test
    void updateSendsOnlyWhatIsGiven() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--reserved-workspace", "3", "--description",
                "new text");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("description").asText()).isEqualTo("new text");
        assertThat(sent.path("reservations").path("workspace").asInt()).isEqualTo(3);
        assertThat(sent.path("reservations").has("desk")).isFalse();
        assertThat(updated.out()).contains("(used/reserved[≤max], total used/total)");
    }

    // --- maximums (qits-1813) ---

    private static String targetWithMaximums(String maximumsJson) {
        return target("PRESENT", null).replace("\"used\":{\"workspace\":1,\"desk\":0},",
                "\"used\":{\"workspace\":1,\"desk\":0},\"maximums\":" + maximumsJson + ",");
    }

    @Test
    void showRendersAMaximumWhereSetAndNothingWhenNullOrAbsent() {
        platform.answer("GET", "/system/api/targets/" + TARGET,
                targetWithMaximums("{\"workspace\":2,\"desk\":0}"));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).contains("ws 1/2≤2, desk 0/1≤0, total 1/6");
    }

    @Test
    void showWithNoMaximumsFieldAtAllHasNoSuffix() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).contains("ws 1/2, desk 0/1, total 1/6");
    }

    @Test
    void anOlderServersCiSlotsAreNotShownButCountInTheTotal() {
        // qits-4010: the ci slot type is gone; a server from before it still sends a ci member.
        platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null)
                .replace("\"reservations\":{", "\"reservations\":{\"ci\":2,")
                .replace("\"used\":{", "\"used\":{\"ci\":1,"));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).contains("ws 1/2, desk 0/1, total 2/6").doesNotContain("ci ");
    }

    @Test
    void listRendersAMaximumTheSameWay() {
        platform.answer("GET", "/system/api/targets",
                "[" + targetWithMaximums("{\"workspace\":2,\"desk\":null}") + "]");

        Result table = run("targets", "list");

        assertThat(table.exit()).as(table.err()).isZero();
        assertThat(table.out()).contains("ws 1/2≤2, desk 0/1, total 1/6");
    }

    // --- agent slot type (qits-2591) ---

    @Test
    void showOmitsAgentSegmentWhileStillCountingLegacyUsedKeys() {
        String agentTarget = target("PRESENT", null)
                .replace("\"reservations\":{\"workspace\":2,\"desk\":1}",
                        "\"reservations\":{\"workspace\":2,\"desk\":1,\"agent\":3}")
                .replace("\"used\":{\"workspace\":1,\"desk\":0}",
                        "\"used\":{\"workspace\":1,\"desk\":0,\"agent\":1},\"maximums\":{\"agent\":2}")
                .replace("\"slotsTotal\":6", "\"slotsTotal\":10");
        platform.answer("GET", "/system/api/targets/" + TARGET, agentTarget);

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).contains("ws 1/2, desk 0/1, total 2/10").doesNotContain("agent ");
    }

    @Test
    void createAndUpdateRefuseRemovedAgentSlotFlags() {
        Result create = run("targets", "create", "--name", "localhost", "--reserved-agent", "1");
        assertThat(create.exit()).isEqualTo(2);
        Result update = run("targets", "update", "--target", TARGET, "--max-agent", "1");
        assertThat(update.exit()).isEqualTo(2);
    }

    @Test
    void updateHelpOmitsRemovedAgentSlotFlags() {
        Result help = run("targets", "update", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        assertThat(help.out()).doesNotContain("--reserved-agent").doesNotContain("--max-agent");
    }

    @Test
    void updateSendsMaximumsOnlyWhenGiven() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--max-workspace", "5");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.has("reservations")).isFalse();
        assertThat(sent.has("description")).isFalse();
        assertThat(sent.path("maximums").path("workspace").asInt()).isEqualTo(5);
        assertThat(sent.path("maximums").has("desk")).isFalse();
        assertThat(sent.path("maximums").has("agent")).isFalse();
    }

    @Test
    void updateMaxZeroIsARealCeilingNotOmitted() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--max-desk", "0");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("maximums").has("desk")).isTrue();
        assertThat(sent.path("maximums").path("desk").asInt()).isZero();
    }

    @Test
    void updateNoneSendsAnExplicitNullForTheMaximum() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--max-desk", "none");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("maximums").has("desk")).isTrue();
        assertThat(sent.path("maximums").get("desk").isNull()).isTrue();
    }

    @Test
    void updateNoneIsCaseInsensitive() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--max-workspace", "None");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("maximums").get("workspace").isNull()).isTrue();
    }

    @Test
    void updateWithBothMaximumsSendsBoth() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--max-workspace", "2", "--max-desk", "none");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("maximums").path("workspace").asInt()).isEqualTo(2);
        assertThat(sent.path("maximums").get("desk").isNull()).isTrue();
        assertThat(sent.path("maximums").has("agent")).isFalse();
    }

    @Test
    void updateWithAnInvalidMaximumIsAUsageErrorBeforeAnyRequest() {
        Result invalid = run("targets", "update", "--target", TARGET, "--max-workspace", "not-a-number");

        assertThat(invalid.exit()).isEqualTo(2);
        assertThat(invalid.err()).contains("--max-workspace must be a whole number >= 0, or `none`");
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void updateHelpNamesTheMaximumsAndTheConflict() {
        Result help = run("targets", "update", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        assertThat(help.out()).doesNotContain("--max-ci").doesNotContain("--reserved-ci")
                .doesNotContain("--max-agent").doesNotContain("--reserved-agent")
                .contains("--max-workspace").contains("--max-desk")
                .contains("MAXIMUM_BELOW_RESERVATION").contains("none").contains("ws-proof");
    }

    @Test
    void updateRefusedForMemoryPrintsTheServicesMessageAndExitsOne() {
        // qits-2581: the service names the limit, and the CLI says it as given.
        String message = "target workstation holds at most 3 workspace lease(s) of 6 GiB"
                + " (29.2 GiB less the 8 GiB builder), not 6";
        platform.answer("PATCH", "/system/api/targets/" + TARGET, 400,
                "{\"code\":\"SLOTS_EXCEED_MEMORY\",\"message\":\"" + message + "\"}");

        Result refused = run("targets", "update", "--target", TARGET, "--max-workspace", "6");

        assertThat(refused.exit()).isEqualTo(1);
        assertThat(refused.err()).contains("400").contains(message);
        assertThat(refused.out()).isEmpty();
    }

    @Test
    void updateHelpNamesTheMemoryRefusal() {
        Result help = run("targets", "update", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        assertThat(help.out()).contains("SLOTS_EXCEED_MEMORY");
    }

    @Test
    void updateWithNothingGivenIsRefusedBeforeAnyRequest() {
        Result nothing = run("targets", "update", "--target", TARGET);
        assertThat(nothing.exit()).isEqualTo(2);
        assertThat(nothing.err()).contains("Nothing to change");
        assertThat(platform.requests).isEmpty();
    }

    // --- node memory reserve (qits-2844) ---

    @Test
    void updateSendsTheNodeMemoryReserveAsGiven() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--node-memory-reserve", "10g");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("nodeMemoryReserve").isTextual()).isTrue();
        assertThat(sent.path("nodeMemoryReserve").asText()).isEqualTo("10g");
        assertThat(sent.has("maximums")).isFalse();
        assertThat(sent.has("reservations")).isFalse();
    }

    @Test
    void updateNodeMemoryReserveNoneSendsAnExplicitNull() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--node-memory-reserve", "None");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.has("nodeMemoryReserve")).isTrue();
        assertThat(sent.get("nodeMemoryReserve").isNull()).isTrue();
    }

    @Test
    void updateWithoutNodeMemoryReserveOmitsIt() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--max-workspace", "2");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.has("nodeMemoryReserve")).isFalse();
    }

    @Test
    void updateWithABlankNodeMemoryReserveIsAUsageErrorBeforeAnyRequest() {
        Result invalid = run("targets", "update", "--target", TARGET, "--node-memory-reserve", " ");

        assertThat(invalid.exit()).isEqualTo(2);
        assertThat(invalid.err()).contains("--node-memory-reserve");
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void updateWithAMalformedNodeMemoryReservePrintsTheServicesRefusal() {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, 400,
                "{\"message\":\"nodeMemoryReserve: not a size: 'lots'\"}");

        Result refused = run("targets", "update", "--target", TARGET, "--node-memory-reserve", "lots");

        assertThat(refused.exit()).isEqualTo(1);
        assertThat(refused.err()).contains("400").contains("not a size");
    }

    @Test
    void updateHelpNamesTheNodeMemoryReserve() {
        Result help = run("targets", "update", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        String flat = help.out().replaceAll("\\s+", " ");
        assertThat(flat).contains("--node-memory-reserve").contains("global reserve").contains("platform host");
    }

    @Test
    void showRendersTheNodeMemoryReserve() {
        platform.answer("GET", "/system/api/targets/" + TARGET, targetWithMemory(
                "{\"nodeOomKills\":null,\"kernelOomKills\":null,\"memoryMaxBytes\":null,\"reportedAt\":null,"
                        + "\"nodeMemoryReserveBytes\":10737418240}"));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("node memory reserve\\s+10\\.0 GiB");
    }

    @Test
    void showLeavesTheNodeMemoryReserveOutWhenAnOlderServiceSendsNone() {
        platform.answer("GET", "/system/api/targets/" + TARGET, targetWithMemory(
                "{\"nodeOomKills\":null,\"kernelOomKills\":null,\"memoryMaxBytes\":null,\"reportedAt\":null}"));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).doesNotContain("node memory reserve");
    }

    // --- slots setting and the effective total (qits-2940) ---

    private static String targetWithSlots(String slotsJson) {
        return target("PRESENT", null).replace("\"slotsTotal\":6,", "\"slotsTotal\":3,\"slots\":" + slotsJson + ",");
    }

    @Test
    void updateSendsTheSlotsSetting() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--slots", "3");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("slots").isInt()).isTrue();
        assertThat(sent.path("slots").asInt()).isEqualTo(3);
        assertThat(sent.has("maximums")).isFalse();
        assertThat(sent.has("reservations")).isFalse();
        assertThat(sent.has("nodeMemoryReserve")).isFalse();
    }

    @Test
    void updateSlotsNoneSendsAnExplicitNull() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--slots", "NONE");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.has("slots")).isTrue();
        assertThat(sent.get("slots").isNull()).isTrue();
    }

    @Test
    void updateWithoutSlotsOmitsIt() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--node-memory-reserve", "10g");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.has("slots")).isFalse();
    }

    @Test
    void updateSlotsZeroAndTheTopOfTheRangeAreSent() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        assertThat(run("targets", "update", "--target", TARGET, "--slots", "0").exit()).isZero();
        assertThat(run("targets", "update", "--target", TARGET, "--slots", "1024").exit()).isZero();

        var sent = platform.requests("PATCH", "/system/api/targets/" + TARGET);
        assertThat(JSON.readTree(sent.get(0).body()).path("slots").asInt(-1)).isZero();
        assertThat(JSON.readTree(sent.get(1).body()).path("slots").asInt()).isEqualTo(1024);
    }

    @Test
    void updateWithSlotsOutOfRangeOrNotANumberIsAUsageErrorBeforeAnyRequest() {
        for (String bad : new String[] {"-1", "1025", "many", " "}) {
            Result invalid = run("targets", "update", "--target", TARGET, "--slots", bad);

            assertThat(invalid.exit()).as(bad).isEqualTo(2);
            assertThat(invalid.err()).as(bad).contains("--slots").contains("0 to 1024");
        }
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void updateHelpNamesTheSlotsSettingAsTheOperatorsCeiling() {
        Result help = run("targets", "update", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        String flat = help.out().replaceAll("\\s+", " ");
        assertThat(flat).contains("--slots=<n>|none").contains("operator's ceiling")
                .contains("smaller of it and what the target's memory holds");
    }

    @Test
    void showRendersTheTotalWithItsSourceAndTheThreeFigures() {
        platform.answer("GET", "/system/api/targets/" + TARGET,
                targetWithSlots("{\"setting\":null,\"byMemory\":3,\"reported\":6,\"source\":\"MEMORY\"}"));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("slots total\\s+3 \\(memory; setting -, by memory 3, reported 6\\)");
        assertThat(show.out()).contains("total 1/3");
    }

    @Test
    void showRendersASettingSourceAndAMissingReportAsADash() {
        platform.answer("GET", "/system/api/targets/" + TARGET,
                targetWithSlots("{\"setting\":2,\"byMemory\":3,\"reported\":null,\"source\":\"SETTING\"}")
                        .replace("\"slotsTotal\":3", "\"slotsTotal\":2"));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("slots total\\s+2 \\(setting; setting 2, by memory 3, reported -\\)");
    }

    @Test
    void showWithNoSlotsObjectIsAnOlderServiceAndPrintsTheTotalAlone() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("slots total\\s+6\\s*\\n");
    }

    // --- node mirror (qits-3003) ---

    @Test
    void updateGitMirrorOnSendsAnExplicitTrue() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--git-mirror", "on");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("gitMirror").isBoolean()).isTrue();
        assertThat(sent.path("gitMirror").asBoolean()).isTrue();
        assertThat(sent.has("maximums")).isFalse();
        assertThat(sent.has("reservations")).isFalse();
    }

    @Test
    void updateGitMirrorOffSendsAnExplicitFalse() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--git-mirror", "off");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("gitMirror").isBoolean()).isTrue();
        assertThat(sent.path("gitMirror").asBoolean()).isFalse();
    }

    @Test
    void updateGitMirrorAcceptsTrueAndFalseCaseInsensitively() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result on = run("targets", "update", "--target", TARGET, "--git-mirror", "TRUE");
        Result off = run("targets", "update", "--target", TARGET, "--git-mirror", "False");

        assertThat(on.exit()).as(on.err()).isZero();
        assertThat(off.exit()).as(off.err()).isZero();
        var sent = platform.requests("PATCH", "/system/api/targets/" + TARGET);
        assertThat(JSON.readTree(sent.get(0).body()).path("gitMirror").asBoolean()).isTrue();
        assertThat(JSON.readTree(sent.get(1).body()).path("gitMirror").asBoolean()).isFalse();
    }

    @Test
    void updateWithoutGitMirrorOmitsIt() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--max-workspace", "2");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.has("gitMirror")).isFalse();
    }

    @Test
    void updateWithAnInvalidGitMirrorIsAUsageErrorBeforeAnyRequest() {
        for (String bad : new String[] {"yes", "1", "enabled", " "}) {
            Result invalid = run("targets", "update", "--target", TARGET, "--git-mirror", bad);

            assertThat(invalid.exit()).as(bad).isEqualTo(2);
            assertThat(invalid.err()).as(bad).contains("--git-mirror").contains("on, off, true or false");
        }
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void updateHelpNamesTheGitMirrorOption() {
        Result help = run("targets", "update", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        String flat = help.out().replaceAll("\\s+", " ");
        assertThat(flat).contains("--git-mirror").contains("node mirror").contains("qits-idp");
    }

    @Test
    void showRendersGitMirrorOnAndOff() {
        platform.answer("GET", "/system/api/targets/" + TARGET,
                target("PRESENT", null).replace("\"createdAt\"", "\"gitMirror\":true,\"createdAt\""));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("git mirror\\s+yes");
    }

    @Test
    void showRendersGitMirrorAsNoWhenAnOlderServiceSendsNone() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("git mirror\\s+no");
    }

    // --- artifacts mirror (qits-3004) ---

    @Test
    void updateArtifactsMirrorOnSendsAnExplicitTrue() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--artifacts-mirror", "on");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("artifactsMirror").isBoolean()).isTrue();
        assertThat(sent.path("artifactsMirror").asBoolean()).isTrue();
        assertThat(sent.has("maximums")).isFalse();
        assertThat(sent.has("reservations")).isFalse();
    }

    @Test
    void updateArtifactsMirrorOffSendsAnExplicitFalse() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--artifacts-mirror", "off");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("artifactsMirror").isBoolean()).isTrue();
        assertThat(sent.path("artifactsMirror").asBoolean()).isFalse();
    }

    @Test
    void updateArtifactsMirrorAcceptsTrueAndFalseCaseInsensitively() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result on = run("targets", "update", "--target", TARGET, "--artifacts-mirror", "TRUE");
        Result off = run("targets", "update", "--target", TARGET, "--artifacts-mirror", "False");

        assertThat(on.exit()).as(on.err()).isZero();
        assertThat(off.exit()).as(off.err()).isZero();
        var sent = platform.requests("PATCH", "/system/api/targets/" + TARGET);
        assertThat(JSON.readTree(sent.get(0).body()).path("artifactsMirror").asBoolean()).isTrue();
        assertThat(JSON.readTree(sent.get(1).body()).path("artifactsMirror").asBoolean()).isFalse();
    }

    @Test
    void updateWithoutArtifactsMirrorOmitsIt() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--max-workspace", "2");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.has("artifactsMirror")).isFalse();
    }

    @Test
    void updateWithAnInvalidArtifactsMirrorIsAUsageErrorBeforeAnyRequest() {
        for (String bad : new String[] {"yes", "1", "enabled", " "}) {
            Result invalid = run("targets", "update", "--target", TARGET, "--artifacts-mirror", bad);

            assertThat(invalid.exit()).as(bad).isEqualTo(2);
            assertThat(invalid.err()).as(bad).contains("--artifacts-mirror").contains("on, off, true or false");
        }
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void updateHelpNamesTheArtifactsMirrorOption() {
        Result help = run("targets", "update", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        String flat = help.out().replaceAll("\\s+", " ");
        assertThat(flat).contains("--artifacts-mirror").contains("maven and npm").contains("qits-artifacts");
    }

    @Test
    void showRendersArtifactsMirrorOnAndOff() {
        platform.answer("GET", "/system/api/targets/" + TARGET,
                target("PRESENT", null).replace("\"createdAt\"", "\"artifactsMirror\":true,\"createdAt\""));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("artifacts mirror\\s+yes");
    }

    @Test
    void showRendersArtifactsMirrorAsNoWhenAnOlderServiceSendsNone() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("artifacts mirror\\s+no");
    }

    // --- image mirror (qits-3005) ---

    @Test
    void updateImageMirrorOnSendsAnExplicitTrue() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--image-mirror", "on");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("imageMirror").isBoolean()).isTrue();
        assertThat(sent.path("imageMirror").asBoolean()).isTrue();
        assertThat(sent.has("maximums")).isFalse();
        assertThat(sent.has("reservations")).isFalse();
    }

    @Test
    void updateImageMirrorOffSendsAnExplicitFalse() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--image-mirror", "off");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("imageMirror").isBoolean()).isTrue();
        assertThat(sent.path("imageMirror").asBoolean()).isFalse();
    }

    @Test
    void updateImageMirrorAcceptsTrueAndFalseCaseInsensitively() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result on = run("targets", "update", "--target", TARGET, "--image-mirror", "TRUE");
        Result off = run("targets", "update", "--target", TARGET, "--image-mirror", "False");

        assertThat(on.exit()).as(on.err()).isZero();
        assertThat(off.exit()).as(off.err()).isZero();
        var sent = platform.requests("PATCH", "/system/api/targets/" + TARGET);
        assertThat(JSON.readTree(sent.get(0).body()).path("imageMirror").asBoolean()).isTrue();
        assertThat(JSON.readTree(sent.get(1).body()).path("imageMirror").asBoolean()).isFalse();
    }

    @Test
    void updateWithoutImageMirrorOmitsIt() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--max-workspace", "2");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.has("imageMirror")).isFalse();
    }

    @Test
    void updateWithAnInvalidImageMirrorIsAUsageErrorBeforeAnyRequest() {
        for (String bad : new String[] {"yes", "1", "enabled", " "}) {
            Result invalid = run("targets", "update", "--target", TARGET, "--image-mirror", bad);

            assertThat(invalid.exit()).as(bad).isEqualTo(2);
            assertThat(invalid.err()).as(bad).contains("--image-mirror").contains("on, off, true or false");
        }
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void updateHelpNamesTheImageMirrorOption() {
        Result help = run("targets", "update", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        String flat = help.out().replaceAll("\\s+", " ");
        assertThat(flat).contains("--image-mirror").contains("container image").contains("registry");
    }

    @Test
    void showRendersImageMirrorOnAndOff() {
        platform.answer("GET", "/system/api/targets/" + TARGET,
                target("PRESENT", null).replace("\"createdAt\"", "\"imageMirror\":true,\"createdAt\""));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("image mirror\\s+yes");
    }

    @Test
    void showRendersImageMirrorAsNoWhenAnOlderServiceSendsNone() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("image mirror\\s+no");
    }

    @Test
    void recalculatePostsTheDoorWithNoBodyAndPrintsTheTarget() throws Exception {
        platform.answer("GET", "/system/api/targets", "[" + target("PRESENT", null) + "]");
        platform.answer("POST", "/system/api/targets/" + TARGET + "/slots/recalculate",
                targetWithSlots("{\"setting\":null,\"byMemory\":3,\"reported\":6,\"source\":\"MEMORY\"}"));

        Result recalculated = run("targets", "recalculate", "--target", "localhost");

        assertThat(recalculated.exit()).as(recalculated.err()).isZero();
        var posted = platform.requests("POST", "/system/api/targets/" + TARGET + "/slots/recalculate");
        assertThat(posted).hasSize(1);
        assertThat(posted.getFirst().body()).isEmpty();
        assertThat(recalculated.out()).containsPattern("slots total\\s+3 \\(memory; setting -, by memory 3, reported 6\\)")
                .contains("credential volume");

        Result json = run("targets", "recalculate", "--target", TARGET, "-o", "json");
        assertThat(json.exit()).as(json.err()).isZero();
        assertThat(JSON.readTree(json.out()).path("slots").path("source").asText()).isEqualTo("MEMORY");
    }

    @Test
    void recalculateHelpNamesTheDoorAndItsRoles() {
        Result help = run("targets", "recalculate", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        String flat = help.out().replaceAll("\\s+", " ");
        assertThat(flat).contains("POST /system/api/targets/{id}/slots/recalculate").contains("qits:desk or qits:system")
                .contains("qits:agent alone is refused");
    }

    private static final String OWN_IMAGE = "registry.example/qits/qits-system-runner:2026.1222.1";

    private static String targetPinnedTo(String own, String source) {
        String pinImage = own != null ? own : "registry.example/qits/qits-system-runner:2026.1201.1";
        return target("PRESENT", null).replace("\"runnerVersion\":\"2026.1023.1\",",
                "\"runnerVersion\":\"2026.1023.1\",\"runnerImage\":" + (own == null ? "null" : "\"" + own + "\"")
                        + ",\"runnerPin\":{\"version\":\"" + pinImage.substring(pinImage.indexOf(':') + 1)
                        + "\",\"image\":\"" + pinImage + "\",\"source\":\"" + source + "\"},");
    }

    @Test
    void runnerImageSetPutsTheImageAndPrintsTheTargetWithItsPin() throws Exception {
        platform.answer("PUT", "/system/api/targets/" + TARGET + "/runner-image", targetPinnedTo(OWN_IMAGE, "TARGET"));

        Result set = run("targets", "runner-image", "set", "--target", TARGET, "--image", OWN_IMAGE);

        assertThat(set.exit()).as(set.err()).isZero();
        var put = platform.requests("PUT", "/system/api/targets/" + TARGET + "/runner-image");
        assertThat(put).hasSize(1);
        assertThat(JSON.readTree(put.getFirst().body()).path("runnerImage").asText()).isEqualTo(OWN_IMAGE);
        assertThat(set.out()).contains("Target localhost is pinned to its own runner image.")
                .containsPattern("runner image\\s+" + OWN_IMAGE.replace(".", "\\."))
                .containsPattern("runner pin\\s+2026\\.1222\\.1 \\(TARGET\\)");

        Result json = run("targets", "runner-image", "set", "--target", TARGET, "--image", OWN_IMAGE, "-o", "json");
        assertThat(json.exit()).as(json.err()).isZero();
        assertThat(JSON.readTree(json.out()).path("runnerPin").path("source").asText()).isEqualTo("TARGET");
    }

    @Test
    void runnerImageSetByNameReadsTheListFirst() {
        platform.answer("GET", "/system/api/targets", "[" + target("PRESENT", null) + "]");
        platform.answer("PUT", "/system/api/targets/" + TARGET + "/runner-image", targetPinnedTo(OWN_IMAGE, "TARGET"));

        Result set = run("targets", "runner-image", "set", "--target", "localhost", "--image", OWN_IMAGE);

        assertThat(set.exit()).as(set.err()).isZero();
        assertThat(platform.requests("PUT", "/system/api/targets/" + TARGET + "/runner-image")).hasSize(1);
    }

    @Test
    void runnerImageSetRefusesABlankImageWithoutCallingTheService() {
        Result set = run("targets", "runner-image", "set", "--target", TARGET, "--image", " ");

        assertThat(set.exit()).isNotZero();
        assertThat(set.err()).contains("--image");
        assertThat(platform.requests("PUT", "/system/api/targets/" + TARGET + "/runner-image")).isEmpty();
    }

    @Test
    void runnerImageSetPrintsTheServicesRefusalOfABadReference() {
        platform.answer("PUT", "/system/api/targets/" + TARGET + "/runner-image", 400,
                "{\"message\":\"not a tag of the service pin's repository\"}");

        Result set = run("targets", "runner-image", "set", "--target", TARGET, "--image", "other/image:1");

        assertThat(set.exit()).isNotZero();
        assertThat(set.err()).contains("400");
    }

    @Test
    void runnerImageClearDeletesAndPrintsTheServicePin() throws Exception {
        platform.answer("DELETE", "/system/api/targets/" + TARGET + "/runner-image", targetPinnedTo(null, "SERVICE"));

        Result cleared = run("targets", "runner-image", "clear", "--target", TARGET);

        assertThat(cleared.exit()).as(cleared.err()).isZero();
        assertThat(platform.requests("DELETE", "/system/api/targets/" + TARGET + "/runner-image")).hasSize(1);
        assertThat(cleared.out()).contains("Target localhost follows the service pin.")
                .containsPattern("runner image\\s+- \\(follows the service pin\\)")
                .containsPattern("runner pin\\s+2026\\.1201\\.1 \\(SERVICE\\)");

        Result json = run("targets", "runner-image", "clear", "--target", TARGET, "-o", "json");
        assertThat(json.exit()).as(json.err()).isZero();
        assertThat(JSON.readTree(json.out()).path("runnerPin").path("source").asText()).isEqualTo("SERVICE");
    }

    @Test
    void runnerImageClearIsRefusedForANonOperator() {
        platform.answer("DELETE", "/system/api/targets/" + TARGET + "/runner-image", 403,
                "{\"message\":\"Not Allowed\"}");

        Result cleared = run("targets", "runner-image", "clear", "--target", TARGET);

        assertThat(cleared.exit()).isNotZero();
        assertThat(cleared.err()).contains("403");
    }

    @Test
    void showPrintsTheEffectiveRunnerPinAndItsSource() {
        platform.answer("GET", "/system/api/targets/" + TARGET, targetPinnedTo(OWN_IMAGE, "TARGET"));

        Result shown = run("targets", "show", "--target", TARGET);

        assertThat(shown.exit()).as(shown.err()).isZero();
        assertThat(shown.out()).containsPattern("runner pin\\s+2026\\.1222\\.1 \\(TARGET\\)");
    }

    @Test
    void showOfATargetFromAnOlderServiceHasNoRunnerPinRows() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result shown = run("targets", "show", "--target", TARGET);

        assertThat(shown.exit()).as(shown.err()).isZero();
        assertThat(shown.out()).doesNotContain("runner pin").doesNotContain("runner image");
    }

    @Test
    void runnerImageHelpNamesTheDoorsAndTheRoles() {
        for (String verb : new String[]{"set", "clear"}) {
            Result help = run("targets", "runner-image", verb, "--help");

            assertThat(help.exit()).as(help.err()).isZero();
            String flat = help.out().replaceAll("\\s+", " ");
            assertThat(flat).contains("/system/api/targets/{id}/runner-image").contains("desk-admin")
                    .contains("qits:agent alone and qits:system are refused");
        }
    }

    @Test
    void resetMirrorPostsTheOptionAndSaysTheRunnerAppliesItAsynchronously() throws Exception {
        platform.answer("GET", "/system/api/targets", "[" + target("PRESENT", null) + "]");
        platform.answer("POST", "/system/api/targets/" + TARGET + "/node-mirror/reset",
                "{\"id\":\"" + TARGET + "\",\"name\":\"localhost\",\"gitMirror\":false,"
                        + "\"mirrorResets\":{\"git\":{\"generation\":3,\"requestedAt\":\"2026-12-06T20:00:00Z\"}}}");

        Result reset = run("targets", "reset-mirror", "--target", "localhost", "--mirror", "git");

        assertThat(reset.exit()).as(reset.err()).isZero();
        var posted = platform.requests("POST", "/system/api/targets/" + TARGET + "/node-mirror/reset");
        assertThat(posted).hasSize(1);
        assertThat(JSON.readTree(posted.getFirst().body()).path("mirror").asText()).isEqualTo("git");
        assertThat(reset.out()).contains("Asked target localhost to reset its git node mirror (generation 3).")
                .contains("asynchronously");

        Result json = run("targets", "reset-mirror", "--target", TARGET, "--mirror", "git", "-o", "json");
        assertThat(json.exit()).as(json.err()).isZero();
        assertThat(JSON.readTree(json.out()).path("mirrorResets").path("git").path("generation").asLong()).isEqualTo(3);
    }

    @Test
    void resetMirrorArtifactsPostsTheArtifactsOption() throws Exception {
        platform.answer("POST", "/system/api/targets/" + TARGET + "/node-mirror/reset",
                "{\"id\":\"" + TARGET + "\",\"name\":\"localhost\",\"artifactsMirror\":true,"
                        + "\"mirrorResets\":{\"git\":{\"generation\":0,\"requestedAt\":null},"
                        + "\"artifacts\":{\"generation\":2,\"requestedAt\":\"2026-12-07T08:00:00Z\"}}}");

        Result reset = run("targets", "reset-mirror", "--target", TARGET, "--mirror", "Artifacts");

        assertThat(reset.exit()).as(reset.err()).isZero();
        var posted = platform.requests("POST", "/system/api/targets/" + TARGET + "/node-mirror/reset");
        assertThat(posted).hasSize(1);
        assertThat(JSON.readTree(posted.getFirst().body()).path("mirror").asText()).isEqualTo("artifacts");
        assertThat(reset.out()).contains("to reset its artifacts node mirror (generation 2).")
                .contains("asynchronously");
    }

    @Test
    void resetMirrorAcceptsImagesAsAMirror() throws Exception {
        platform.answer("GET", "/system/api/targets", "[" + target("PRESENT", null) + "]");
        platform.answer("POST", "/system/api/targets/" + TARGET + "/node-mirror/reset",
                "{\"id\":\"" + TARGET + "\",\"name\":\"localhost\",\"imageMirror\":false,"
                        + "\"mirrorResets\":{\"images\":{\"generation\":1,\"requestedAt\":\"2026-12-06T20:00:00Z\"}}}");

        Result reset = run("targets", "reset-mirror", "--target", "localhost", "--mirror", "images");

        assertThat(reset.exit()).as(reset.err()).isZero();
        var posted = platform.requests("POST", "/system/api/targets/" + TARGET + "/node-mirror/reset");
        assertThat(posted).hasSize(1);
        assertThat(JSON.readTree(posted.getFirst().body()).path("mirror").asText()).isEqualTo("images");
        assertThat(reset.out()).contains("Asked target localhost to reset its images node mirror (generation 1).")
                .contains("asynchronously");
    }

    @Test
    void resetMirrorHelpNamesTheArtifactsMirror() {
        Result help = run("targets", "reset-mirror", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        String flat = help.out().replaceAll("\\s+", " ");
        assertThat(flat).contains("--mirror=git|artifacts").contains("--mirror artifacts deletes the node's artifacts cache")
                .contains("fetch everything again").contains("git or artifacts");
    }

    @Test
    void resetMirrorHelpNamesTheImageMirror() {
        Result help = run("targets", "reset-mirror", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        String flat = help.out().replaceAll("\\s+", " ");
        assertThat(flat).contains("--mirror=git|artifacts|images")
                .contains("--mirror images deletes the node's image cache")
                .contains("fetch every base layer again").contains("or images (qits-3005)");
    }

    @Test
    void resetMirrorNeedsTheMirrorAndItsHelpNamesTheDoor() {
        Result missing = run("targets", "reset-mirror", "--target", "localhost");
        assertThat(missing.exit()).isEqualTo(2);

        Result help = run("targets", "reset-mirror", "--help");
        assertThat(help.exit()).as(help.err()).isZero();
        String flat = help.out().replaceAll("\\s+", " ");
        assertThat(flat).contains("POST /system/api/targets/{id}/node-mirror/reset").contains("qits:desk or qits:system")
                .contains("asynchronously").contains("UNKNOWN_MIRROR");
    }

    @Test
    void createAndRotateTokenSlotsOnlySeedTheRunnersReport() {
        for (String command : new String[] {"create", "rotate-token"}) {
            Result help = run("targets", command, "--help");

            assertThat(help.exit()).as(help.err()).isZero();
            String flat = help.out().replaceAll("\\s+", " ");
            assertThat(flat).as(command).contains("QITS_SYSTEM_RUNNER_SLOTS").contains("only seeds")
                    .contains("qits targets update --slots");
        }
    }

    // --- memory and OOM kills (qits-1818) ---

    private static String targetWithMemory(String memoryJson) {
        return target("PRESENT", null).replace("\"used\":{\"workspace\":1,\"desk\":0},",
                "\"used\":{\"workspace\":1,\"desk\":0},\"memory\":" + memoryJson + ",");
    }

    @Test
    void showRendersOomKillsAndMemory() {
        platform.answer("GET", "/system/api/targets/" + TARGET, targetWithMemory(
                "{\"nodeOomKills\":292,\"kernelOomKills\":297,\"memoryMaxBytes\":17179869184,"
                        + "\"reportedAt\":\"2026-10-23T09:30:00Z\"}"));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("oom kills\\s+node 292, kernel 297");
        assertThat(show.out()).containsPattern("memory\\s+limit 16\\.0 GiB, reported");
    }

    @Test
    void oomKillsOmitsANullPartAndMemoryShowsLimitNone() {
        platform.answer("GET", "/system/api/targets/" + TARGET, targetWithMemory(
                "{\"nodeOomKills\":5,\"kernelOomKills\":null,\"memoryMaxBytes\":null,"
                        + "\"reportedAt\":\"2026-10-23T09:30:00Z\"}"));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("oom kills\\s+node 5");
        assertThat(show.out()).containsPattern("memory\\s+limit none, reported");
    }

    @Test
    void memoryRowIsOmittedWhenNotYetReportedAndOomKillsIsADash() {
        platform.answer("GET", "/system/api/targets/" + TARGET, targetWithMemory(
                "{\"nodeOomKills\":null,\"kernelOomKills\":null,\"memoryMaxBytes\":null,\"reportedAt\":null}"));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("oom kills\\s+-");
        assertThat(show.out()).doesNotContain("limit");
    }

    @Test
    void showWithNoMemoryObjectAtAllIsAnOlderServiceAndDoesNotThrow() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", "docker run --rm -it claude"));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("oom kills\\s+-");
        assertThat(show.out()).doesNotContain("limit");
        // Every field printed before this ticket is unaffected.
        assertThat(show.out()).contains("credential volume").contains("qits_shared_dot_claude")
                .contains("login command").contains("docker run --rm -it claude");
    }

    @Test
    void greenlightSaysWhenAStillQuarantinedTargetDidNotClear() {
        platform.answer("POST", "/system/api/targets/" + TARGET + "/greenlight",
                target("PRESENT", null).replace("\"quarantined\":false", "\"quarantined\":true"));

        Result greenlit = run("targets", "greenlight", "--target", TARGET);

        assertThat(greenlit.exit()).as(greenlit.err()).isZero();
        assertThat(greenlit.out()).contains("is still quarantined");
    }

    @Test
    void healthcheckIsQueued() {
        platform.answer("POST", "/system/api/targets/" + TARGET + "/healthcheck", 202, "{\"requestId\":\"r-1\"}");
        Result queued = run("targets", "healthcheck", "--target", TARGET);
        assertThat(queued.exit()).as(queued.err()).isZero();
        assertThat(queued.out()).contains("Queued a health check on target " + TARGET);
    }

    @Test
    void loginCheckIsSent() {
        platform.answer("POST", "/system/api/targets/" + TARGET + "/login-check", 202, "");
        Result sent = run("targets", "login-check", "--target", TARGET);
        assertThat(sent.exit()).as(sent.err()).isZero();
        assertThat(sent.out()).contains("Asked target " + TARGET + " to check its credential volume's sign-in.");
    }

    @Test
    void deleteIsDone() {
        platform.answer("DELETE", "/system/api/targets/" + TARGET, 204, "");
        Result deleted = run("targets", "delete", "--target", TARGET);
        assertThat(deleted.exit()).as(deleted.err()).isZero();
        assertThat(deleted.out()).contains("Deleted target " + TARGET);
    }

    @Test
    void leasesAreATableWithTheFiltersAsQuery() {
        platform.answer("GET", "/system/api/leases", """
                [{"id":"00000000-0000-4000-8000-000000000040","slotType":"WORKSPACE","ownerApp":"qits-workspaces",
                  "ownerRef":"42","targetId":"%s","state":"RUNNING","detail":null,"requestedAt":"2026-10-23T09:00:00Z"}]
                """.formatted(TARGET));

        Result leases = run("targets", "leases", "--type", "workspace", "--state", "RUNNING");

        assertThat(leases.exit()).as(leases.err()).isZero();
        assertThat(leases.out()).contains("WORKSPACE").contains("qits-workspaces/42").contains("RUNNING");
        assertThat(platform.requests("GET", "/system/api/leases").getFirst().query())
                .isEqualTo("slotType=workspace&state=RUNNING");
    }

    // --- resolvers (qits-2091) ---

    @Test
    void leasesListShowsTheResolversColumnWithTheStaleSuffix() {
        platform.answer("GET", "/system/api/leases", """
                [{"id":"00000000-0000-4000-8000-000000000040","slotType":"WORKSPACE","ownerApp":"qits-workspaces",
                  "ownerRef":"42","targetId":"%s","state":"RUNNING","detail":null,"requestedAt":"2026-10-23T09:00:00Z",
                  "resolvers":["node-tunnel","private-edge"],"resolversStale":true}]
                """.formatted(TARGET));

        Result leases = run("targets", "leases");

        assertThat(leases.exit()).as(leases.err()).isZero();
        assertThat(leases.out()).contains("RESOLVERS");
        assertThat(leases.out()).containsPattern("RUNNING\\s+-\\s+-\\s+node-tunnel !\\s+\\S");
    }

    @Test
    void leasesListShowsDefaultForEmptyResolversAndADashWhenTheFieldIsAbsent() {
        platform.answer("GET", "/system/api/leases", """
                [{"id":"00000000-0000-4000-8000-000000000040","slotType":"WORKSPACE","ownerApp":"qits-workspaces",
                  "ownerRef":"42","targetId":"%s","state":"RUNNING","detail":null,"requestedAt":"2026-10-23T09:00:00Z",
                  "resolvers":[]},
                 {"id":"00000000-0000-4000-8000-000000000041","slotType":"DESK","ownerApp":"qits-projects",
                  "ownerRef":"7","targetId":"%s","state":"RUNNING","detail":null,"requestedAt":"2026-10-23T09:00:00Z"}]
                """.formatted(TARGET, TARGET));

        Result leases = run("targets", "leases");

        assertThat(leases.exit()).as(leases.err()).isZero();
        assertThat(leases.out()).containsPattern("qits-workspaces/42\\s+-\\s+RUNNING\\s+-\\s+-\\s+default\\s+\\S");
        assertThat(leases.out()).containsPattern("qits-projects/7\\s+-\\s+RUNNING\\s+-\\s+-\\s+-\\s+\\S");
    }

    // --- leases show and end (qits-1644) ---

    private static final String LEASE = "00000000-0000-4000-8000-000000000040";

    private static String lease(String state, String detail) {
        return """
                {"id":"%s","slotType":"WORKSPACE","ownerApp":"qits-workspaces","ownerRef":"run-7","projectId":null,"workKey":null,
                 "pinTargetId":null,"targetId":"%s","priority":5,"state":"%s","spec":{},"specHash":"abc",
                 "adopt":null,"exitCode":null,"detail":%s,"requestedAt":"2026-10-23T09:00:00Z",
                 "grantedAt":"2026-10-23T09:00:05Z","startedAt":"2026-10-23T09:00:10Z","endedAt":null}
                """.formatted(LEASE, TARGET, state, quoted(detail));
    }

    @Test
    void leasesShowReadsOneLease() throws Exception {
        platform.answer("GET", "/system/api/leases/" + LEASE, lease("RUNNING", null));

        Result shown = run("targets", "leases", "show", LEASE);

        assertThat(shown.exit()).as(shown.err()).isZero();
        assertThat(shown.out()).contains(LEASE).contains("qits-workspaces/run-7").contains("RUNNING").contains(TARGET);
        assertThat(platform.requests("GET", "/system/api/leases")).isEmpty();

        Result json = run("targets", "-o", "json", "leases", "show", LEASE);
        assertThat(JSON.readTree(json.out()).path("specHash").asText()).isEqualTo("abc");
    }

    // --- oom kills and memory peak (qits-1818) ---

    private static String leaseWithOom(String state, String oomKillsJson, String oomScopeJson,
            String memoryPeakBytesJson, String oomKilledJson) {
        return lease(state, null).replace("\"exitCode\":null,",
                "\"exitCode\":null,\"oomKills\":" + oomKillsJson + ",\"oomScope\":" + oomScopeJson
                        + ",\"memoryPeakBytes\":" + memoryPeakBytesJson + ",\"oomKilled\":" + oomKilledJson + ",");
    }

    @Test
    void leasesShowRendersOomKillsAndMemoryPeak() {
        platform.answer("GET", "/system/api/leases/" + LEASE,
                leaseWithOom("ENDED", "2", "\"LEASE\"", "1288490189", "true"));

        Result shown = run("targets", "leases", "show", LEASE);

        assertThat(shown.exit()).as(shown.err()).isZero();
        assertThat(shown.out()).containsPattern("oom kills\\s+2 \\(LEASE, container OOM-killed\\)");
        assertThat(shown.out()).containsPattern("memory peak\\s+1\\.2 GiB");
    }

    @Test
    void leasesShowWithANodeScopeAndNoContainerKillOmitsTheSuffix() {
        platform.answer("GET", "/system/api/leases/" + LEASE,
                leaseWithOom("RUNNING", "2", "\"NODE\"", "null", "false"));

        Result shown = run("targets", "leases", "show", LEASE);

        assertThat(shown.exit()).as(shown.err()).isZero();
        assertThat(shown.out()).containsPattern("oom kills\\s+2 \\(NODE\\)");
        assertThat(shown.out()).containsPattern("memory peak\\s+-");
    }

    // --- resolvers and stale (qits-2091) ---

    private static String leaseWithResolvers(String state, String resolversJson, String resolversStaleJson,
            String generationJson) {
        return lease(state, null).replace("\"exitCode\":null,",
                "\"exitCode\":null,\"resolvers\":" + resolversJson + ",\"resolversStale\":" + resolversStaleJson
                        + ",\"generation\":" + generationJson + ",");
    }

    @Test
    void leasesShowRendersTheResolversAndStaleLines() {
        platform.answer("GET", "/system/api/leases/" + LEASE,
                leaseWithResolvers("RUNNING", "[\"node-tunnel\",\"private-edge\"]", "true", "2"));

        Result shown = run("targets", "leases", "show", LEASE);

        assertThat(shown.exit()).as(shown.err()).isZero();
        assertThat(shown.out()).containsPattern("resolvers\\s+node-tunnel, private-edge");
        assertThat(shown.out()).containsPattern("stale\\s+yes");
        assertThat(shown.out()).contains("the node has a resolver this container lacks");
    }

    @Test
    void leasesShowRendersNodeDefaultForEmptyResolversAndOmitsStaleWhenFalse() {
        platform.answer("GET", "/system/api/leases/" + LEASE,
                leaseWithResolvers("RUNNING", "[]", "false", "1"));

        Result shown = run("targets", "leases", "show", LEASE);

        assertThat(shown.exit()).as(shown.err()).isZero();
        assertThat(shown.out()).containsPattern("resolvers\\s+node default");
        assertThat(shown.out()).doesNotContain("stale");
    }

    @Test
    void leasesShowWithNoResolversFieldsAtAllOmitsTheRowsAndDoesNotThrow() {
        platform.answer("GET", "/system/api/leases/" + LEASE, lease("RUNNING", null));

        Result shown = run("targets", "leases", "show", LEASE);

        assertThat(shown.exit()).as(shown.err()).isZero();
        assertThat(shown.out()).doesNotContain("resolvers");
        assertThat(shown.out()).doesNotContain("stale");
    }

    @Test
    void leasesShowHelpNamesResolvers() {
        Result help = run("targets", "leases", "show", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        assertThat(help.out()).contains("resolvers");
    }

    @Test
    void leasesShowWithNoneOfTheFieldsAtAllIsAnOlderServiceAndDoesNotThrow() {
        platform.answer("GET", "/system/api/leases/" + LEASE, lease("RUNNING", null));

        Result shown = run("targets", "leases", "show", LEASE);

        assertThat(shown.exit()).as(shown.err()).isZero();
        assertThat(shown.out()).containsPattern("oom kills\\s+-");
        assertThat(shown.out()).containsPattern("memory peak\\s+-");
        // Every field printed before this ticket is unaffected.
        assertThat(shown.out()).contains(LEASE).contains("qits-workspaces/run-7").contains("RUNNING").contains(TARGET);
    }

    @Test
    void theBareLeasesCommandStillLists() {
        platform.answer("GET", "/system/api/leases", "[]");

        Result leases = run("targets", "leases", "--target", TARGET);

        assertThat(leases.exit()).as(leases.err()).isZero();
        assertThat(leases.out()).isEqualTo("No leases.\n");
        assertThat(platform.requests("GET", "/system/api/leases").getFirst().query()).isEqualTo("targetId=" + TARGET);
    }

    @Test
    void leasesEndSendsTheReasonAndPrintsTheLease() {
        platform.answer("DELETE", "/system/api/leases/" + LEASE, 200, lease("ENDED", "ended by someone: runner gone"));

        Result ended = run("targets", "leases", "end", LEASE, "--reason", "runner gone");

        assertThat(ended.exit()).as(ended.err()).isZero();
        FakePlatform.Request delete = platform.requests("DELETE", "/system/api/leases/" + LEASE).getFirst();
        assertThat(delete.query()).isEqualTo("reason=runner%20gone");
        assertThat(ended.out()).startsWith("Lease " + LEASE + " is ENDED.")
                .contains("ended by someone: runner gone");
    }

    @Test
    void leasesEndWithoutAReasonSendsNoQuery() {
        platform.answer("DELETE", "/system/api/leases/" + LEASE, 200, lease("ENDING", null));

        Result ended = run("targets", "leases", "end", LEASE);

        assertThat(ended.exit()).as(ended.err()).isZero();
        assertThat(platform.requests("DELETE", "/system/api/leases/" + LEASE).getFirst().query()).isNullOrEmpty();
        assertThat(ended.out()).startsWith("Lease " + LEASE + " is ENDING.");
    }

    @Test
    void leasesEndRefusedOrWithoutAnIdSaysSo() {
        platform.answer("DELETE", "/system/api/leases/" + LEASE, 403, "{\"message\":\"NOT_YOUR_LEASE\"}");
        Result refused = run("targets", "leases", "end", LEASE);
        assertThat(refused.exit()).isEqualTo(1);
        assertThat(refused.err()).contains("403");

        Result notAnId = run("targets", "leases", "end", "stuck-one");
        assertThat(notAnId.exit()).isEqualTo(2);
        assertThat(notAnId.err()).contains("Name the lease by its id");
        assertThat(platform.requests).noneMatch(r -> r.method().equals("DELETE") && r.path().contains("stuck-one"));
    }

    @Test
    void leasesEndHelpNamesTheOperatorRolesTheAuditAndTheStuckEnding() {
        Result help = run("targets", "leases", "end", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        String text = help.out().replaceAll("\\s+", " ");
        assertThat(text).contains("qits:admin, qits:admin-agent or qits:desk-admin").contains("audited")
                .contains("A lease already ENDING that an operator ends goes ENDED at once");
    }

    // --- sign-in (qits-1593) ---

    private static final String SIGNIN = "00000000-0000-4000-8000-000000000050";

    private static String quoted(String value) {
        return value == null ? "null" : "\"" + value + "\"";
    }

    private static String signIn(String harness, String state, String url, String userCode, String detail) {
        return """
                {"signInId":"%s","targetId":"%s","harness":"%s","state":"%s","url":%s,"userCode":%s,"detail":%s,
                 "startedAt":"2026-10-23T09:00:00Z","updatedAt":"2026-10-23T09:00:00Z"}
                """.formatted(SIGNIN, TARGET, harness, state, quoted(url), quoted(userCode), quoted(detail));
    }

    private static final String SIGN_INS = "/system/api/targets/" + TARGET + "/sign-ins";
    private static final String SIGN_IN = SIGN_INS + "/" + SIGNIN;

    @Test
    void signInAlreadyPresentExitsAtOnceWithNoSignInStarted() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result signIn = run("targets", "sign-in", "--target", TARGET);

        assertThat(signIn.exit()).as(signIn.err()).isZero();
        assertThat(signIn.out()).contains("is already signed in.");
        assertThat(platform.requests("POST", SIGN_INS)).isEmpty();
    }

    @Test
    void signInClaudeHappyPathPrintsTheUrlReadsTheCodeFromStdinAndSucceeds() throws Exception {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("ABSENT", null));
        platform.answer("POST", SIGN_INS, 202, signIn("claude", "STARTING", null, null, null));
        platform.answer("GET", SIGN_IN, signIn("claude", "AWAITING_CODE",
                "https://claude.com/cai/oauth/authorize?code=true&state=x", null, null));
        platform.answer("POST", SIGN_IN + "/code", 202, signIn("claude", "SUCCEEDED", null, null, null));
        time.afterSleep = () -> platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result signIn = run(stdin("the-code\n"), "targets", "sign-in", "--target", TARGET);

        assertThat(signIn.exit()).as(signIn.err()).isZero();
        assertThat(signIn.out()).contains("Open this URL in a browser and sign in:")
                .contains("https://claude.com/cai/oauth/authorize?code=true&state=x")
                .contains("Paste the code the browser shows:")
                .contains("is signed in.");
        JsonNode sent = JSON.readTree(platform.requests("POST", SIGN_IN + "/code").getFirst().body());
        assertThat(sent.path("code").asText()).isEqualTo("the-code");
        JsonNode started = JSON.readTree(platform.requests("POST", SIGN_INS).getFirst().body());
        assertThat(started.path("harness").asText()).isEqualTo("claude");
    }

    @Test
    void signInPostsTheCodeOnceWhileTheRunnerIsStillPassingItOn() throws Exception {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("ABSENT", null));
        platform.answer("POST", SIGN_INS, 202, signIn("claude", "AWAITING_CODE",
                "https://claude.com/cai/oauth/authorize?code=true&state=x", null, null));
        platform.answer("POST", SIGN_IN + "/code", 202, signIn("claude", "AWAITING_CODE",
                "https://claude.com/cai/oauth/authorize?code=true&state=x", null, null));
        time.afterSleep = () -> {
            platform.answer("GET", SIGN_IN, signIn("claude", "SUCCEEDED", null, null, null));
            platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null));
        };

        Result signIn = run(stdin("first-code\nsecond-code\n"), "targets", "sign-in", "--target", TARGET);

        assertThat(signIn.exit()).as(signIn.err()).isZero();
        assertThat(platform.requests("POST", SIGN_IN + "/code")).hasSize(1);
        JsonNode sent = JSON.readTree(platform.requests("POST", SIGN_IN + "/code").getFirst().body());
        assertThat(sent.path("code").asText()).isEqualTo("first-code");
    }

    private static String targetKimi(String kimiLogin) {
        return target("ABSENT", null).replace("\"kimi\":\"ABSENT\"", "\"kimi\":\"" + kimiLogin + "\"");
    }

    @Test
    void signInKimiHappyPathPrintsTheUrlAndCodeAndNeverReadsStdin() {
        platform.answer("GET", "/system/api/targets/" + TARGET, targetKimi("ABSENT"));
        platform.answer("POST", SIGN_INS, 202, signIn("kimi", "AWAITING_BROWSER",
                "https://www.kimi.com/code/authorize_device?user_code=ABCD-1234", "ABCD-1234", null));
        time.afterSleep = () -> {
            if (time.sleeps.size() == 1) {
                platform.answer("GET", SIGN_IN, signIn("kimi", "SUCCEEDED",
                        "https://www.kimi.com/code/authorize_device?user_code=ABCD-1234", "ABCD-1234", null));
            } else if (time.sleeps.size() == 2) {
                platform.answer("GET", "/system/api/targets/" + TARGET, targetKimi("PRESENT"));
            }
        };

        Result signIn = run(InputStream.nullInputStream(), "targets", "sign-in", "--target", TARGET, "--harness",
                "kimi");

        assertThat(signIn.exit()).as(signIn.err()).isZero();
        assertThat(signIn.out()).contains("Open this URL in a browser and sign in:")
                .contains("https://www.kimi.com/code/authorize_device?user_code=ABCD-1234")
                .contains("Enter the code ABCD-1234 there.")
                .contains("is signed in.")
                .doesNotContain("Paste the code the browser shows:");
    }

    @Test
    void signInFailedNamesTheStateAndDetail() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("ABSENT", null));
        platform.answer("POST", SIGN_INS, 202, signIn("claude", "FAILED", null, null,
                "Login failed: Request failed with status code 400"));

        Result signIn = run("targets", "sign-in", "--target", TARGET);

        assertThat(signIn.exit()).isEqualTo(1);
        assertThat(signIn.err()).contains("FAILED").contains("Login failed: Request failed with status code 400");
    }

    @Test
    void signInTimeoutDeletesTheSignInAndNamesTheLastState() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("ABSENT", null));
        platform.answer("POST", SIGN_INS, 202, signIn("claude", "STARTING", null, null, null));
        platform.answer("GET", SIGN_IN, signIn("claude", "STARTING", null, null, null));
        platform.answer("DELETE", SIGN_IN, 202, signIn("claude", "CANCELLED", null, null, null));

        Result signIn = run("targets", "sign-in", "--target", TARGET, "--timeout", "1s");

        assertThat(signIn.exit()).isEqualTo(1);
        assertThat(signIn.err()).contains("still STARTING after 1s");
        assertThat(platform.requests("DELETE", SIGN_IN)).isNotEmpty();
    }

    @Test
    void signInResumesWithSignInAndCodeSkippingThePost() throws Exception {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("ABSENT", null));
        platform.answer("POST", SIGN_IN + "/code", 202, signIn("claude", "SUCCEEDED", null, null, null));
        time.afterSleep = () -> platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result signIn = run("targets", "sign-in", "--target", TARGET, "--sign-in", SIGNIN, "--code", "654321");

        assertThat(signIn.exit()).as(signIn.err()).isZero();
        assertThat(signIn.out()).contains("is signed in.");
        assertThat(platform.requests("POST", SIGN_INS)).isEmpty();
        JsonNode sent = JSON.readTree(platform.requests("POST", SIGN_IN + "/code").getFirst().body());
        assertThat(sent.path("code").asText()).isEqualTo("654321");
    }

    @Test
    void signInResumesWithSignInAloneByPolling() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("ABSENT", null));
        platform.answer("GET", SIGN_IN, signIn("claude", "SUCCEEDED", null, null, null));
        time.afterSleep = () -> platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result signIn = run("targets", "sign-in", "--target", TARGET, "--sign-in", SIGNIN);

        assertThat(signIn.exit()).as(signIn.err()).isZero();
        assertThat(signIn.out()).contains("is signed in.");
        assertThat(platform.requests("POST", SIGN_INS)).isEmpty();
    }

    @Test
    void signInCodeWithoutSignInIsAUsageErrorBeforeAnyRequest() {
        Result signIn = run("targets", "sign-in", "--target", TARGET, "--code", "123456");

        assertThat(signIn.exit()).isEqualTo(2);
        assertThat(signIn.err()).contains("--code needs --sign-in");
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void signInWithEmptyStdinAtAwaitingCodeNamesTheResumeCommandAndFails() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("ABSENT", null));
        platform.answer("POST", SIGN_INS, 202, signIn("claude", "AWAITING_CODE",
                "https://claude.com/cai/oauth/authorize?code=true", null, null));

        Result signIn = run(InputStream.nullInputStream(), "targets", "sign-in", "--target", TARGET);

        assertThat(signIn.exit()).isEqualTo(1);
        assertThat(signIn.err()).contains("No code given.")
                .contains("qits targets sign-in --target " + TARGET + " --sign-in " + SIGNIN + " --code <code>");
    }

    // --- sign-in without --target (qits-2905) ---

    /** A second target, {@code buildbox}, beside {@code localhost}, with its own logins. */
    private static String buildbox(String claude, String kimi) {
        return target(claude, null).replace(TARGET, "00000000-0000-4000-8000-000000000031")
                .replace("\"name\":\"localhost\"", "\"name\":\"buildbox\"")
                .replace("\"kimi\":\"ABSENT\"", "\"kimi\":\"" + kimi + "\"")
                .replace("\"used\":{\"workspace\":1,\"desk\":0}",
                        "\"used\":{\"workspace\":2,\"desk\":0}");
    }

    @Test
    void signInWithoutATargetListsEachTargetNotSignedInWithItsCommandAndStartsNothing() {
        platform.answer("GET", "/system/api/targets", "[" + target("ABSENT", null) + ","
                + buildbox("PRESENT", "PRESENT") + "," + buildbox("UNKNOWN", "ABSENT").replace("buildbox", "spare")
                .replace("000000000031", "000000000032") + "]");

        Result listed = run(stdin("a-code-nobody-asked-for\n"), "targets", "sign-in");

        assertThat(listed.exit()).as(listed.err()).isZero();
        assertThat(listed.out()).startsWith("2 targets are not signed in for claude:")
                .contains("localhost  login ABSENT, slots ws 1/2, desk 0/1, total 1/6")
                .contains("    qits targets sign-in --target localhost --harness claude")
                .contains("spare  login UNKNOWN, slots ws 2/2, desk 0/1, total 2/6")
                .contains("    qits targets sign-in --target spare --harness claude")
                .doesNotContain("buildbox")
                .doesNotContain("Paste the code");
        assertThat(platform.requests).extracting(r -> r.method() + " " + r.path())
                .containsExactly("GET /system/api/targets");
    }

    @Test
    void signInWithoutATargetListsForTheHarnessGiven() {
        platform.answer("GET", "/system/api/targets", "[" + target("PRESENT", null) + ","
                + buildbox("PRESENT", "PRESENT") + "]");

        Result listed = run("targets", "sign-in", "--harness", "KIMI");

        assertThat(listed.exit()).as(listed.err()).isZero();
        assertThat(listed.out()).startsWith("1 target is not signed in for kimi:")
                .contains("localhost  login ABSENT, slots")
                .contains("    qits targets sign-in --target localhost --harness kimi")
                .doesNotContain("buildbox");
        assertThat(platform.requests).extracting(r -> r.method() + " " + r.path())
                .containsExactly("GET /system/api/targets");
    }

    @Test
    void signInWithoutATargetSaysWhenEveryTargetIsSignedInAndExitsZero() {
        platform.answer("GET", "/system/api/targets", "[" + target("PRESENT", null) + ","
                + buildbox("PRESENT", "ABSENT") + "]");

        Result listed = run("targets", "sign-in");

        assertThat(listed.exit()).as(listed.err()).isZero();
        assertThat(listed.out()).isEqualTo("Every target is signed in for claude." + System.lineSeparator());
        assertThat(platform.requests).extracting(r -> r.method() + " " + r.path())
                .containsExactly("GET /system/api/targets");
    }

    @Test
    void signInWithoutATargetAndNoTargetsSaysSo() {
        platform.answer("GET", "/system/api/targets", "[]");

        Result listed = run("targets", "sign-in");

        assertThat(listed.exit()).as(listed.err()).isZero();
        assertThat(listed.out()).contains("No targets.");
    }

    @Test
    void signInWithoutATargetTreatsAMissingLoginAsNotSignedIn() {
        platform.answer("GET", "/system/api/targets", "[" + target("PRESENT", null)
                .replace("\"login\":{\"claude\":\"PRESENT\",\"kimi\":\"ABSENT\",\"checkedAt\":\"2026-10-23T09:00:00Z\"},", "")
                + "]");

        Result listed = run("targets", "sign-in");

        assertThat(listed.exit()).as(listed.err()).isZero();
        assertThat(listed.out()).contains("localhost  login -, slots")
                .contains("qits targets sign-in --target localhost --harness claude");
    }

    @Test
    void signInResumeOptionsWithoutATargetAreAUsageErrorBeforeAnyRequest() {
        Result resume = run("targets", "sign-in", "--sign-in", SIGNIN);
        Result code = run("targets", "sign-in", "--sign-in", SIGNIN, "--code", "123456");

        assertThat(resume.exit()).isEqualTo(2);
        assertThat(resume.err()).contains("--sign-in needs --target");
        assertThat(code.exit()).isEqualTo(2);
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void signInWithoutATargetRefusesAnUnknownHarnessBeforeAnyRequest() {
        Result listed = run("targets", "sign-in", "--harness", "gpt");

        assertThat(listed.exit()).isEqualTo(2);
        assertThat(listed.err()).contains("--harness must be claude or kimi");
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void signInHelpNamesTheListingForm() {
        Result help = run("targets", "sign-in", "--help");

        assertThat(help.exit()).isZero();
        String text = help.out().replaceAll("\\s+", " ");
        assertThat(text).contains("Without --target it starts nothing")
                .contains("lists each target whose login for --harness is not PRESENT")
                .contains("qits targets sign-in --harness kimi")
                .contains("--sign-in and --code need --target")
                .contains("Left out: list the targets that need a sign-in");
        assertThat(help.out()).doesNotContain("Missing required option");
    }

    // --- create and rotate-token (qits-1574) ---

    private static String registration() {
        return "{\"target\":" + target("ABSENT", null).replace("\"registered\":true", "\"registered\":false")
                + ",\"registrationToken\":\"" + REG_TOKEN + "\",\"installLine\":\"" + INSTALL_LINE + "\"}";
    }

    @Test
    void createSendsTheNameAndOnlyTheGivenReservationsAndPrintsTheInstallLineAlone() throws Exception {
        platform.answer("POST", "/system/api/targets", 201, registration());

        Result created = run("targets", "create", "--name", "localhost", "--description", "the build box",
                "--reserved-workspace", "2", "--reserved-desk", "1");

        assertThat(created.exit()).as(created.err()).isZero();
        assertThat(created.out()).isEqualTo(INSTALL_LINE + System.lineSeparator());
        assertThat(created.err()).doesNotContain(REG_TOKEN).contains("localhost").contains(TARGET)
                .contains("shown only this once").contains("target's own machine");
        JsonNode sent = JSON.readTree(platform.requests("POST", "/system/api/targets").getFirst().body());
        assertThat(sent.path("name").asText()).isEqualTo("localhost");
        assertThat(sent.path("description").asText()).isEqualTo("the build box");
        assertThat(sent.path("reservations").path("workspace").asInt()).isEqualTo(2);
        assertThat(sent.path("reservations").path("desk").asInt()).isEqualTo(1);
        assertThat(sent.path("reservations").has("agent")).isFalse();
    }

    @Test
    void createWithSlotsSendsThem() throws Exception {
        platform.answer("POST", "/system/api/targets", 201, registration());

        Result created = run("targets", "create", "--name", "localhost", "--slots", "8");

        assertThat(created.exit()).as(created.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("POST", "/system/api/targets").getFirst().body());
        assertThat(sent.path("slots").asInt()).isEqualTo(8);
    }

    @Test
    void createWithNoReservationsSendsNoReservationsAtAll() throws Exception {
        platform.answer("POST", "/system/api/targets", 201, registration());

        Result created = run("targets", "create", "--name", "localhost");

        assertThat(created.exit()).as(created.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("POST", "/system/api/targets").getFirst().body());
        assertThat(sent.has("reservations")).isFalse();
        assertThat(sent.has("description")).isFalse();
        assertThat(sent.path("name").asText()).isEqualTo("localhost");
    }

    @Test
    void createJsonIsTheServicesAnswer() throws Exception {
        platform.answer("POST", "/system/api/targets", 201, registration());

        Result created = run("targets", "create", "--name", "localhost", "-o", "json");

        assertThat(created.exit()).as(created.err()).isZero();
        JsonNode printed = JSON.readTree(created.out());
        assertThat(printed).isEqualTo(JSON.readTree(registration()));
        assertThat(created.err()).doesNotContain(REG_TOKEN);
    }

    @Test
    void createRefusedForAnAgentSaysSoWithoutAToken() {
        platform.answer("POST", "/system/api/targets", 403,
                "{\"code\":\"FORBIDDEN\",\"message\":\"this credential is qits:agent\"}");

        Result refused = run("targets", "create", "--name", "localhost");

        assertThat(refused.exit()).isEqualTo(1);
        assertThat(refused.err()).contains("HTTP 403");
        assertThat(refused.out()).isEmpty();
    }

    @Test
    void createWithATakenNameIsRefused() {
        platform.answer("POST", "/system/api/targets", 409,
                "{\"code\":\"TARGET_NAME_TAKEN\",\"message\":\"a target named localhost exists\"}");

        Result refused = run("targets", "create", "--name", "localhost");

        assertThat(refused.exit()).isEqualTo(1);
        assertThat(refused.err()).contains("HTTP 409").contains("a target named localhost exists");
        assertThat(refused.out()).isEmpty();
    }

    @Test
    void anAnswerWithoutAnInstallLineFailsWithoutQuotingIt() {
        platform.answer("POST", "/system/api/targets", 201,
                "{\"target\":{\"id\":\"" + TARGET + "\",\"name\":\"localhost\"},\"registrationToken\":\""
                        + REG_TOKEN + "\"}");

        Result broken = run("targets", "create", "--name", "localhost");

        assertThat(broken.exit()).isEqualTo(1);
        assertThat(broken.err()).contains("carries no install line").doesNotContain(REG_TOKEN);
        assertThat(broken.out()).isEmpty();
    }

    @Test
    void rotateTokenResolvesTheNameAndPrintsTheInstallLineAlone() {
        platform.answer("GET", "/system/api/targets", "[" + target("ABSENT", null) + "]");
        platform.answer("POST", "/system/api/targets/" + TARGET + "/registration-token", registration());

        Result rotated = run("targets", "rotate-token", "--target", "localhost");

        assertThat(rotated.exit()).as(rotated.err()).isZero();
        assertThat(rotated.out()).isEqualTo(INSTALL_LINE + System.lineSeparator());
        assertThat(rotated.err()).doesNotContain(REG_TOKEN).contains("localhost").contains(TARGET)
                .contains("shown only this once");
        assertThat(platform.requests("GET", "/system/api/targets")).hasSize(1);
        var posted = platform.requests("POST", "/system/api/targets/" + TARGET + "/registration-token");
        assertThat(posted).hasSize(1);
        assertThat(posted.getFirst().body()).isNullOrEmpty();
    }

    @Test
    void rotateTokenJsonIsTheServicesAnswer() throws Exception {
        platform.answer("POST", "/system/api/targets/" + TARGET + "/registration-token", registration());

        Result rotated = run("targets", "rotate-token", "--target", TARGET, "-o", "json");

        assertThat(rotated.exit()).as(rotated.err()).isZero();
        assertThat(JSON.readTree(rotated.out())).isEqualTo(JSON.readTree(registration()));
        assertThat(platform.requests("GET", "/system/api/targets")).isEmpty();
    }

    @Test
    void rotateTokenReinstallsARegisteredTarget() {
        platform.answer("POST", "/system/api/targets/" + TARGET + "/registration-token", registration());

        Result rotated = run("targets", "rotate-token", "--target", TARGET);

        assertThat(rotated.exit()).as(rotated.err()).isZero();
        assertThat(rotated.out()).isEqualTo(INSTALL_LINE + System.lineSeparator());
        var posted = platform.requests("POST", "/system/api/targets/" + TARGET + "/registration-token");
        assertThat(posted).hasSize(1);
        assertThat(posted.getFirst().body()).isNullOrEmpty();
    }

    @Test
    void rotateTokenWithSlotsSendsThemAsTheBody() throws Exception {
        platform.answer("POST", "/system/api/targets/" + TARGET + "/registration-token", registration());

        Result rotated = run("targets", "rotate-token", "--target", TARGET, "--slots", "8");

        assertThat(rotated.exit()).as(rotated.err()).isZero();
        var posted = platform.requests("POST", "/system/api/targets/" + TARGET + "/registration-token");
        assertThat(posted).hasSize(1);
        assertThat(JSON.readTree(posted.getFirst().body()).path("slots").asInt()).isEqualTo(8);
    }

    @Test
    void rotateTokenWithSlotsBelowTheReservationsSumIsRefused() {
        platform.answer("POST", "/system/api/targets/" + TARGET + "/registration-token", 400,
                "{\"message\":\"A slots total of 1 is below the reservations, which reserve 5 slot(s)\"}");

        Result refused = run("targets", "rotate-token", "--target", TARGET, "--slots", "1");

        assertThat(refused.exit()).isEqualTo(1);
        assertThat(refused.err()).contains("HTTP 400").contains("below the reservations");
        assertThat(refused.out()).isEmpty();
    }

    @Test
    void rotateTokenRefusedForAnAgent() {
        platform.answer("POST", "/system/api/targets/" + TARGET + "/registration-token", 403,
                "{\"message\":\"this credential is qits:agent\"}");

        Result refused = run("targets", "rotate-token", "--target", TARGET);

        assertThat(refused.exit()).isEqualTo(1);
        assertThat(refused.err()).contains("HTTP 403");
        assertThat(refused.out()).isEmpty();
    }

    @Test
    void rotateTokenHelpNamesTheReinstallAndNoLongerALREADY_REGISTERED() {
        Result help = run("targets", "rotate-token", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        assertThat(help.out()).contains("--slots").contains("REGISTERED target").contains("reinstalls its runner")
                .contains("HTTP 400");
        assertThat(help.out()).doesNotContain("ALREADY_REGISTERED");
    }

    @Test
    void createHelpNamesSlots() {
        Result help = run("targets", "create", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        assertThat(help.out()).contains("--slots");
    }

    @Test
    void theCommandsThatPrintATokenAreLocal() {
        for (Class<?> command : new Class<?>[] {TargetsCommand.CreateCommand.class,
                TargetsCommand.RotateTokenCommand.class}) {
            TuiCommand marker = command.getAnnotation(TuiCommand.class);
            assertThat(marker).as(command.getSimpleName()).isNotNull();
            assertThat(marker.interaction()).as(command.getSimpleName()).isEqualTo(Interaction.LOCAL);
        }
    }

    // --- docker (qits-1646) ---

    private static final String CONTAINER = "qits-system-runner-work-ws-1-a1b2c3d4";
    private static final String DOCKER = "/system/api/targets/" + TARGET + "/docker";

    @Test
    void dockerPsIsATableAndJson() throws Exception {
        platform.answer("GET", DOCKER + "/containers", "[{\"Names\":\"" + CONTAINER
                + "\",\"Image\":\"qits/workspace:2026\",\"Status\":\"Up 2 hours\"}]");

        Result table = run("targets", "docker", "ps", "--target", TARGET);
        assertThat(table.exit()).as(table.err()).isZero();
        assertThat(table.out()).contains("NAME").contains(CONTAINER).contains("Up 2 hours");

        Result json = run("targets", "docker", "ps", "--target", TARGET, "-o", "json");
        assertThat(JSON.readTree(json.out()).get(0).path("Image").asText()).isEqualTo("qits/workspace:2026");
    }

    @Test
    void dockerPsWithNoContainersSaysSo() {
        platform.answer("GET", DOCKER + "/containers", "[]");
        Result table = run("targets", "docker", "ps", "--target", TARGET);
        assertThat(table.exit()).as(table.err()).isZero();
        assertThat(table.out()).contains("No containers.");
    }

    @Test
    void dockerInspectPrintsTheRedactedInspect() throws Exception {
        platform.answer("GET", DOCKER + "/containers/" + CONTAINER,
                "{\"Id\":\"abc\",\"Config\":{\"Env\":[\"TOKEN=***\"]}}");

        Result inspect = run("targets", "docker", "inspect", "--target", TARGET, CONTAINER);

        assertThat(inspect.exit()).as(inspect.err()).isZero();
        assertThat(JSON.readTree(inspect.out()).path("Id").asText()).isEqualTo("abc");
    }

    @Test
    void dockerLogsByTargetReadsTheTextAndNamesATruncation() {
        platform.answer("GET", DOCKER + "/containers/" + CONTAINER + "/logs", 200, "line one\nline two",
                "X-Qits-Truncated", "true");

        Result logs = run("targets", "docker", "logs", "--target", TARGET, CONTAINER, "--tail", "50",
                "--since", "2026-10-23T00:00:00Z");

        assertThat(logs.exit()).as(logs.err()).isZero();
        assertThat(logs.out()).isEqualTo("line one\nline two\n");
        assertThat(logs.err()).contains("cut off at 1 MiB");
        assertThat(platform.requests("GET", DOCKER + "/containers/" + CONTAINER + "/logs").getFirst().query())
                .isEqualTo("tail=50&since=2026-10-23T00%3A00%3A00Z");
    }

    @Test
    void dockerLogsByLeaseReadsTheLeasesOwnLog() {
        platform.answer("GET", "/system/api/leases/" + LEASE + "/logs", 200, "the lease's own log");

        Result logs = run("targets", "docker", "logs", "--lease", LEASE);

        assertThat(logs.exit()).as(logs.err()).isZero();
        assertThat(logs.out()).isEqualTo("the lease's own log\n");
        assertThat(platform.requests("GET", "/system/api/leases/" + LEASE + "/logs")).isNotEmpty();
    }

    @Test
    void dockerLogsNeedsExactlyOneOfTargetOrLease() {
        Result neither = run("targets", "docker", "logs", CONTAINER);
        assertThat(neither.exit()).isEqualTo(2);
        assertThat(neither.err()).contains("--target").contains("--lease");

        Result both = run("targets", "docker", "logs", "--target", TARGET, "--lease", LEASE, CONTAINER);
        assertThat(both.exit()).isEqualTo(2);

        Result leaseWithName = run("targets", "docker", "logs", "--lease", LEASE, CONTAINER);
        assertThat(leaseWithName.exit()).isEqualTo(2);
        assertThat(leaseWithName.err()).contains("takes no container name");
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void dockerExecSendsArgvAndMapsTheExitCode() throws Exception {
        platform.answer("POST", DOCKER + "/containers/" + CONTAINER + "/exec",
                "{\"exitCode\":0,\"stdout\":\"hi\\n\",\"stderr\":\"\",\"truncated\":false}");

        Result exec = run("targets", "docker", "exec", "--target", TARGET, CONTAINER, "--", "echo", "hi");

        assertThat(exec.exit()).as(exec.err()).isZero();
        assertThat(exec.out()).isEqualTo("hi\n\n");
        JsonNode sent = JSON.readTree(platform.requests("POST", DOCKER + "/containers/" + CONTAINER + "/exec")
                .getFirst().body());
        assertThat(sent.path("argv")).isEqualTo(JSON.createArrayNode().add("echo").add("hi"));
    }

    @Test
    void dockerExecWithANonZeroExitCodeIsTheCommandsOwnExit() {
        platform.answer("POST", DOCKER + "/containers/" + CONTAINER + "/exec",
                "{\"exitCode\":3,\"stdout\":\"\",\"stderr\":\"boom\\n\",\"truncated\":false}");

        Result exec = run("targets", "docker", "exec", "--target", TARGET, CONTAINER, "--", "false");

        assertThat(exec.exit()).isEqualTo(3);
        assertThat(exec.err()).isEqualTo("boom\n\n");
    }

    @Test
    void dockerExecWithNoArgvIsRefusedBeforeAnyRequest() {
        Result exec = run("targets", "docker", "exec", "--target", TARGET, CONTAINER);
        assertThat(exec.exit()).isEqualTo(2);
        assertThat(exec.err()).contains("Name the command to run");
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void dockerStopAndRmPrintADoneMessage() {
        platform.answer("POST", DOCKER + "/containers/" + CONTAINER + "/stop",
                "{\"name\":\"" + CONTAINER + "\",\"output\":\"" + CONTAINER + "\"}");
        Result stop = run("targets", "docker", "stop", "--target", TARGET, CONTAINER);
        assertThat(stop.exit()).as(stop.err()).isZero();
        assertThat(stop.out()).contains("Stopped " + CONTAINER);

        platform.answer("DELETE", DOCKER + "/containers/" + CONTAINER,
                "{\"name\":\"" + CONTAINER + "\",\"output\":\"" + CONTAINER + "\"}");
        Result rm = run("targets", "docker", "rm", "--target", TARGET, CONTAINER);
        assertThat(rm.exit()).as(rm.err()).isZero();
        assertThat(rm.out()).contains("Removed " + CONTAINER);
    }

    @Test
    void dockerVolumesAndVolume() throws Exception {
        platform.answer("GET", DOCKER + "/volumes",
                "[{\"Name\":\"" + CONTAINER + "\",\"Driver\":\"local\",\"Scope\":\"local\",\"ownedBy\":\"mirror\"},"
                        + "{\"Name\":\"older\",\"Driver\":\"local\",\"Scope\":\"local\"}]");
        Result volumes = run("targets", "docker", "volumes", "--target", TARGET);
        assertThat(volumes.exit()).as(volumes.err()).isZero();
        assertThat(volumes.out()).contains("NAME").contains("OWNED BY").contains(CONTAINER).contains("local")
                .contains("mirror");
        // A service older than qits-3677 sends no ownedBy: the column says so with a dash.
        assertThat(volumes.out().lines().filter(line -> line.startsWith("older")).findFirst().orElseThrow())
                .endsWith("-");

        platform.answer("GET", DOCKER + "/volumes/" + CONTAINER,
                "{\"Name\":\"" + CONTAINER + "\",\"Mountpoint\":\"/var/lib/docker/volumes/x\"}");
        Result volume = run("targets", "docker", "volume", "--target", TARGET, CONTAINER);
        assertThat(volume.exit()).as(volume.err()).isZero();
        assertThat(JSON.readTree(volume.out()).path("Name").asText()).isEqualTo(CONTAINER);
    }

    @Test
    void dockerDfIsATableOfDockersOwnStringsAndJsonIsTheAnswer() throws Exception {
        String answer = """
                {"types":[{"Type":"Images","TotalCount":"3","Active":"1","Size":"2.1GB","Reclaimable":"1.4GB (66%)"},
                  {"Type":"Build Cache","TotalCount":"0","Active":"0","Size":"0B","Reclaimable":"0B"}]}""";
        platform.answer("GET", DOCKER + "/disk-usage", answer);

        Result df = run("targets", "docker", "df", "--target", TARGET);
        assertThat(df.exit()).as(df.err()).isZero();
        assertThat(df.out()).contains("TYPE").contains("TOTAL").contains("ACTIVE").contains("SIZE")
                .contains("RECLAIMABLE").contains("Images").contains("2.1GB").contains("1.4GB (66%)")
                .contains("Build Cache");

        Result json = run("targets", "docker", "df", "--target", TARGET, "-o", "json");
        assertThat(json.exit()).as(json.err()).isZero();
        assertThat(JSON.readTree(json.out())).isEqualTo(JSON.readTree(answer));
    }

    // --- docker gc and host cleanup (qits-4262) ---

    private static final String IMAGE_GC = """
            {"dryRun":true,"examined":3,"bytesReclaimed":0,
             "removed":[{"id":"sha256:aa","tags":[],"sizeBytes":187000000,"reason":"DANGLING"}],
             "kept":[{"id":"sha256:bb","tags":["a:1"],"sizeBytes":2100000000,"reason":"IN_USE"},
                     {"id":"sha256:cc","tags":["a:0"],"sizeBytes":2000000000,"reason":"OUT_OF_SCOPE"}],
             "failed":[],"scope":"OWN","targetId":"%s"}""".formatted(TARGET);

    @Test
    void dockerGcImagesIsADryRunUnlessToldOtherwise() throws Exception {
        platform.answer("POST", DOCKER + "/gc/images", IMAGE_GC);

        Result gc = run("targets", "docker", "gc", "images", "--target", TARGET);

        assertThat(gc.exit()).as(gc.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("POST", DOCKER + "/gc/images").getFirst().body());
        assertThat(sent.path("dryRun").isBoolean()).isTrue();
        assertThat(sent.path("dryRun").asBoolean()).isTrue();
        assertThat(sent.has("minAge")).isFalse();
        assertThat(sent.path("keep").isArray()).isTrue();
        assertThat(sent.path("keepPrefixes").isArray()).isTrue();
        assertThat(gc.out()).contains("scope: OWN").contains("dry run: yes").contains("examined: 3")
                .contains("ACTION").contains("DANGLING").contains("IN_USE").contains("OUT_OF_SCOPE")
                .contains("would reclaim: 178.3 MiB");
    }

    @Test
    void dockerGcImagesNoDryRunRemovesAndSendsTheOptions() throws Exception {
        platform.answer("POST", DOCKER + "/gc/images", IMAGE_GC.replace("\"dryRun\":true", "\"dryRun\":false")
                .replace("\"bytesReclaimed\":0", "\"bytesReclaimed\":187000000"));

        Result gc = run("targets", "docker", "gc", "images", "--target", TARGET, "--no-dry-run", "--min-age", "PT6H",
                "--keep", "a:1", "--keep", "b:2", "--keep-prefix", "reg/x:");

        assertThat(gc.exit()).as(gc.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("POST", DOCKER + "/gc/images").getFirst().body());
        assertThat(sent.path("dryRun").asBoolean(true)).isFalse();
        assertThat(sent.path("minAge").asText()).isEqualTo("PT6H");
        assertThat(sent.path("keep")).extracting(JsonNode::asText).containsExactly("a:1", "b:2");
        assertThat(sent.path("keepPrefixes")).extracting(JsonNode::asText).containsExactly("reg/x:");
        assertThat(gc.out()).contains("dry run: no").contains("reclaimed: 178.3 MiB").doesNotContain("would reclaim");
    }

    @Test
    void dockerGcDryRunFalseAlsoRemoves() throws Exception {
        platform.answer("POST", DOCKER + "/gc/volumes", "{\"dryRun\":false,\"scope\":\"NODE\"}");

        Result gc = run("targets", "docker", "gc", "volumes", "--target", TARGET, "--dry-run=false");

        assertThat(gc.exit()).as(gc.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("POST", DOCKER + "/gc/volumes").getFirst().body());
        assertThat(sent.path("dryRun").asBoolean(true)).isFalse();
    }

    @Test
    void dockerGcImagesJsonIsTheReportAndABadMinAgeIsAUsageErrorBeforeAnyRequest() throws Exception {
        platform.answer("POST", DOCKER + "/gc/images", IMAGE_GC);

        Result json = run("targets", "docker", "gc", "images", "--target", TARGET, "-o", "json");
        assertThat(json.exit()).as(json.err()).isZero();
        assertThat(JSON.readTree(json.out())).isEqualTo(JSON.readTree(IMAGE_GC));

        platform.requests.clear();
        Result bad = run("targets", "docker", "gc", "images", "--target", TARGET, "--min-age", "6h");
        assertThat(bad.exit()).isEqualTo(2);
        assertThat(bad.err()).contains("--min-age").contains("ISO-8601");
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void dockerGcVolumesCountsByReason() throws Exception {
        platform.answer("POST", DOCKER + "/gc/volumes", """
                {"dryRun":true,"examined":3,"removedByReason":{"ANONYMOUS_UNUSED":2},"keptByReason":{"NAMED":1},
                 "removed":[{"name":"a","reason":"ANONYMOUS_UNUSED"},{"name":"b","reason":"ANONYMOUS_UNUSED"}],
                 "kept":[{"name":"c","reason":"NAMED"}],
                 "failed":[{"name":"d","error":"in use"}],"scope":"NODE","targetId":"%s"}""".formatted(TARGET));

        Result gc = run("targets", "docker", "gc", "volumes", "--target", TARGET, "--min-age", "PT1H");

        assertThat(gc.exit()).as(gc.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("POST", DOCKER + "/gc/volumes").getFirst().body());
        assertThat(sent.path("minAge").asText()).isEqualTo("PT1H");
        assertThat(sent.path("dryRun").asBoolean()).isTrue();
        assertThat(gc.out()).contains("scope: NODE").containsPattern("removed\\s+ANONYMOUS_UNUSED\\s+2")
                .containsPattern("kept\\s+NAMED\\s+1").contains("d: in use");
    }

    @Test
    void dockerGcBuildCacheSendsTheSizesAndPrintsTheHostAndEachBuilder() throws Exception {
        platform.answer("POST", DOCKER + "/gc/build-cache", """
                {"dryRun":false,"host":{"reclaimedBytes":2147483648,"detail":"pruned","error":null},
                 "builders":[{"container":"buildkit-1","reclaimedBytes":0,"detail":null,"error":"boom"}],
                 "scope":"OWN","targetId":"%s"}""".formatted(TARGET));

        Result gc = run("targets", "docker", "gc", "build-cache", "--target", TARGET, "--no-dry-run",
                "--keep-storage-bytes", "1000", "--builder-keep-storage-bytes", "0");

        assertThat(gc.exit()).as(gc.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("POST", DOCKER + "/gc/build-cache").getFirst().body());
        assertThat(sent.path("dryRun").asBoolean(true)).isFalse();
        assertThat(sent.path("keepStorageBytes").asLong(-1)).isEqualTo(1000);
        assertThat(sent.path("builderKeepStorageBytes").asLong(-1)).isZero();
        assertThat(gc.out()).containsPattern("host\\s+2.0 GiB\\s+pruned").containsPattern("buildkit-1\\s+0 B\\s+failed: boom");

        platform.requests.clear();
        Result plain = run("targets", "docker", "gc", "build-cache", "--target", TARGET);
        JsonNode dry = JSON.readTree(platform.requests("POST", DOCKER + "/gc/build-cache").getFirst().body());
        assertThat(dry.path("dryRun").asBoolean()).isTrue();
        assertThat(dry.has("keepStorageBytes")).isFalse();
        assertThat(dry.has("builderKeepStorageBytes")).isFalse();
        assertThat(run("targets", "docker", "gc", "build-cache", "--target", TARGET, "--keep-storage-bytes", "-1")
                .exit()).isEqualTo(2);
    }

    @Test
    void dockerGcWaitsLongerThanTheServiceDoes() {
        assertThat(TargetsApi.GC_TIMEOUT).isGreaterThan(java.time.Duration.ofSeconds(615));
    }

    @Test
    void dockerGcBareAsksForACommand() {
        Result bare = run("targets", "docker", "gc");
        assertThat(bare.exit()).isEqualTo(2);
        assertThat(bare.err()).contains("Name a command");
    }

    @Test
    void updateHostCleanupSendsTheScopeAndRefusesOthers() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--host-cleanup", "node");
        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("hostCleanup").asText()).isEqualTo("NODE");
        assertThat(sent.size()).isEqualTo(1);

        platform.requests.clear();
        Result bad = run("targets", "update", "--target", TARGET, "--host-cleanup", "ALL");
        assertThat(bad.exit()).isEqualTo(2);
        assertThat(bad.err()).contains("--host-cleanup").contains("OWN or NODE");
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void listAndShowPrintTheHostCleanupScope() {
        String node = target("PRESENT", null).replace("\"quarantined\":false", "\"hostCleanup\":\"NODE\",\"quarantined\":false");
        platform.answer("GET", "/system/api/targets", "[" + node + "]");
        platform.answer("GET", "/system/api/targets/" + TARGET, node);

        Result list = run("targets", "list");
        assertThat(list.exit()).as(list.err()).isZero();
        assertThat(list.out()).contains("HOST CLEANUP").containsPattern("\\bNODE\\b");
        Result show = run("targets", "show", "--target", TARGET);
        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("host cleanup\\s+NODE");
    }

    @Test
    void dockerDfWaitsLongerThanTheServiceDoes() {
        // The service waits up to 135 s on the runner; the CLI must still be listening for its 504.
        assertThat(TargetsApi.DISK_USAGE_TIMEOUT).isGreaterThanOrEqualTo(java.time.Duration.ofSeconds(140));
    }

    private static final String VOLUMES = "[{\"Name\":\"big\",\"Driver\":\"local\",\"Scope\":\"local\",\"ownedBy\":\"label\"},"
            + "{\"Name\":\"unmeasured\",\"Driver\":\"local\",\"Scope\":\"local\",\"ownedBy\":\"mirror\"},"
            + "{\"Name\":\"unlisted\",\"Driver\":\"local\",\"Scope\":\"local\",\"ownedBy\":\"label\"}]";
    private static final String SIZES = """
            {"volumes":[{"name":"big","ownedBy":"label","sizeBytes":1500000000,"links":2},
              {"name":"unmeasured","ownedBy":"mirror","sizeBytes":null,"links":null}]}""";

    private static String line(String out, String name) {
        return out.lines().filter(l -> l.startsWith(name + " ")).findFirst().orElseThrow();
    }

    @Test
    void dockerVolumesSizeJoinsTheSizesByNameWithADashForNullOrMissing() {
        platform.answer("GET", DOCKER + "/volumes", VOLUMES);
        platform.answer("GET", DOCKER + "/volume-sizes", SIZES);

        Result sized = run("targets", "docker", "volumes", "--target", TARGET, "--size");

        assertThat(sized.exit()).as(sized.err()).isZero();
        assertThat(sized.err()).isEmpty();
        assertThat(sized.out().lines().findFirst().orElseThrow()).contains("OWNED BY").endsWith("SIZE");
        assertThat(line(sized.out(), "big")).endsWith("1.5GB");
        // null: docker did not measure it; absent from the answer: docker did not list it
        assertThat(line(sized.out(), "unmeasured")).endsWith("-");
        assertThat(line(sized.out(), "unlisted")).endsWith("-");
        assertThat(platform.requests("GET", DOCKER + "/volume-sizes")).hasSize(1);
    }

    @Test
    void dockerVolumesWithoutSizeMakesNoSizeCall() {
        platform.answer("GET", DOCKER + "/volumes", VOLUMES);
        platform.answer("GET", DOCKER + "/volume-sizes", SIZES);

        Result plain = run("targets", "docker", "volumes", "--target", TARGET);

        assertThat(plain.exit()).as(plain.err()).isZero();
        assertThat(plain.out()).doesNotContain("SIZE");
        assertThat(platform.requests("GET", DOCKER + "/volume-sizes")).isEmpty();
    }

    @Test
    void dockerVolumesSizeJsonAddsSizeBytesAndLinksToEachRow() throws Exception {
        platform.answer("GET", DOCKER + "/volumes", VOLUMES);
        platform.answer("GET", DOCKER + "/volume-sizes", SIZES);

        Result json = run("targets", "docker", "volumes", "--target", TARGET, "--size", "-o", "json");

        assertThat(json.exit()).as(json.err()).isZero();
        JsonNode rows = JSON.readTree(json.out());
        assertThat(rows).hasSize(3);
        assertThat(rows.get(0).path("Name").asText()).isEqualTo("big");
        assertThat(rows.get(0).path("ownedBy").asText()).isEqualTo("label");
        assertThat(rows.get(0).path("sizeBytes").asLong()).isEqualTo(1500000000L);
        assertThat(rows.get(0).path("links").asLong()).isEqualTo(2);
        for (int i = 1; i < 3; i++) {
            assertThat(rows.get(i).has("sizeBytes")).isTrue();
            assertThat(rows.get(i).path("sizeBytes").isNull()).isTrue();
            assertThat(rows.get(i).path("links").isNull()).isTrue();
        }

        Result plain = run("targets", "docker", "volumes", "--target", TARGET, "-o", "json");
        assertThat(JSON.readTree(plain.out()).get(0).has("sizeBytes")).isFalse();
    }

    @Test
    void dockerVolumesSizeSaysWhenDockersAnswerWasCutOff() {
        platform.answer("GET", DOCKER + "/volumes", VOLUMES);
        platform.answer("GET", DOCKER + "/volume-sizes", """
                {"volumes":[{"name":"big","ownedBy":"label","sizeBytes":48000000,"links":1}],"truncated":true}""");

        Result sized = run("targets", "docker", "volumes", "--target", TARGET, "--size");

        assertThat(sized.exit()).as(sized.err()).isZero();
        assertThat(line(sized.out(), "big")).endsWith("48MB");
        assertThat(line(sized.out(), "unlisted")).endsWith("-");
        assertThat(sized.err()).contains("cut off");
    }

    @ParameterizedTest
    @CsvSource({"504, did not answer in time", "403, HTTP 403", "502, DOCKER_FAILED"})
    void dockerVolumesSizeFallsBackToThePlainListingWhenSizesCannotBeRead(int status, String why) {
        platform.answer("GET", DOCKER + "/volumes", VOLUMES);
        platform.answer("GET", DOCKER + "/volume-sizes", status,
                "{\"code\":\"X\",\"message\":\"no sizes\"}");

        Result sized = run("targets", "docker", "volumes", "--target", TARGET, "--size");

        assertThat(sized.exit()).as(sized.err()).isZero();
        assertThat(sized.out()).contains("OWNED BY").doesNotContain("SIZE").contains("unlisted");
        assertThat(sized.err().lines().toList()).singleElement().asString()
                .startsWith("Sizes unavailable: ").contains(why);
    }

    @Test
    void dockerVolumesSizeExplainsAClientTimeoutAndWaitsLongerThanTheService() {
        assertThat(TargetDockerCommand.VolumesCommand.sizesUnavailable(
                CliFailure.retryable("Cannot reach http://x: request timed out")))
                .startsWith("Cannot reach").contains("timed out");
        assertThat(TargetsApi.DISK_USAGE_TIMEOUT).isGreaterThan(java.time.Duration.ofSeconds(135));
    }

    @ParameterizedTest
    @CsvSource({"0, 0B", "999, 999B", "1000, 1kB", "48000000, 48MB", "1500000000, 1.5GB", "1234567, 1.235MB",
            "2147483648, 2.147GB"})
    void dockerVolumeSizesAreInDockersDecimalUnits(long bytes, String printed) {
        assertThat(TargetDockerCommand.VolumesCommand.humanSize(bytes)).isEqualTo(printed);
    }

    @Test
    void dockerAuditIsATableNewestFirstWithTheLimitAsQuery() {
        platform.answer("GET", DOCKER + "/audit", """
                [{"id":"00000000-0000-4000-8000-000000000060","at":"2026-10-23T09:00:00Z","actor":"agent",
                  "roles":"qits:admin","targetId":"%s","leaseId":null,"operation":"DOCKER_LOGS",
                  "resource":"%s","args":{"tail":50},"outcome":"OK","detail":null}]
                """.formatted(TARGET, CONTAINER));

        Result audit = run("targets", "docker", "audit", "--target", TARGET, "--limit", "20");

        assertThat(audit.exit()).as(audit.err()).isZero();
        assertThat(audit.out()).contains("OPERATION").contains("DOCKER_LOGS").contains(CONTAINER).contains("OK");
        assertThat(platform.requests("GET", DOCKER + "/audit").getFirst().query()).isEqualTo("limit=20");
    }

    @Test
    void dockerHelpNamesTheRolesAndTheAudit() {
        Result help = run("targets", "docker", "ps", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        String text = help.out().replaceAll("\\s+", " ");
        assertThat(text).contains("qits:desk-admin").contains("target_audit").contains("redacts");
    }

    // --- release memory (qits-3532) ---

    private static final String CAPACITY = "/system/api/targets/capacity";

    /** The target with {@code "releaseMemory": <json>}; the plain {@link #target} sends no such field. */
    private static String targetWithReleaseMemory(String json) {
        String plain = target("PRESENT", null);
        String end = "\"createdAt\":\"2026-10-20T00:00:00Z\"}";
        assertThat(plain).contains(end);
        return plain.replace(end, "\"createdAt\":\"2026-10-20T00:00:00Z\",\"releaseMemory\":" + json + "}");
    }

    private static final String HALF_LEASED = "{\"total\":8000,\"used\":4000,\"free\":4000}";

    private static String capacity(int queued) {
        return """
                {"slotType":"RELEASE","held":4000,"queued":%d,"grantable":4000,
                 "targets":[{"id":"%s","name":"localhost","held":4000,"grantable":4000,"detail":null}]}
                """.formatted(queued, TARGET);
    }

    @Test
    void listShowsADashForATargetThatOffersNoReleaseMemoryAndReadsNoQueue() {
        platform.answer("GET", "/system/api/targets", "[" + targetWithReleaseMemory("null") + ","
                + target("PRESENT", null).replace("\"name\":\"localhost\"", "\"name\":\"older\"") + "]");

        Result table = run("targets", "list");

        assertThat(table.exit()).as(table.err()).isZero();
        assertThat(table.out()).contains("RELEASE MEMORY (leased/offered)");
        assertThat(table.out()).containsPattern("localhost\\s+yes\\s+2026.1023.1\\s+ws 1/2, desk 0/1, "
                + "total 1/6\\s+-\\s+claude:PRESENT");
        assertThat(table.out()).containsPattern("older\\s+yes\\s+2026.1023.1\\s+ws 1/2, desk 0/1, "
                + "total 1/6\\s+-\\s+claude:PRESENT");
        assertThat(table.out()).doesNotContain("queue");
        assertThat(platform.requests("GET", CAPACITY)).isEmpty();
    }

    @Test
    void listShowsLeasedOverOfferedAndNoQueueLineWhileNothingWaits() {
        platform.answer("GET", "/system/api/targets", "[" + targetWithReleaseMemory(HALF_LEASED) + "]");
        platform.answer("GET", CAPACITY, capacity(0));

        Result table = run("targets", "list");

        assertThat(table.exit()).as(table.err()).isZero();
        assertThat(table.out()).containsPattern("total 1/6\\s+4000/8000 MB\\s+claude:PRESENT");
        assertThat(table.out()).doesNotContain("queue");
        assertThat(platform.requests("GET", CAPACITY).getFirst().query()).isEqualTo("slotType=RELEASE");
    }

    @Test
    void listNamesTheQueuedReleaseLeases() {
        platform.answer("GET", "/system/api/targets", "[" + targetWithReleaseMemory(
                "{\"total\":8000,\"used\":8000,\"free\":0}") + "]");
        platform.answer("GET", CAPACITY, capacity(2));

        Result table = run("targets", "list");

        assertThat(table.exit()).as(table.err()).isZero();
        assertThat(table.out()).contains("8000/8000 MB");
        assertThat(table.out()).endsWith("\n2 release leases wait in the queue for release memory.\n");
    }

    @Test
    void listSaysOneQueuedReleaseLeaseInTheSingular() {
        platform.answer("GET", "/system/api/targets", "[" + targetWithReleaseMemory(HALF_LEASED) + "]");
        platform.answer("GET", CAPACITY, capacity(1));

        Result table = run("targets", "list");

        assertThat(table.exit()).as(table.err()).isZero();
        assertThat(table.out()).contains("1 release lease waits in the queue for release memory.");
    }

    @Test
    void listFailsWhenTheQueueReadIsRefused() {
        platform.answer("GET", "/system/api/targets", "[" + targetWithReleaseMemory(HALF_LEASED) + "]");
        platform.answer("GET", CAPACITY, 403, "{\"message\":\"Not Allowed\"}");

        Result table = run("targets", "list");

        assertThat(table.exit()).isEqualTo(1);
        assertThat(table.err()).contains("403");
    }

    @Test
    void listJsonIsTheServicesAnswerWithReleaseMemoryAndReadsNoQueue() throws Exception {
        String answer = "[" + targetWithReleaseMemory(HALF_LEASED) + "]";
        platform.answer("GET", "/system/api/targets", answer);

        Result json = run("targets", "list", "-o", "json");

        assertThat(json.exit()).as(json.err()).isZero();
        assertThat(JSON.readTree(json.out())).isEqualTo(JSON.readTree(answer));
        assertThat(platform.requests("GET", CAPACITY)).isEmpty();
    }

    @Test
    void showPrintsOfferedLeasedFreeAndTheQueue() {
        platform.answer("GET", "/system/api/targets/" + TARGET, targetWithReleaseMemory(HALF_LEASED));
        platform.answer("GET", CAPACITY, capacity(3));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("release memory\\s+offered 8000 MB, leased 4000 MB, free 4000 MB");
        assertThat(show.out()).containsPattern(
                "release queue\\s+3 release leases wait for release memory on any target");
    }

    @Test
    void showSaysAnEmptyQueue() {
        platform.answer("GET", "/system/api/targets/" + TARGET, targetWithReleaseMemory(HALF_LEASED));
        platform.answer("GET", CAPACITY, capacity(0));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("release queue\\s+empty");
    }

    @Test
    void showSaysNoneForATargetThatOffersNoneAndReadsNoQueue() {
        platform.answer("GET", "/system/api/targets/" + TARGET, targetWithReleaseMemory("null"));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).containsPattern("release memory\\s+none");
        assertThat(show.out()).doesNotContain("release queue");
        assertThat(platform.requests("GET", CAPACITY)).isEmpty();
    }

    @Test
    void showLeavesReleaseMemoryOutWhenAnOlderServiceSendsNone() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result show = run("targets", "show", "--target", TARGET);

        assertThat(show.exit()).as(show.err()).isZero();
        assertThat(show.out()).doesNotContain("release");
        assertThat(platform.requests("GET", CAPACITY)).isEmpty();
    }

    @Test
    void showJsonIsTheServicesAnswerAndReadsNoQueue() throws Exception {
        String answer = targetWithReleaseMemory(HALF_LEASED);
        platform.answer("GET", "/system/api/targets/" + TARGET, answer);

        Result json = run("targets", "show", "--target", TARGET, "-o", "json");

        assertThat(json.exit()).as(json.err()).isZero();
        assertThat(JSON.readTree(json.out())).isEqualTo(JSON.readTree(answer));
        assertThat(platform.requests("GET", CAPACITY)).isEmpty();
    }

    @Test
    void recalculatePrintsReleaseMemoryWithoutReadingTheQueue() {
        platform.answer("POST", "/system/api/targets/" + TARGET + "/slots/recalculate",
                targetWithReleaseMemory(HALF_LEASED));

        Result recalculated = run("targets", "recalculate", "--target", TARGET);

        assertThat(recalculated.exit()).as(recalculated.err()).isZero();
        assertThat(recalculated.out()).containsPattern("release memory\\s+offered 8000 MB");
        assertThat(recalculated.out()).doesNotContain("release queue");
        assertThat(platform.requests("GET", CAPACITY)).isEmpty();
    }

    @Test
    void updateSendsTheReleaseMemoryAndPrintsIt() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET,
                targetWithReleaseMemory("{\"total\":8000,\"used\":0,\"free\":8000}"));

        Result updated = run("targets", "update", "--target", TARGET, "--release-memory", " 8000 ");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent).isEqualTo(JSON.readTree("{\"releaseMemory\":8000}"));
        assertThat(updated.out()).contains("Target localhost: ")
                .contains("Release memory: offered 8000 MB, leased 0 MB, free 8000 MB.");
    }

    @Test
    void updateReleaseMemoryNoneSendsAnExplicitNullAndSaysNone() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, targetWithReleaseMemory("null"));

        Result updated = run("targets", "update", "--target", TARGET, "--release-memory", "NONE");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.has("releaseMemory")).isTrue();
        assertThat(sent.path("releaseMemory").isNull()).isTrue();
        assertThat(updated.out()).contains("Release memory: none.");
    }

    @Test
    void updateReleaseMemoryZeroIsSentAsZero() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, targetWithReleaseMemory("null"));

        Result updated = run("targets", "update", "--target", TARGET, "--release-memory", "0");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.path("releaseMemory").isInt()).isTrue();
        assertThat(sent.path("releaseMemory").asInt()).isZero();
    }

    @Test
    void updateWithoutReleaseMemoryOmitsItAndPrintsNoReleaseLine() throws Exception {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, targetWithReleaseMemory(HALF_LEASED));

        Result updated = run("targets", "update", "--target", TARGET, "--slots", "4");

        assertThat(updated.exit()).as(updated.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("PATCH", "/system/api/targets/" + TARGET).getFirst().body());
        assertThat(sent.has("releaseMemory")).isFalse();
        assertThat(updated.out()).doesNotContain("Release memory");
    }

    @Test
    void updateReleaseMemoryAgainstAnOlderServicePrintsNoReleaseLine() {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, target("PRESENT", null));

        Result updated = run("targets", "update", "--target", TARGET, "--release-memory", "8000");

        assertThat(updated.exit()).as(updated.err()).isZero();
        assertThat(updated.out()).contains("Target localhost: ").doesNotContain("Release memory");
    }

    @Test
    void updateReleaseMemoryJsonIsTheServicesAnswer() throws Exception {
        String answer = targetWithReleaseMemory("{\"total\":8000,\"used\":0,\"free\":8000}");
        platform.answer("PATCH", "/system/api/targets/" + TARGET, answer);

        Result json = run("targets", "update", "--target", TARGET, "--release-memory", "8000", "-o", "json");

        assertThat(json.exit()).as(json.err()).isZero();
        assertThat(JSON.readTree(json.out())).isEqualTo(JSON.readTree(answer));
    }

    @Test
    void anInvalidReleaseMemoryIsAUsageErrorBeforeAnyRequest() {
        for (String invalid : new String[] {"-1", "8g", "1.5", "", "99999999999"}) {
            Result refused = run("targets", "update", "--target", TARGET, "--release-memory", invalid);

            assertThat(refused.exit()).as(invalid).isEqualTo(2);
            assertThat(refused.err()).as(invalid).contains("--release-memory must be a whole number of MB, 0 or more, "
                    + "or `none`, not '" + invalid + "'.");
        }
        assertThat(platform.requests("PATCH", "/system/api/targets/" + TARGET)).isEmpty();
    }

    @Test
    void updateReleaseMemoryRefusedByTheServicePrintsItsMessageAndExitsOne() {
        String message = "Target localhost holds at most 27000 MB of release memory (its memory less its node "
                + "memory reserve), not 64000";
        platform.answer("PATCH", "/system/api/targets/" + TARGET, 400,
                "{\"code\":\"RELEASE_MEMORY_EXCEEDS_MEMORY\",\"message\":\"" + message + "\"}");

        Result refused = run("targets", "update", "--target", TARGET, "--release-memory", "64000");

        assertThat(refused.exit()).isEqualTo(1);
        assertThat(refused.err()).contains("400").contains(message);
        assertThat(refused.out()).isEmpty();
    }

    @Test
    void updateReleaseMemoryRefusedForAnAgentSaysSo() {
        platform.answer("PATCH", "/system/api/targets/" + TARGET, 403, "{\"message\":\"Not Allowed\"}");

        Result refused = run("targets", "update", "--target", TARGET, "--release-memory", "8000");

        assertThat(refused.exit()).isEqualTo(1);
        assertThat(refused.err()).contains("403");
    }

    @Test
    void updateHelpNamesTheReleaseMemoryItsRefusalAndTheRoles() {
        Result help = run("targets", "update", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        // picocli may break a line after a role's colon: "qits: desk".
        String text = help.out().replaceAll("\\s+", " ").replace("qits: ", "qits:");
        assertThat(text).contains("--release-memory=<MB>|none").contains("RELEASE_MEMORY_EXCEEDS_MEMORY")
                .contains("releaseMemory?").contains("qits:desk-admin, qits:desk or qits:system");
    }

    @Test
    void theNothingToChangeMessageNamesReleaseMemory() {
        Result nothing = run("targets", "update", "--target", TARGET);

        assertThat(nothing.exit()).isEqualTo(2);
        assertThat(nothing.err()).contains("--release-memory");
    }

    @Test
    void listAndShowHelpNameTheQueueRead() {
        for (String command : new String[] {"list", "show"}) {
            Result help = run("targets", command, "--help");

            assertThat(help.exit()).as(help.err()).isZero();
            assertThat(help.out().replaceAll("\\s+", " ")).as(command)
                    .contains("/system/api/targets/capacity?slotType=RELEASE");
        }
    }

    private static final String RELEASE_LEASE = "00000000-0000-4000-8000-000000000050";

    private static String releaseLease(String state, String targetId) {
        return """
                {"id":"%s","slotType":"RELEASE","ownerApp":"qits-release","ownerRef":"rr-7-build","projectId":null,
                 "workKey":"rel-qits-rr-7","targetId":%s,"priority":0,"state":"%s","detail":null,
                 "requestedAt":"2026-10-23T09:00:00Z","grantedAt":null,"startedAt":null,"endedAt":null,
                 "resolvers":[],"resolversStale":false,"releaseMemory":4000}
                """.formatted(RELEASE_LEASE, quoted(targetId), state);
    }

    @Test
    void leasesShowAReleaseLeasesWorkKeyMemoryAndState() {
        platform.answer("GET", "/system/api/leases", "[" + releaseLease("RUNNING", TARGET) + ","
                + releaseLease("QUEUED", null).replace(RELEASE_LEASE, "00000000-0000-4000-8000-000000000051")
                + "," + lease("RUNNING", null) + "]");

        Result leases = run("targets", "leases");

        assertThat(leases.exit()).as(leases.err()).isZero();
        assertThat(leases.out()).containsPattern("WORK\\s+STATE\\s+RELEASE MEMORY\\s+DETAIL");
        assertThat(leases.out()).containsPattern(RELEASE_LEASE
                + "\\s+RELEASE\\s+qits-release/rr-7-build\\s+rel-qits-rr-7\\s+RUNNING\\s+4000 MB\\s+-");
        assertThat(leases.out()).containsPattern("rel-qits-rr-7\\s+QUEUED\\s+4000 MB");
        assertThat(leases.out()).containsPattern("qits-workspaces/run-7\\s+-\\s+RUNNING\\s+-\\s+-");
    }

    @Test
    void leasesTakeReleaseAsASlotType() {
        platform.answer("GET", "/system/api/leases", "[" + releaseLease("QUEUED", null) + "]");

        Result leases = run("targets", "leases", "--type", "release", "--state", "QUEUED");

        assertThat(leases.exit()).as(leases.err()).isZero();
        assertThat(leases.out()).contains("rel-qits-rr-7").contains("QUEUED");
        assertThat(platform.requests("GET", "/system/api/leases").getFirst().query())
                .isEqualTo("slotType=release&state=QUEUED");
    }

    @Test
    void leasesShowZeroMegabytesForACheckoutStep() {
        platform.answer("GET", "/system/api/leases",
                "[" + releaseLease("RUNNING", TARGET).replace("\"releaseMemory\":4000", "\"releaseMemory\":0") + "]");

        Result leases = run("targets", "leases");

        assertThat(leases.exit()).as(leases.err()).isZero();
        assertThat(leases.out()).containsPattern("RUNNING\\s+0 MB");
    }

    @Test
    void leasesJsonIsTheServicesAnswer() throws Exception {
        String answer = "[" + releaseLease("RUNNING", TARGET) + "]";
        platform.answer("GET", "/system/api/leases", answer);

        Result json = run("targets", "leases", "-o", "json");

        assertThat(json.exit()).as(json.err()).isZero();
        assertThat(JSON.readTree(json.out())).isEqualTo(JSON.readTree(answer));
    }

    @Test
    void leaseShowPrintsTheReleaseMemoryOfAReleaseLeaseOnly() {
        platform.answer("GET", "/system/api/leases/" + RELEASE_LEASE, releaseLease("RUNNING", TARGET));
        platform.answer("GET", "/system/api/leases/" + LEASE, lease("RUNNING", null));

        Result release = run("targets", "leases", "show", RELEASE_LEASE);
        Result agent = run("targets", "leases", "show", LEASE);

        assertThat(release.exit()).as(release.err()).isZero();
        assertThat(release.out()).containsPattern("work\\s+rel-qits-rr-7").containsPattern("release memory\\s+4000 MB");
        assertThat(agent.exit()).as(agent.err()).isZero();
        assertThat(agent.out()).doesNotContain("release memory");
    }

    @Test
    void leasesHelpNamesReleaseAsASlotType() {
        Result help = run("targets", "leases", "--help");

        assertThat(help.exit()).as(help.err()).isZero();
        assertThat(help.out()).contains("workspace|desk|release").contains("--type release");
    }
}
