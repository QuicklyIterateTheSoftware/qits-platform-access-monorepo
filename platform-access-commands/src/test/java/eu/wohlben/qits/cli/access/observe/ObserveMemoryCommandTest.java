package eu.wohlben.qits.cli.access.observe;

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

/** {@code qits observe memory} against the daily memory table on the fake platform (qits-3830). */
class ObserveMemoryCommandTest {

    private static final Instant NOW = Instant.parse("2026-10-10T11:00:00Z");
    private static final String MEMORY = "/observability/api/memory";
    private static final char ESC = 0x1B;

    @TempDir
    Path home;

    private FakeIdp idp;
    private FakePlatform platform;
    private final Map<String, String> env = new HashMap<>();
    private final ByteArrayOutputStream out = new ByteArrayOutputStream();
    private final ByteArrayOutputStream err = new ByteArrayOutputStream();

    @BeforeEach
    void start() throws Exception {
        idp = new FakeIdp();
        platform = new FakePlatform();
        SessionFile store = new SessionFile(home.resolve("qits"));
        store.write(new Session(idp.url(), "qits-cli", FakeIdp.SECRET + "access-1", NOW.plusSeconds(900),
                idp.issueRefreshToken(), NOW.plus(Duration.ofDays(30))));
        env.put("XDG_CONFIG_HOME", home.toString());
        env.put("QITS_OBSERVABILITY_URL", platform.url());
        env.put("QITS_PROJECTS_URL", platform.url());
    }

    @AfterEach
    void stop() {
        platform.close();
        idp.close();
        assertThat(out()).doesNotContain(FakeIdp.SECRET);
        assertThat(err()).doesNotContain(FakeIdp.SECRET);
    }

    private String out() {
        return out.toString(StandardCharsets.UTF_8);
    }

    private String err() {
        return err.toString(StandardCharsets.UTF_8);
    }

    private int run(String... args) {
        FakeTime time = new FakeTime(NOW);
        CliContext context = new CliContext(Map.copyOf(env), InputStream.nullInputStream(),
                new PrintStream(out, true, StandardCharsets.UTF_8), new PrintStream(err, true, StandardCharsets.UTF_8),
                time, time, TokenClient::new, r -> { });
        return TestCli.execute(context, args);
    }

    private static final String REPORT = """
            {"days":10,"from":"2025-12-23","until":"2026-01-01","services":[
             {"service":"qits-example","peakBytes":260000000,"workingSetPeakBytes":250000000,"limitBytes":536870912,"oomKills":1,"limitHits":7,
              "oomEvents":1,"peakDay":"2025-12-31",
              "versions":[
               {"version":"2026.1231.120000","peakBytes":150000000,"workingSetPeakBytes":80000000,"limitBytes":536870912,"oomKills":0,"limitHits":0,
                "oomEvents":0,"firstDay":"2026-01-01","lastDay":"2026-01-01"},
               {"version":"2026.1230.100000\\u001b[2J","peakBytes":260000000,"workingSetPeakBytes":250000000,
                "limitBytes":268435456,"oomKills":1,"limitHits":7,"oomEvents":1,"firstDay":"2025-12-30","lastDay":"2025-12-31"}],
              "daily":[
               {"day":"2025-12-30","peakBytes":200000000,"workingSetPeakBytes":null,"limitBytes":268435456,"oomKills":0,"limitHits":3,"oomEvents":0},
               {"day":"2025-12-31","peakBytes":260000000,"workingSetPeakBytes":250000000,"limitBytes":268435456,"oomKills":1,"limitHits":4,"oomEvents":1},
               {"day":"2026-01-01","peakBytes":150000000,"workingSetPeakBytes":80000000,"limitBytes":536870912,"oomKills":0,"limitHits":0,"oomEvents":0}]},
             {"service":"qits-other","peakBytes":50000000,"workingSetPeakBytes":null,"limitBytes":null,"oomKills":0,"limitHits":0,"oomEvents":0,
              "peakDay":"2026-01-01","versions":[],"daily":[]}]}
            """;

