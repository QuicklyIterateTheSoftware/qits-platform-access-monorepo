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

/** `qits deployments retire` against a fake edge and a fake idp (qits-3261). */
class RetireCommandsTest {

    private static final Instant T0 = Instant.parse("2026-12-08T10:00:00Z");
    private static final String ENV = "6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f";
    private static final String OTHER_ENV = "1a2b3c4d-5e6f-7a8b-9c0d-1e2f3a4b5c6d";
    private static final String APP = ENV + ":qits-edge-overlay";
    private static final String ROW_ID = "0a1b2c3d-4e5f-6a7b-8c9d-0e1f2a3b4c5d";
    private static final String APPLICATIONS = "/deployments/api/applications";
    /** The path the fake matches; the client sends the colon as it is, as the provider records it. */
    private static final String RETIRE = APPLICATIONS + "/" + APP + "/retire";
    private static final ObjectMapper JSON = new ObjectMapper();

    private static final String QUEUED = """
            {"applicationId":"%s","applicationName":"qits-edge-overlay","environmentId":"%s",
             "serviceName":"swarm-edge-overlay-1","deploymentId":"%s","previousStatus":"ACTIVE"}
            """.formatted(APP, ENV, ROW_ID);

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
        platform.answer("GET", APPLICATIONS, 200, """
                {"applications":[
                  {"id":"qits-edge-overlay","name":"qits-edge-overlay","environmentId":null,"environmentName":null},
                  {"id":"%s:qits-edge-overlay","name":"qits-edge-overlay","environmentId":"%s","environmentName":"staging"},
                  {"id":"%s","name":"qits-edge-overlay","environmentId":"%s","environmentName":"dev"},
                  {"id":"%s:qits-idp","name":"qits-idp","environmentId":"%s","environmentName":"dev"}]}
                """.formatted(OTHER_ENV, OTHER_ENV, APP, ENV, ENV, ENV));
        platform.answer("POST", RETIRE, 202, QUEUED);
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
    void aNameAndAnEnvironmentAreLookedUpAndRetiredWithNoBody() {
        Result r = run("deployments", "retire", "--application", "qits-edge-overlay", "--environment", "dev");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("GET", APPLICATIONS)).hasSize(1);
        FakePlatform.Request sent = platform.requests("POST", RETIRE).getFirst();
        assertThat(sent.body()).isNullOrEmpty();
        assertThat(r.out()).isEqualTo("Retiring qits-edge-overlay in dev "
                + "(queued; removes service swarm-edge-overlay-1, was ACTIVE)\n");
    }

    @Test
    void anIdIsRetiredWithoutTheListing() {
        Result r = run("deployments", "retire", "--application", APP);

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("GET", APPLICATIONS)).isEmpty();
        assertThat(platform.requests("POST", RETIRE)).hasSize(1);
        assertThat(r.out()).isEqualTo("Retiring qits-edge-overlay in " + ENV
                + " (queued; removes service swarm-edge-overlay-1, was ACTIVE)\n");
    }

    @Test
    void jsonIsTheServicesAnswer() throws Exception {
        Result r = run("deployments", "retire", "--application", APP, "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(JSON.readTree(r.out())).isEqualTo(JSON.readTree(QUEUED));
    }

    @Test
    void aNameWithoutAnEnvironmentIsAUsageErrorAndRetiresNothing() {
        Result r = run("deployments", "retire", "--application", "qits-edge-overlay");

        assertThat(r.exit()).isEqualTo(2);
        assertThat(r.err()).contains("--environment");
        assertThat(run("deployments", "retire").exit()).isEqualTo(2);
        assertThat(run("deployments", "retire", "--application", APP, "-o", "yaml").exit()).isEqualTo(2);
        assertThat(platform.requests("POST", RETIRE)).isEmpty();
    }

    @Test
    void anApplicationTheListingDoesNotHaveInThatEnvironmentRefusesWithExitOne() {
        Result r = run("deployments", "retire", "--application", "qits-idp", "--environment", "staging");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("no application qits-idp in staging");
        assertThat(r.out()).isEmpty();
        assertThat(platform.requests("POST", RETIRE)).isEmpty();
    }

    @Test
    void aDeploymentInFlightRefusesWithExitOneAndTheServicesWords() {
        platform.answer("POST", RETIRE, 409, "{\"message\":\"the newest deployment of " + APP + " is STARTING: "
                + "the deploy worker still has work for it\"}");

        Result r = run("deployments", "retire", "--application", APP);

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("409").contains("still has work for it");
        assertThat(r.out()).isEmpty();
    }

    @Test
    void helpSaysWhatGoesWhatStaysAndThatARollbackDoesNotUndoIt() {
        Result r = run("deployments", "retire", "--help");

        assertThat(r.exit()).isZero();
        String help = r.out().replaceAll("\\s+", " ");
        assertThat(help).contains("Usage:").contains("--environment=<environment>")
                .contains("swarm service").contains("catalogue row").contains("settings").contains("idp client")
                .contains("keeps its databases and volumes").contains("A rollback does not undo it")
                .contains("Takes qits:admin");
    }
}
