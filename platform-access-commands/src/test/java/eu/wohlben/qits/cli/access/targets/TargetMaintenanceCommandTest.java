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
import java.time.ZoneId;
import java.time.ZoneOffset;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/**
 * {@code qits targets maintenance …} as a person types it, and the maintenance that {@code qits targets
 * list} and {@code show} print (qits-3705), against a fake edge.
 */
class TargetMaintenanceCommandTest {

    private static final Instant T0 = Instant.parse("2026-12-17T10:00:00Z");
    private static final ObjectMapper JSON = new ObjectMapper();
    private static final String TARGET = "00000000-0000-4000-8000-000000000030";
    private static final String SCHEDULE = "00000000-0000-4000-8000-000000000003";
    private static final String MAINTENANCE = "/system/api/targets/" + TARGET + "/maintenance";

    @TempDir
    Path home;

    private FakeIdp idp;
    private FakePlatform platform;
    private final Map<String, String> env = new HashMap<>();

    record Result(int exit, String out, String err) {
    }

    @BeforeEach
    void start() throws Exception {
        idp = new FakeIdp();
        platform = new FakePlatform();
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
        FakeTime time = new FakeTime(T0);
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        CliContext context = new CliContext(Map.copyOf(env), InputStream.nullInputStream(),
                new PrintStream(out, true, StandardCharsets.UTF_8), new PrintStream(err, true, StandardCharsets.UTF_8),
                time, time, TokenClient::new, stop -> { });
        int exit = TestCli.execute(context, args);
        return new Result(exit, out.toString(StandardCharsets.UTF_8), err.toString(StandardCharsets.UTF_8));
    }

    private JsonNode sent(String method, String path) throws Exception {
        return JSON.readTree(platform.requests(method, path).getFirst().body());
    }

    private static String target(String maintenance, String window, String schedules) {
        return """
                {"id":"%s","name":"lab","slotsTotal":4,"reservations":{},"used":{},"login":{},
                 "connected":true,"connectionState":"CONNECTED","quarantined":false,"runnerVersion":"1",
                 "maintenance":%s,"maintenanceWindow":%s,"maintenanceSchedules":%s}
                """.formatted(TARGET, maintenance, window, schedules);
    }

    private static final String NOT_HELD = """
            {"active":false,"kind":null,"reason":null,"startedAt":null,"until":null,"startedBy":null,
             "leases":null,"scheduleId":null}""";

    private static String held(String until) {
        return """
                {"active":true,"kind":"AD_HOC","reason":"kernel upgrade","startedAt":"2026-12-17T10:00:00Z",
                 "until":%s,"startedBy":"an-operator","leases":"DRAIN","scheduleId":null}"""
                .formatted(until == null ? "null" : "\"" + until + "\"");
    }

    private static String window(String startsAt, String until, boolean active) {
        return """
                {"startsAt":"%s","until":%s,"reason":"kernel upgrade","leases":"DRAIN","setBy":"an-operator",
                 "setAt":"2026-12-17T10:00:00Z","active":%s}"""
                .formatted(startsAt, until == null ? "null" : "\"" + until + "\"", active);
    }

    private static final String SCHEDULES = """
            [{"id":"%s","days":["SATURDAY","SUNDAY"],"start":"22:00","end":"06:00","zone":"Europe/Berlin",
              "reason":"nightly backups","createdBy":"an-operator","createdAt":"2026-12-01T00:00:00Z",
              "nextStartsAt":"2026-12-19T21:00:00Z"}]""".formatted(SCHEDULE);

    // --- start ---

    @Test
    void startSendsAnUntilCountedFromNowAndNoLeasesSoTheServiceDrains() throws Exception {
        platform.answer("POST", MAINTENANCE, target(held("2026-12-17T12:00:00Z"),
                window("2026-12-17T10:00:00Z", "2026-12-17T12:00:00Z", true), "[]"));

        Result started = run("targets", "maintenance", "start", "--target", TARGET, "--until", "2h", "--reason",
                "kernel upgrade");

        assertThat(started.exit()).as(started.err()).isZero();
        JsonNode body = sent("POST", MAINTENANCE);
        assertThat(body.path("until").asText()).isEqualTo("2026-12-17T12:00:00Z");
        assertThat(body.path("reason").asText()).isEqualTo("kernel upgrade");
        assertThat(body.has("leases")).isFalse();
        assertThat(body.has("startsAt")).isFalse();
        assertThat(started.out()).startsWith("Target lab is in maintenance until ")
                .contains("its running leases finish");
    }