    @Test
    void printsARowPerServiceWithTenDaysByDefault() {
        platform.answer("GET", MEMORY, REPORT);

        assertThat(run("observe", "memory")).as(err()).isZero();
        assertThat(platform.requests("GET", MEMORY).getFirst().query()).isEqualTo("days=10");
        assertThat(out()).contains("Container memory 2025-12-23 to 2026-01-01 (UTC):")
                .contains("SERVICE").contains("LIMIT").contains("PEAK ANON").contains("OF LIMIT")
                .contains("CGROUP PEAK (INCL. PAGE CACHE)").contains("CGROUP PEAK DAY")
                .contains("OOM KILLS").contains("LIMIT HITS (INCL. CACHE RECLAIM)")
                .contains("qits-example").contains("512.0 MiB").contains("238.4 MiB").contains("47%")
                .contains("248.0 MiB").contains("2025-12-31")
                .contains("qits-other").contains("none").contains("47.7 MiB").contains("unknown")
                .contains("OF LIMIT is judged on it")
                .doesNotContain("48%")
                .doesNotContain("versions of");
    }

    @Test
    void aServiceAddsItsVersionsAndDays() {
        platform.answer("GET", MEMORY, REPORT);

        assertThat(run("observe", "memory", "--service", "qits-example", "--days", "3")).as(err()).isZero();
        assertThat(platform.requests("GET", MEMORY).getFirst().query()).isEqualTo("days=3&service=qits-example");
        assertThat(out()).contains("versions of qits-example:").contains("2026.1231.120000")
                .contains("2025-12-30 to 2025-12-31").contains("256.0 MiB").contains("93%")
                .contains("days:").contains("2025-12-30")
                .contains("unknown: no anon memory was kept")
                .doesNotContain(String.valueOf(ESC));
    }

    @Test
    void aServiceWithLittleAnonMemoryIsNotNearItsLimitWhenTheCacheFillsIt() {
        // qits-4289: the cgroup peak reaches the limit because the page cache fills it, while the
        // process itself uses 16 MiB of 256 MiB.
        platform.answer("GET", MEMORY, """
                {"days":10,"from":"2025-12-23","until":"2026-01-01","services":[
                 {"service":"qits-githost-goservice","peakBytes":268435456,"workingSetPeakBytes":16777216,
                  "limitBytes":268435456,"oomKills":0,"limitHits":1490000,"oomEvents":0,"peakDay":"2025-12-31",
                  "versions":[],"daily":[]}]}
                """);

        assertThat(run("observe", "memory")).as(err()).isZero();
        assertThat(out()).contains("16.0 MiB").contains("6%").contains("256.0 MiB").contains("1490000")
                .doesNotContain("100%");
    }

    @Test
    void anUnknownAnonPeakIsNeverZeroPercent() {
        platform.answer("GET", MEMORY, """
                {"days":10,"from":"2025-12-23","until":"2026-01-01","services":[
                 {"service":"qits-old","peakBytes":200000000,"workingSetPeakBytes":null,"limitBytes":268435456,
                  "oomKills":0,"limitHits":0,"oomEvents":0,"peakDay":"2025-12-31","versions":[],"daily":[]}]}
                """);

        assertThat(run("observe", "memory")).as(err()).isZero();
        assertThat(out()).contains("unknown").contains("unknown: no anon memory was kept").doesNotContain("0%");
    }

    @Test
    void printsTheServiceAnswerAsJson() {
        platform.answer("GET", MEMORY, REPORT);

        assertThat(run("observe", "memory", "-o", "json")).as(err()).isZero();
        assertThat(Frames.tree(out()).path("services").get(0).path("peakBytes").asLong()).isEqualTo(260000000L);
    }

    @Test
    void saysSoWhenNothingIsKept() {
        platform.answer("GET", MEMORY, "{\"days\":10,\"from\":\"2025-12-23\",\"until\":\"2026-01-01\",\"services\":[]}");

        assertThat(run("observe", "memory")).as(err()).isZero();
        assertThat(out()).contains("No container memory kept for 2025-12-23 to 2026-01-01 (UTC).");
    }

    @Test
    void refusesDaysOutsideTheTableWithoutAsking() {
        assertThat(run("observe", "memory", "--days", "36")).isEqualTo(2);
        assertThat(err()).contains("--days must be 1 to 35");
        assertThat(run("observe", "memory", "--days", "0")).isEqualTo(2);
        assertThat(platform.requests).isEmpty();
    }
}
