package eu.wohlben.qits.cli.access.userflows;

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
import java.io.IOException;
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
 * {@code qits userflows trace} against a fake maintenance door. The fixture is qits-maintenance's
 * golden master of {@code a consumer whose ui interaction reaches two providers and an event} (a
 * second hop, an event with a reaction, cyclic calls, providers that record no events, an unreadable
 * golden master and an unreadable pact), with a library's {@code via} and a cyclic event added.
 */
class UserflowsCommandsTest {

    private static final Instant T0 = Instant.parse("2026-12-07T10:00:00Z");
    private static final ObjectMapper JSON = new ObjectMapper();
    private static final String DOOR = "/maintenance/api/userflows/traces";
    private static final String GITHOST_UNREADABLE = "unresolved: the golden masters "
            + "eu.wohlben.qits:qits-githost-golden-masters:2026.1201.2 could not be read: not a readable "
            + "golden-masters jar: the body is not a zip";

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
        env.put("QITS_MAINTENANCE_URL", platform.url());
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

    private static String fixture() throws IOException {
        try (InputStream in = UserflowsCommandsTest.class.getResourceAsStream("/userflows/traces.json")) {
            return new String(in.readAllBytes(), StandardCharsets.UTF_8);
        }
    }

    @Test
    void theTableIsOneIndentedTreePerInteractionWithEveryMarker() throws Exception {
        platform.answer("GET", DOOR, fixture());

        Result r = run("userflows", "trace", "--consumer", "qits-landing-app");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.err()).isEmpty();
        assertThat(r.out()).isEqualTo("""
                show-run  (projects/:slug/ci/runs/:id)
                  GET qits-ci-service getRun  events not recorded
                    calls POST qits-projects-service moveWorkStatus
                      publishes WorkStatusChanged
                        -> GET qits-ci-service getRun  [qits-workspaces-service reacts]  events not recorded  (cycle)
                      calls GET qits-ci-service getRun  events not recorded  (cycle)
                      calls GET qits-githost-service getBranch  events not recorded  %s

                show-work  (projects/:slug/work/:id)
                  GET qits-projects-service getWork

                transition-work-status  (projects/:slug/work/:id)
                  GET qits-ci-service listRuns  events not recorded
                  POST qits-projects-service moveWorkStatus
                    publishes EntityCommented
                    publishes WorkStatusChanged
                      -> GET qits-ci-service getRun  [qits-workspaces-service reacts]
                        publishes WorkStatusChanged  (cycle)
                        calls POST qits-projects-service moveWorkStatus  (cycle)
                    calls GET qits-ci-service getRun  via qits-integrations-golib  events not recorded
                      calls POST qits-projects-service moveWorkStatus  (cycle)
                    calls GET qits-githost-service getBranch  events not recorded  %s

                unresolved: the pact eu.wohlben.qits:qits-landing-app-pacts-qits-docs-service:2026.1201.1 could not be read: no such jar in the registry
                """.formatted(GITHOST_UNREADABLE, GITHOST_UNREADABLE));
        assertThat(platform.requests("GET", DOOR)).singleElement()
                .satisfies(req -> assertThat(req.query()).isEqualTo("consumer=qits-landing-app"));
    }

    @Test
    void oneInteractionIsAskedForByItsSlug() throws Exception {
        platform.answer("GET", DOOR, fixture());

        Result r = run("userflows", "trace", "--consumer", "qits-landing-app", "--interaction", "transition-work-status");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("GET", DOOR)).singleElement().satisfies(req -> assertThat(req.query())
                .isEqualTo("consumer=qits-landing-app&interaction=transition-work-status"));
    }

    @Test
    void jsonIsTheDoorsAnswerUnchanged() throws Exception {
        platform.answer("GET", DOOR, fixture());

        Result r = run("userflows", "trace", "--consumer", "qits-landing-app", "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(JSON.readTree(r.out())).isEqualTo(JSON.readTree(fixture()));
    }

    @Test
    void aConsumerWithNoTraceSaysSo() {
        platform.answer("GET", DOOR, "{\"consumer\":\"qits-nothing\",\"traces\":[],\"unresolved\":[]}");

        Result all = run("userflows", "trace", "--consumer", "qits-nothing");
        Result one = run("userflows", "trace", "--consumer", "qits-nothing", "--interaction", "show-run");

        assertThat(all.exit()).isZero();
        assertThat(all.out()).isEqualTo("qits-nothing has no traced UI interaction.\n");
        assertThat(one.out()).isEqualTo("qits-nothing has no traced UI interaction show-run.\n");
    }

    @Test
    void aRefusalIsExitOneAndAWrongUseIsExitTwo() {
        platform.answer("GET", DOOR, 503, "{\"message\":\"qits-deployments cannot say what serves\"}");

        Result refused = run("userflows", "trace", "--consumer", "qits-landing-app");
        Result noConsumer = run("userflows", "trace");
        Result yaml = run("userflows", "trace", "--consumer", "qits-landing-app", "-o", "yaml");

        assertThat(refused.exit()).isEqualTo(1);
        assertThat(refused.err()).contains("503");
        assertThat(noConsumer.exit()).isEqualTo(2);
        assertThat(noConsumer.err()).contains("--consumer");
        assertThat(yaml.exit()).isEqualTo(2);
        assertThat(yaml.err()).contains("--output is table or json");
        assertThat(platform.requests("GET", DOOR)).hasSize(1);
    }
}