    @Test
    void startWithEndLeasesSendsEndAndALaterStartCountsTheDurationFromIt() throws Exception {
        platform.answer("POST", MAINTENANCE, target(NOT_HELD,
                window("2026-12-18T22:00:00Z", "2026-12-19T02:00:00Z", false), "[]"));

        Result started = run("targets", "maintenance", "start", "--target", TARGET, "--starts-at",
                "2026-12-18T23:00+01:00", "--until", "4h", "--end-leases");

        assertThat(started.exit()).as(started.err()).isZero();
        JsonNode body = sent("POST", MAINTENANCE);
        assertThat(body.path("startsAt").asText()).isEqualTo("2026-12-18T22:00:00Z");
        assertThat(body.path("until").asText()).isEqualTo("2026-12-19T02:00:00Z");
        assertThat(body.path("leases").asText()).isEqualTo("END");
        assertThat(started.out()).startsWith("Target lab goes into maintenance at ");
    }

    @Test
    void startWithNothingButTheTargetSendsAnEmptyBody() throws Exception {
        platform.answer("POST", MAINTENANCE, target(held(null), window("2026-12-17T10:00:00Z", null, true), "[]"));

        Result started = run("targets", "maintenance", "start", "--target", TARGET);

        assertThat(started.exit()).as(started.err()).isZero();
        assertThat(sent("POST", MAINTENANCE).isEmpty()).isTrue();
        assertThat(started.out()).contains("until `qits targets maintenance end`");
    }

    @Test
    void anUntilThatIsNeitherAnInstantNorADurationIsAUsageErrorAndCallsNothing() {
        Result started = run("targets", "maintenance", "start", "--target", TARGET, "--until", "tomorrow");

        assertThat(started.exit()).isEqualTo(CliFailure.USAGE);
        assertThat(started.err()).contains("--until must be an instant");
        assertThat(platform.requests("POST", MAINTENANCE)).isEmpty();
    }

    @ParameterizedTest
    @CsvSource({"2h, PT2H", "90m, PT1H30M", "1d, PT24H", "1h30m, PT1H30M", "PT45M, PT45M", "1D2H, PT26H"})
    void aDurationIsReadShortOrIso(String given, String expected) throws Exception {
        assertThat(TargetMaintenanceCommand.instant("--until", given, T0)).isEqualTo(T0.plus(Duration.parse(expected)));
    }

    @Test
    void aZeroDurationIsRefused() {
        assertThatThrownBy(() -> TargetMaintenanceCommand.instant("--until", "0h", T0))
                .isInstanceOf(CliFailure.class).hasMessageContaining("longer than zero");
    }

    // --- end ---

    @Test
    void endDeletesTheAdHocWindowAndSaysWhetherAScheduleStillHoldsIt() {
        platform.answer("DELETE", MAINTENANCE, target(NOT_HELD, "null", "[]"));
        Result ended = run("targets", "maintenance", "end", "--target", TARGET);
        assertThat(ended.exit()).as(ended.err()).isZero();
        assertThat(ended.out()).contains("Ended target lab's ad hoc maintenance window: it is out of maintenance.");

        platform.answer("DELETE", MAINTENANCE, target("""
                {"active":true,"kind":"SCHEDULED","reason":"nightly backups","startedAt":"2026-12-17T09:00:00Z",
                 "until":"2026-12-17T11:00:00Z","startedBy":"an-operator","leases":"DRAIN","scheduleId":"%s"}"""
                .formatted(SCHEDULE), "null", SCHEDULES));
        Result still = run("targets", "maintenance", "end", "--target", TARGET);
        assertThat(still.out()).contains("A scheduled window still holds it, until ");
    }

    // --- schedule ---

