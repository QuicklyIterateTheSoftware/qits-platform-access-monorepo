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

/** {@code qits observe rules list|show} against the metric-rule doors on the fake platform (qits-3215). */
class ObserveRulesCommandTest {

    private static final Instant NOW = Instant.parse("2026-10-10T11:00:00Z");
    private static final String RULES = "/observability/api/rules";
    private static final String REPO = "00000000-0000-4000-8000-0000000000a1";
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

    private static final String RULE = """
            {"repositoryId":"00000000-0000-4000-8000-0000000000a1","projectId":"00000000-0000-4000-8000-0000000000b1",
             "repoName":"qits-example-service","application":"qits-example","ruleId":"latency-p95",
             "description":"invoices p95 latency\\u001b[2J","metric":"http.server.request.duration",
             "where":{"http.route":"/invoices"},"aggregation":"p95","window":"5m","warn":0.5,"crit":1.0,
             "direction":"above","state":"CRIT","since":"2026-01-01T00:00:00Z","value":1.2749999999999995,
             "warmingUp":true,"coveredFrom":"2026-01-01T00:00:00Z","error":null,"note":null,
             "version":"2026.1231.120000","commitSha":"sha-1","openIssue":null}
            """;
    private static final String HEAP = """
            {"repositoryId":"00000000-0000-4000-8000-0000000000a2","projectId":"00000000-0000-4000-8000-0000000000b1",
             "repoName":"qits-example-golib","application":null,"ruleId":"heap","description":"heap in use",
             "metric":"jvm.memory.used","where":{},"aggregation":"max","window":"10m","warn":null,"crit":5.0E8,
             "direction":"above","state":"NO_DATA","since":"2026-01-01T00:00:00Z","value":null,"warmingUp":false,
             "coveredFrom":null,"error":null,"note":"repository deploys nothing","version":"v","commitSha":"s",
             "openIssue":null}
            """;

    @Test
    void listSendsNoQueryByDefaultAndPrintsARowPerRule() {
        platform.answer("GET", RULES, "{\"rules\":[" + RULE + "," + HEAP + "]}");

        assertThat(run("observe", "rules", "list")).as(err()).isZero();
        assertThat(platform.requests("GET", RULES).getFirst().query()).isNull();
        assertThat(out()).contains("STATE").contains("SINCE").contains("REPOSITORY").contains("RULE")
                .contains("VALUE").contains("WARN").contains("CRIT").contains("DESCRIPTION")
                .contains("CRIT").contains("latency-p95").contains("qits-example-service")
                .contains("1.275").doesNotContain("1.2749999")
                .contains("warming up").contains("note: repository deploys nothing")
                .contains("500000000").contains("NO_DATA")
                .doesNotContain(String.valueOf(ESC));
    }

    @Test
    void listSendsTheFiltersGivenAndResolvesAProjectSlugToItsId() {
        platform.answer("GET", "/projects/api/projects", """
                {"entries":[{"project":{"id":"00000000-0000-4000-8000-0000000000b1","slug":"qits","name":"qits"}}]}
                """);
        platform.answer("GET", RULES, "{\"rules\":[]}");

        assertThat(run("observe", "rules", "list", "--project", "qits", "--repository-id", REPO, "--state", "crit"))
                .as(err()).isZero();
        assertThat(platform.requests("GET", RULES).getFirst().query()).isEqualTo(
                "project=00000000-0000-4000-8000-0000000000b1&repositoryId=" + REPO + "&state=CRIT");
        assertThat(out()).contains("No metric rules.");
    }

    @Test
    void aProjectUuidIsSentAsItIsWithoutALookup() {
        platform.answer("GET", RULES, "{\"rules\":[]}");

        assertThat(run("observe", "rules", "list", "--project", "00000000-0000-4000-8000-0000000000b1")).as(err())
                .isZero();
        assertThat(platform.requests("GET", "/projects/api/projects")).isEmpty();
    }

    @Test
    void listPrintsTheServiceAnswerAsJson() {
        platform.answer("GET", RULES, "{\"rules\":[" + HEAP + "]}");

        assertThat(run("observe", "rules", "list", "-o", "json")).as(err()).isZero();
        assertThat(Frames.tree(out()).path("rules").get(0).path("ruleId").asText()).isEqualTo("heap");
    }

    @Test
    void listRefusesAnUnknownStateWithoutAsking() {
        assertThat(run("observe", "rules", "list", "--state", "BROKEN")).isEqualTo(2);
        assertThat(err()).contains("--state must be OK, WARN, CRIT, NO_DATA or INVALID");
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void showPrintsTheRuleItsTransitionsAndItsPoints() {
        platform.answer("GET", RULES + "/" + REPO + "/latency-p95", """
                {"rule":%s,
                 "transitions":[{"at":"2026-01-01T00:00:00Z","from":"NO_DATA","to":"CRIT","value":1.275},
                                {"at":"2026-01-01T00:00:00Z","from":null,"to":"NO_DATA","value":null}],
                 "points":[{"at":"2026-01-01T00:00:00Z","value":null,"state":"NO_DATA"},
                           {"at":"2026-01-01T00:01:00Z","value":1.275,"state":"CRIT"}]}
                """.formatted(RULE));

        assertThat(run("observe", "rules", "show", REPO, "latency-p95")).as(err()).isZero();
        assertThat(out()).contains("METRIC RULE qits-example-service / latency-p95")
                .contains("http.route=/invoices").contains("aggregation").contains("p95")
                .contains("warming up").contains("sha-1")
                .contains("transitions:").contains("FROM").contains("NO_DATA")
                .contains("points:").contains("TIME").contains("1.275")
                .doesNotContain(String.valueOf(ESC));
    }

    @Test
    void showPrintsTheAnswerAsJson() {
        platform.answer("GET", RULES + "/" + REPO + "/heap", "{\"rule\":" + HEAP + ",\"transitions\":[],\"points\":[]}");

        assertThat(run("observe", "rules", "show", REPO, "heap", "-o", "json")).as(err()).isZero();
        assertThat(Frames.tree(out()).path("rule").path("ruleId").asText()).isEqualTo("heap");
    }

    @Test
    void showSaysSoWhenThereAreNoTransitionsOrPoints() {
        platform.answer("GET", RULES + "/" + REPO + "/heap", "{\"rule\":" + HEAP + ",\"transitions\":[],\"points\":[]}");

        assertThat(run("observe", "rules", "show", REPO, "heap")).as(err()).isZero();
        assertThat(out()).contains("transitions: none.").contains("points: none.")
                .contains("repository deploys nothing");
    }

    @Test
    void anUnknownRuleIsTheServicesRefusal() {
        platform.answer("GET", RULES + "/" + REPO + "/nope", 404, "{\"message\":\"unknown rule\"}");

        assertThat(run("observe", "rules", "show", REPO, "nope")).isEqualTo(1);
    }

    @Test
    void anIdThatCouldEscapeThePathIsRefusedWithoutAsking() {
        assertThat(run("observe", "rules", "show", REPO, "../../telemetry")).isEqualTo(2);
        assertThat(err()).contains("<ruleId> must be");
        assertThat(platform.requests).isEmpty();
    }
}
