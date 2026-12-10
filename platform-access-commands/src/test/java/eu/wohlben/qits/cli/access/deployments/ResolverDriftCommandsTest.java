package eu.wohlben.qits.cli.access.deployments;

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

/** `qits deployments resolver-drift` (qits-3256) and its `align` (qits-3508) against a fake edge and a fake idp. */
class ResolverDriftCommandsTest {

    private static final Instant T0 = Instant.parse("2026-11-28T10:00:00Z");
    private static final String DRIFT = "/deployments/api/resolver-drift";
    private static final String ALIGN = "/deployments/api/resolver-drift/align";
    private static final ObjectMapper JSON = new ObjectMapper();

    private static final String REPORT = """
            {"checkedAt":"2026-11-28T10:00:00Z","resolverApplications":["qits-dns","qits-edge-overlay"],
             "wanted":["10.231.0.9","185.12.64.1"],"why":null,
             "services":[
               {"service":"dev-qits-ci","application":"qits-ci","live":["10.231.0.5","185.12.64.1"],"verdict":"rolling"},
               {"service":"dev-qits-mirror","application":"qits-mirror","live":["10.231.0.9","185.12.64.1"],"verdict":"match"},
               {"service":"dev-qits-dns","application":"qits-dns","live":[],"verdict":"none"}]}
            """;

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
        env.put("QITS_DEPLOYMENTS_URL", platform.url());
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
        return new Result(exit, out.toString(StandardCharsets.UTF_8), err.toString(StandardCharsets.UTF_8));
    }

    @Test
    void theReportIsATableWithACountPerVerdict() {
        platform.answer("GET", DRIFT, REPORT);

        Result r = run("deployments", "resolver-drift");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("resolvers   qits-dns,qits-edge-overlay", "wanted      10.231.0.9,185.12.64.1")
                .doesNotContain("why ");
        assertThat(r.out()).containsPattern("dev-qits-ci +qits-ci +10\\.231\\.0\\.5,185\\.12\\.64\\.1 +rolling")
                .containsPattern("dev-qits-dns +qits-dns +- +none");
        assertThat(r.out()).endsWith("""
                match        1
                rolling      1
                recreate     0
                none         1
                unreadable   0
                unknown      0
                """);
    }

    @Test
    void noWantedListSaysWhy() {
        platform.answer("GET", DRIFT, """
                {"checkedAt":"2026-11-28T10:00:00Z","resolverApplications":["qits-edge-overlay"],"wanted":[],
                 "why":"no resolver application is deployed",
                 "services":[{"service":"dev-qits-ci","application":"qits-ci","live":[],"verdict":"unknown"}]}""");

        Result r = run("deployments", "resolver-drift");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("wanted      -", "why         no resolver application is deployed", "unknown      1");
    }

    @Test
    void jsonIsTheServicesAnswer() throws Exception {
        platform.answer("GET", DRIFT, REPORT);

        Result r = run("deployments", "resolver-drift", "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(JSON.readTree(r.out())).isEqualTo(JSON.readTree(REPORT));
    }

    @Test
    void aDeployerWithoutResolversIsExitOne() {
        platform.answer("GET", DRIFT, 503, "{\"message\":\"This runtime hands out no resolvers to compare\"}");

        Result r = run("deployments", "resolver-drift");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("503");
    }

    @Test
    void alignPostsAndPrintsTheReportBeforeTheMove() {
        platform.answer("POST", ALIGN, 202, REPORT);

        Result r = run("deployments", "resolver-drift", "align");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("POST", ALIGN)).hasSize(1);
        assertThat(platform.requests("GET", DRIFT)).isEmpty();
        assertThat(r.out()).startsWith("Aligning the resolvers")
                .containsPattern("dev-qits-ci +qits-ci +10\\.231\\.0\\.5,185\\.12\\.64\\.1 +rolling")
                .contains("rolling      1");
    }

    @Test
    void alignJsonIsTheServicesAnswer() throws Exception {
        platform.answer("POST", ALIGN, 202, REPORT);

        Result r = run("deployments", "resolver-drift", "align", "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(JSON.readTree(r.out())).isEqualTo(JSON.readTree(REPORT));
    }

    @Test
    void alignRefusedIsExitOne() {
        platform.answer("POST", ALIGN, 403, "");

        Result r = run("deployments", "resolver-drift", "align");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.out()).isEmpty();
    }
}