    @Test
    void scheduleAddSendsTheDaysByTheirNamesAndTheTimesAsHhMm() throws Exception {
        platform.answer("POST", MAINTENANCE + "/schedules", 201, JSON.readTree(SCHEDULES).get(0).toString());

        Result added = run("targets", "maintenance", "schedule", "add", "--target", TARGET, "--days", "sat,Sunday",
                "--start", "22:00", "--end", "6:00", "--zone", "Europe/Berlin", "--reason", "nightly backups");

        assertThat(added.exit()).as(added.err()).isZero();
        JsonNode body = sent("POST", MAINTENANCE + "/schedules");
        assertThat(body.path("days")).hasSize(2);
        assertThat(body.path("days").get(0).asText()).isEqualTo("SATURDAY");
        assertThat(body.path("days").get(1).asText()).isEqualTo("SUNDAY");
        assertThat(body.path("start").asText()).isEqualTo("22:00");
        assertThat(body.path("end").asText()).isEqualTo("06:00");
        assertThat(body.path("zone").asText()).isEqualTo("Europe/Berlin");
        assertThat(body.path("reason").asText()).isEqualTo("nightly backups");
        assertThat(added.out()).contains("Added maintenance schedule " + SCHEDULE)
                .contains("Sat,Sun 22:00-06:00 Europe/Berlin, next starts ");
    }

    @Test
    void scheduleAddWithoutDaysSendsNoneWhichIsEveryDay() throws Exception {
        platform.answer("POST", MAINTENANCE + "/schedules", 201, """
                {"id":"%s","days":["MONDAY","TUESDAY","WEDNESDAY","THURSDAY","FRIDAY","SATURDAY","SUNDAY"],
                 "start":"03:00","end":"04:00","zone":"UTC","nextStartsAt":"2026-12-18T03:00:00Z"}"""
                .formatted(SCHEDULE));

        Result added = run("targets", "maintenance", "schedule", "add", "--target", TARGET, "--start", "03:00",
                "--end", "04:00", "--zone", "UTC");

        assertThat(added.exit()).as(added.err()).isZero();
        assertThat(sent("POST", MAINTENANCE + "/schedules").has("days")).isFalse();
        assertThat(added.out()).contains("every day 03:00-04:00 UTC");
    }

    @Test
    void anUnknownDayOrABadTimeIsAUsageErrorAndCallsNothing() {
        Result day = run("targets", "maintenance", "schedule", "add", "--target", TARGET, "--days", "SAT,FUN",
                "--start", "22:00", "--end", "06:00", "--zone", "UTC");
        assertThat(day.exit()).isEqualTo(CliFailure.USAGE);
        assertThat(day.err()).contains("--days takes MON").contains("'FUN'");

        Result time = run("targets", "maintenance", "schedule", "add", "--target", TARGET, "--start", "24:00",
                "--end", "06:00", "--zone", "UTC");
        assertThat(time.exit()).isEqualTo(CliFailure.USAGE);
        assertThat(time.err()).contains("--start must be a time of day as HH:mm");

        assertThat(platform.requests("POST", MAINTENANCE + "/schedules")).isEmpty();
    }

    @Test
    void scheduleListIsATableOrSaysThereAreNone() {
        platform.answer("GET", MAINTENANCE + "/schedules", SCHEDULES);
        Result listed = run("targets", "maintenance", "schedule", "list", "--target", TARGET);
        assertThat(listed.exit()).as(listed.err()).isZero();
        assertThat(listed.out()).contains("NEXT START").contains(SCHEDULE)
                .containsPattern("Sat,Sun\\s+22:00\\s+06:00\\s+Europe/Berlin").contains("nightly backups");

        platform.answer("GET", MAINTENANCE + "/schedules", "[]");
        Result none = run("targets", "maintenance", "schedule", "list", "--target", TARGET);
        assertThat(none.out()).contains("has no maintenance schedules.");
    }

