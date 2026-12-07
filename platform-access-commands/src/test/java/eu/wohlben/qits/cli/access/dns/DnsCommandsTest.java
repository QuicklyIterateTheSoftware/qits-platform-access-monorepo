package eu.wohlben.qits.cli.access.dns;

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

/** {@code qits dns records|shadow|targets} against a fake qits-dns (qits-3268). */
class DnsCommandsTest {

    private static final Instant T0 = Instant.parse("2026-12-07T10:00:00Z");
    private static final ObjectMapper JSON = new ObjectMapper();
    private static final String RECORDS = "/dns/api/records";
    private static final String SHADOW = "/dns/api/shadow";
    private static final String TARGET = "/dns/api/targets/qits-ci";

    private static final String RECORDS_ANSWER = """
            [{"name":"ci.qits","fqdn":"ci.qits.wohlben.eu","exposure":"private","environment":"dev",
              "application":"qits-ci","target":"edge","source":"deployment",
              "answers":{"zone":"A 100.96.0.1","tunnel":"A 100.96.0.1","overlay":"A 10.231.0.2"}},
             {"name":"node","fqdn":"node.wohlben.eu","exposure":"public","environment":null,"application":null,
              "target":"edge","source":"platform",
              "answers":{"zone":null,"tunnel":"A 46.224.171.33","overlay":"A 46.224.171.33"}}]""";

    private static final String SHADOW_EXPECTED_ONLY = """
            {"zoneMode":"shadow",
             "zone":{"create":[{"name":"public.qits","type":"CNAME","values":["node.wohlben.eu."],"exposure":"public",
                                "expected":"public_name: the edges do not know the key"}],
                     "set":[],
                     "delete":[{"name":"public.qits","type":"A","expected":"public_name: the edges do not know the key"}]},
             "answers":[],"at":"2026-12-07T09:00:00Z","answersAt":null}""";

    private static final String SHADOW_UNEXPECTED = """
            {"zoneMode":"shadow",
             "zone":{"create":[],"set":[],"delete":[{"name":"retired.qits","type":"A"}]},
             "answers":[{"name":"ci.qits.wohlben.eu","view":"overlay","dns":"A 10.231.0.2","edge":"A 10.231.0.3"},
                        {"name":"public.qits.wohlben.eu","view":"tunnel","dns":"A 46.224.171.33",
                         "edge":"A 100.96.0.1","expected":"public_name"}],
             "at":"2026-12-07T09:00:00Z","answersAt":"2026-12-07T09:01:00Z"}""";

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
        env.put("QITS_DNS_URL", platform.url());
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

