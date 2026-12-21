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

/** {@code qits observe memory --limits} against qits-maintenance's memory-limit decisions on the fake platform (qits-3831). */
class ObserveMemoryLimitsTest {

    private static final Instant NOW = Instant.parse("2026-10-10T11:00:00Z");
    private static final String LIMITS = "/maintenance/api/memory-limits";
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
        env.put("QITS_MAINTENANCE_URL", platform.url());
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

    private static final String DECISIONS = """
            {"evaluatedAt":"2026-01-01T00:00:00Z","window":{"from":"2025-12-23","until":"2026-01-01"},
             "budget":{"nodeBytes":17179869184,"percent":60,"budgetBytes":10307921510,"declaredBytes":805306368,
              "afterRaisesBytes":939524096,"maxLimitBytes":2147483648},
             "decisions":[
              {"repository":"qits-example-service","application":"qits-example","file":".config/qits/deployments.yml",
               "current":"256m","currentBytes":268435456,"proposed":"384m","proposedBytes":402653184,"step":"384m",
               "reason":"RAISE_OOM","heldBecause":null,"problem":null,
               "explanation":"OOM-killed at 256m within 2025-12-23..2026-01-01: a peak at the limit +10% asks for 384m",
               "peakBytes":268435456,"workingSetPeakBytes":251658240,"headroomBytes":16777216,"oomKills":1,
               "limitHits":7,"squeezedDays":1},
              {"repository":"qits-example-service","application":"qits-example-worker\\u001b[2J",
               "file":".config/qits/deployments.worker.yml","current":"512m","currentBytes":536870912,
               "proposed":"768m","proposedBytes":805306368,"step":"768m","reason":"HELD_BUDGET",
               "heldBecause":"the summed limits would pass the budget","problem":null,
               "explanation":"the 10-day peak 600.0 MiB +10% asks for 768m",
               "workingSetPeakBytes":629145600,"headroomBytes":-92274688,"oomKills":0},
              {"repository":"qits-database-oci","application":"qits-database","file":".config/qits/deployments.yml",
               "current":null,"currentBytes":null,"proposed":null,"reason":"NO_LIMIT",
               "explanation":"no memory limit is declared; a missing limit is reported, never proposed",
               "workingSetPeakBytes":null,"headroomBytes":null,"oomKills":0},
              {"repository":"qits-other-goservice","application":"qits-other","file":".config/qits/deployments.yml",
               "current":"256m","currentBytes":268435456,"proposed":null,"reason":"KEEP",
               "explanation":"waiting for 10 full days of working-set history below 192m",
               "workingSetPeakBytes":41943040,"headroomBytes":226492416,"oomKills":0}],
             "unclaimed":[{"service":"qits-retired","limitBytes":402653184,"peakBytes":314572800,
               "workingSetPeakBytes":null,"lastDay":"2025-12-29"}]}
            """;

    @Test
    void printsEachApplicationsLimitPeakHeadroomAndDecision() {
        platform.answer("GET", LIMITS, DECISIONS);

        assertThat(run("observe", "memory", "--limits")).as(err()).isZero();
        assertThat(platform.requests("GET", LIMITS).getFirst().query()).isNull();
        assertThat(platform.requests("GET", MEMORY)).isEmpty();
        assertThat(out()).contains("Memory-limit decisions, ten-day window 2025-12-23 to 2026-01-01 (UTC)")
                .contains("APPLICATION").contains("LIMIT").contains("PEAK (WORKING SET)").contains("HEADROOM")
                .contains("DECISION").contains("REASON")
                .contains("qits-example").contains("256m").contains("240.0 MiB").contains("16.0 MiB (6%)")
                .contains("raise to 384m").contains("RAISE_OOM")
                .contains("held at 512m").contains("HELD_BUDGET").contains("-88.0 MiB (-17%)")
                .contains("held because the summed limits would pass the budget")
                .contains("qits-database").contains("none").contains("no limit declared")
                .contains("keep 256m").contains("waiting for 10 full days")
                .contains("OOM-killed at 256m")
                .contains("Budget: declared limits 768.0 MiB, 896.0 MiB after the raises, of 9.6 GiB (60% of the "
                        + "node's 16.0 GiB)")
                .contains("Measured but declared by no deployment file: qits-retired (limit 384.0 MiB, last seen "
                        + "2025-12-29).")
                .doesNotContain(String.valueOf(ESC));
    }

    @Test
    void aRepositoryNarrowsTheDecisionsAtTheService() {
        platform.answer("GET", LIMITS, DECISIONS);

        assertThat(run("observe", "memory", "--limits", "--repository", "qits-example-service")).as(err()).isZero();
        assertThat(platform.requests("GET", LIMITS).getFirst().query()).isEqualTo("repository=qits-example-service");
    }

    @Test
    void aServiceNarrowsTheDecisionsToOneApplicationInJsonToo() {
        platform.answer("GET", LIMITS, DECISIONS);

        assertThat(run("observe", "memory", "--limits", "--service", "qits-other", "-o", "json")).as(err()).isZero();
        var tree = Frames.tree(out());
        assertThat(tree.path("decisions")).hasSize(1);
        assertThat(tree.path("decisions").get(0).path("reason").asText()).isEqualTo("KEEP");
        assertThat(tree.path("budget").path("percent").asInt()).isEqualTo(60);
    }

    @Test
    void saysSoWhenNoApplicationIsDeclared() {
        platform.answer("GET", LIMITS, "{\"evaluatedAt\":\"2026-01-01T00:00:00Z\",\"window\":{\"from\":\"2025-12-23\","
                + "\"until\":\"2026-01-01\"},\"decisions\":[],\"unclaimed\":[]}");

        assertThat(run("observe", "memory", "--limits", "--repository", "qits-docs")).as(err()).isZero();
        assertThat(out()).contains("No memory-limit decision for 2025-12-23 to 2026-01-01 (UTC)");
    }

    @Test
    void stripsTerminalEscapesFromTheWindow() {
        platform.answer("GET", LIMITS, "{\"evaluatedAt\":\"2026-01-01T00:00:00Z\",\"window\":{\"from\":"
                + "\"2025-12-23\\u001b[31m\",\"until\":\"2026-01-01\\u001b]0;x\\u0007\"},\"decisions\":[],"
                + "\"unclaimed\":[]}");

        assertThat(run("observe", "memory", "--limits")).as(err()).isZero();
        assertThat(out()).contains("No memory-limit decision for 2025-12-23").contains("(UTC)")
                .doesNotContain(String.valueOf(ESC));
    }

    @Test
    void refusesARepositoryWithoutLimitsAndDaysWithLimitsWithoutAsking() {
        assertThat(run("observe", "memory", "--repository", "qits-docs")).isEqualTo(2);
        assertThat(err()).contains("--repository narrows --limits");
        assertThat(run("observe", "memory", "--limits", "--days", "3")).isEqualTo(2);
        assertThat(err()).contains("--days does not apply to --limits");
        assertThat(platform.requests).isEmpty();
    }
}
