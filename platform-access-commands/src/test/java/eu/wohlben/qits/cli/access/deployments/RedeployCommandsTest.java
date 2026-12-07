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

/** `qits deployments redeploy` against a fake edge and a fake idp (qits-3185). */
class RedeployCommandsTest {

    private static final Instant T0 = Instant.parse("2026-12-07T10:00:00Z");
    private static final String ENV = "6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f";
    private static final String OTHER_ENV = "1a2b3c4d-5e6f-7a8b-9c0d-1e2f3a4b5c6d";
    private static final String APP = ENV + ":qits-ci";
    private static final String QUEUED_ID = "0a1b2c3d-4e5f-6a7b-8c9d-0e1f2a3b4c5d";
    private static final String APPLICATIONS = "/deployments/api/applications";
    /** The path the fake matches; the client sends the colon as it is, as the provider records it. */
    private static final String REDEPLOY = APPLICATIONS + "/" + APP + "/redeploy";
    private static final ObjectMapper JSON = new ObjectMapper();

    private static final String QUEUED = """
            {"applicationId":"%s","applicationName":"qits-ci","environmentId":"%s",
             "deploymentId":"%s","version":"2026.1205.90000"}
            """.formatted(APP, ENV, QUEUED_ID);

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
                  {"id":"qits-ci","name":"qits-ci","environmentId":null,"environmentName":null},
                  {"id":"%s:qits-ci","name":"qits-ci","environmentId":"%s","environmentName":"staging"},
                  {"id":"%s","name":"qits-ci","environmentId":"%s","environmentName":"dev"},
                  {"id":"%s:qits-idp","name":"qits-idp","environmentId":"%s","environmentName":"dev"}]}
                """.formatted(OTHER_ENV, OTHER_ENV, APP, ENV, ENV, ENV));
        platform.answer("POST", REDEPLOY, 202, QUEUED);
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
    void aNameAndAnEnvironmentAreLookedUpAndRedeployedWithNoBody() {
        Result r = run("deployments", "redeploy", "--application", "qits-ci", "--environment", "dev");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("GET", APPLICATIONS)).hasSize(1);
        FakePlatform.Request sent = platform.requests("POST", REDEPLOY).getFirst();
        assertThat(sent.body()).isNullOrEmpty();
        assertThat(r.out()).isEqualTo("Redeploying qits-ci@2026.1205.90000 in dev "
                + "(queued as deployment " + QUEUED_ID + ")\n");
    }

    @Test
    void anApplicationDeployedInNoEnvironmentIsListedWithNullsAndSkipped() {
        Result r = run("deployments", "redeploy", "--application", "qits-ci", "--environment", "prod");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("no application qits-ci in prod").doesNotContain("Exception");
        assertThat(platform.requests("POST", REDEPLOY)).isEmpty();
    }

    @Test
    void anIdIsRedeployedWithoutTheListing() {
        Result r = run("deployments", "redeploy", "--application", APP);

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("GET", APPLICATIONS)).isEmpty();
        assertThat(platform.requests("POST", REDEPLOY)).hasSize(1);
        assertThat(r.out()).isEqualTo("Redeploying qits-ci@2026.1205.90000 in " + ENV
                + " (queued as deployment " + QUEUED_ID + ")\n");
    }

    @Test
    void jsonIsTheServicesAnswer() throws Exception {
        Result r = run("deployments", "redeploy", "--application", APP, "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(JSON.readTree(r.out())).isEqualTo(JSON.readTree(QUEUED));
    }

    @Test
    void aNameWithoutAnEnvironmentIsAUsageError() {
        Result r = run("deployments", "redeploy", "--application", "qits-ci");

        assertThat(r.exit()).isEqualTo(2);
        assertThat(r.err()).contains("--environment");
        assertThat(run("deployments", "redeploy").exit()).isEqualTo(2);
        assertThat(platform.requests("POST", REDEPLOY)).isEmpty();
    }

    @Test
    void anApplicationTheListingDoesNotHaveInThatEnvironmentRefusesWithExitOne() {
        Result r = run("deployments", "redeploy", "--application", "qits-idp", "--environment", "staging");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("no application qits-idp in staging");
        assertThat(r.out()).isEmpty();
    }

    @Test
    void aDeploymentInFlightRefusesWithExitOneAndTheServicesWords() {
        platform.answer("POST", REDEPLOY, 409, "{\"message\":\"deployment 1 of " + APP + " is STARTING: it decides "
                + "what runs, so a redeploy waits for it\"}");

        Result r = run("deployments", "redeploy", "--application", APP);

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("409").contains("a redeploy waits for it");
        assertThat(r.out()).isEmpty();
    }

    @Test
    void helpNamesTheRoles() {
        Result r = run("deployments", "redeploy", "--help");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("Usage:").contains("--environment=<environment>").contains("Takes qits:admin");
    }
}