    @Test
    void recordsAreATableWithTheThreeAnswers() {
        platform.answer("GET", RECORDS, RECORDS_ANSWER);

        Result r = run("dns", "records");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out().lines().toList()).hasSize(3);
        assertThat(r.out().lines().findFirst().orElseThrow())
                .startsWith("NAME").contains("EXPOSURE", "TARGET", "SOURCE", "ZONE", "TUNNEL", "OVERLAY");
        assertThat(r.out()).contains("ci.qits", "qits-ci", "A 100.96.0.1", "A 10.231.0.2");
        // node's zone answer is null: nothing written, a dash.
        assertThat(r.out().lines().filter(l -> l.startsWith("node")).findFirst().orElseThrow()).contains(" - ");
    }

    @Test
    void recordsFilterByApplication() {
        platform.answer("GET", RECORDS, RECORDS_ANSWER);

        Result r = run("dns", "records", "--application", "qits-ci");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("ci.qits").doesNotContain("node.wohlben.eu").doesNotContain("46.224.171.33");
        assertThat(run("dns", "records", "--application", "qits-none").out()).isEqualTo("No names of qits-none.\n");
    }

    @Test
    void recordsAsJsonAreTheAnswer() throws Exception {
        platform.answer("GET", RECORDS, RECORDS_ANSWER);

        Result r = run("dns", "-o", "json", "records");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(JSON.readTree(r.out())).isEqualTo(JSON.readTree(RECORDS_ANSWER));
    }

    @Test
    void shadowWithOnlyExpectedDifferencesPassesTheCheck() {
        platform.answer("GET", SHADOW, SHADOW_EXPECTED_ONLY);

        Result r = run("dns", "shadow", "--check");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("zone mode     shadow", "public.qits", "public_name: the edges",
                "No answer differs from the edges'.");
        assertThat(r.out().lines().reduce((a, b) -> b).orElseThrow()).isEqualTo(
                "zone: 2 changes (2 expected); answers: 0 differences (0 expected). Nothing that is not expected.");
    }

    @Test
    void shadowCountsWhatIsNotExpectedAndTheCheckExitsWithThree() {
        platform.answer("GET", SHADOW, SHADOW_UNEXPECTED);

        Result plain = run("dns", "shadow");
        Result checked = run("dns", "shadow", "--check");

        assertThat(plain.exit()).as(plain.err()).isZero();
        assertThat(checked.exit()).isEqualTo(3);
        assertThat(checked.out()).isEqualTo(plain.out());
        assertThat(plain.out()).contains("retired.qits", "overlay", "A 10.231.0.3");
        assertThat(plain.out().lines().reduce((a, b) -> b).orElseThrow()).isEqualTo(
                "zone: 1 change (0 expected); answers: 2 differences (1 expected). 2 not expected.");
    }

    @Test
    void shadowCheckAlsoHoldsForJson() throws Exception {
        platform.answer("GET", SHADOW, SHADOW_UNEXPECTED);

        Result r = run("dns", "shadow", "--check", "-o", "json");

        assertThat(r.exit()).isEqualTo(3);
        assertThat(JSON.readTree(r.out())).isEqualTo(JSON.readTree(SHADOW_UNEXPECTED));
    }

    @Test
    void setTargetPutsTheOverride() throws Exception {
        platform.answer("PUT", TARGET, 204, "");

        Result r = run("dns", "targets", "set", "qits-ci", "--target", "service", "--reason", "the edge is down");

        assertThat(r.exit()).as(r.err()).isZero();
        FakePlatform.Request sent = platform.requests("PUT", TARGET).getFirst();
        assertThat(JSON.readTree(sent.body()))
                .isEqualTo(JSON.readTree("{\"target\":\"service\",\"reason\":\"the edge is down\"}"));
        assertThat(r.out()).isEqualTo("The private names of qits-ci now point at service.\n");
    }

    @Test
    void setTargetForOneEnvironment() throws Exception {
        platform.answer("PUT", TARGET, 204, "");

        Result r = run("dns", "targets", "set", "qits-ci", "--target", "EDGE", "--environment", "dev",
                "--reason", "pilot over");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(JSON.readTree(platform.requests("PUT", TARGET).getFirst().body())).isEqualTo(
                JSON.readTree("{\"environment\":\"dev\",\"target\":\"edge\",\"reason\":\"pilot over\"}"));
        assertThat(r.out()).isEqualTo("The private names of qits-ci in dev now point at edge.\n");
    }

    @Test
    void setTargetRefusesAnUnknownTargetOrNoReason() {
        assertThat(run("dns", "targets", "set", "qits-ci", "--target", "gateway", "--reason", "r").exit()).isEqualTo(2);
        assertThat(run("dns", "targets", "set", "qits-ci", "--target", "edge").exit()).isEqualTo(2);
        assertThat(run("dns", "targets", "set", "qits-ci", "--target", "edge", "--reason", " ").exit()).isEqualTo(2);
        assertThat(platform.requests("PUT", TARGET)).isEmpty();
    }

    @Test
    void deleteTargetDeletesTheOverride() {
        platform.answer("DELETE", TARGET, 204, "");

        Result every = run("dns", "targets", "delete", "qits-ci");
        Result one = run("dns", "targets", "delete", "qits-ci", "--environment", "dev");

        assertThat(every.exit()).as(every.err()).isZero();
        assertThat(one.exit()).as(one.err()).isZero();
        assertThat(platform.requests("DELETE", TARGET)).extracting(FakePlatform.Request::query)
                .containsExactly(null, "environment=dev");
        assertThat(one.out()).isEqualTo("No override for qits-ci in dev any more: its deployment decides its target.\n");
    }

    @Test
    void aRefusalIsExitOne() {
        platform.answer("PUT", TARGET, 403, "{\"message\":\"forbidden\"}");

        Result r = run("dns", "targets", "set", "qits-ci", "--target", "service", "--reason", "why");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("403");
    }

    @Test
    void theAddressIsTheDnsVhost() throws Exception {
        assertThat(eu.wohlben.qits.cli.access.platform.PlatformUrls.dns(null,
                Map.of("QITS_TOKEN", "t", "QITS_DOMAIN", "example.test"), null))
                .isEqualTo("https://dns.qits.example.test");
        assertThat(eu.wohlben.qits.cli.access.platform.PlatformUrls.dns(null,
                Map.of("QITS_DNS_URL", "http://127.0.0.1:1/"), null)).isEqualTo("http://127.0.0.1:1");
    }
}