    @Test
    void scheduleRemoveDeletesThatSchedule() {
        platform.answer("DELETE", MAINTENANCE + "/schedules/" + SCHEDULE, 204, "");

        Result removed = run("targets", "maintenance", "schedule", "remove", "--target", TARGET, "--schedule",
                SCHEDULE);

        assertThat(removed.exit()).as(removed.err()).isZero();
        assertThat(platform.requests("DELETE", MAINTENANCE + "/schedules/" + SCHEDULE)).hasSize(1);
        assertThat(removed.out()).contains("Removed maintenance schedule " + SCHEDULE + " from target ");
    }

    @Test
    void theBareGroupsAskForACommand() {
        assertThat(run("targets", "maintenance").exit()).isEqualTo(CliFailure.USAGE);
        assertThat(run("targets", "maintenance", "schedule").exit()).isEqualTo(CliFailure.USAGE);
    }

    // --- list and show ---

    private static JsonNode tree(String json) throws Exception {
        return JSON.readTree(json);
    }

    @Test
    void theListColumnSaysWhatHoldsATargetUntilWhenOrWhatComesNext() throws Exception {
        ZoneId utc = ZoneOffset.UTC;
        assertThat(TargetMaintenanceCommand.column(tree(target(held("2026-12-17T18:00:00Z"),
                window("2026-12-17T10:00:00Z", "2026-12-17T18:00:00Z", true), "[]")), utc))
                .isEqualTo("until Dec 17 18:00 Z (kernel upgrade)");
        assertThat(TargetMaintenanceCommand.column(tree(target(held(null),
                window("2026-12-17T10:00:00Z", null, true), "[]")), utc))
                .isEqualTo("until ended (kernel upgrade)");
        assertThat(TargetMaintenanceCommand.column(tree(target(NOT_HELD,
                window("2026-12-18T22:00:00Z", null, false), SCHEDULES)), utc))
                .isEqualTo("from Dec 18 22:00 Z");
        assertThat(TargetMaintenanceCommand.column(tree(target(NOT_HELD, "null", SCHEDULES)), utc))
                .isEqualTo("next Dec 19 21:00 Z");
        assertThat(TargetMaintenanceCommand.column(tree(target(NOT_HELD, "null", "[]")), utc)).isEqualTo("-");
        // an older service sends no maintenance at all
        assertThat(TargetMaintenanceCommand.column(tree("{\"name\":\"lab\"}"), utc)).isEqualTo("-");
    }

    @Test
    void listShowsTheMaintenanceColumn() {
        platform.answer("GET", "/system/api/targets", "[" + target(held(null),
                window("2026-12-17T10:00:00Z", null, true), SCHEDULES) + "]");

        Result listed = run("targets", "list");

        assertThat(listed.exit()).as(listed.err()).isZero();
        assertThat(listed.out()).contains("MAINTENANCE").contains("until ended (kernel upgrade)");
    }

    @Test
    void showPrintsTheWindowThatHoldsItTheAdHocWindowAndEachSchedule() {
        platform.answer("GET", "/system/api/targets/" + TARGET, target(held("2026-12-17T18:00:00Z"),
                window("2026-12-17T10:00:00Z", "2026-12-17T18:00:00Z", true), SCHEDULES));

        Result shown = run("targets", "show", "--target", TARGET);

        assertThat(shown.exit()).as(shown.err()).isZero();
        assertThat(shown.out())
                .containsPattern("maintenance\\s+yes, ad hoc since .*, until .*, leases drain, set by an-operator: "
                        + "kernel upgrade")
                .containsPattern("maintenance window\\s+from .* until .*, leases drain, active, set by an-operator at ")
                .containsPattern("maintenance schedules\\s+Sat,Sun 22:00-06:00 Europe/Berlin, next .*: nightly "
                        + "backups \\(" + SCHEDULE + "\\)");
    }

    @Test
    void showLeavesMaintenanceOutForAnOlderServiceAndSaysNoneWhereThereIsNone() throws Exception {
        List<List<String>> older = TargetMaintenanceCommand.rows(tree("{\"name\":\"lab\"}"));
        assertThat(older).isEmpty();

        List<List<String>> none = TargetMaintenanceCommand.rows(tree(target(NOT_HELD, "null", "[]")));
        assertThat(none).containsExactly(List.of("maintenance", "no"), List.of("maintenance window", "none"),
                List.of("maintenance schedules", "none"));
    }
}
