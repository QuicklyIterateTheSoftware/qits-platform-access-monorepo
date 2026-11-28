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

/** `qits deployments rollback` against a fake edge and a fake idp (qits-2779). */
class RollbackCommandsTest {

    private static final Instant T0 = Instant.parse("2026-11-28T10:00:00Z");
    private static final String ENV = "6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f";
    private static final String APP = ENV + ":qits-ci";
    private static final String REPLACED = "0a1b2c3d-4e5f-6a7b-8c9d-0e1f2a3b4c5d";
    /** The path the fake matches; the client sends the colon as it is, as the provider records it. */
    private static final String ROLLBACK = "/deployments/api/applications/" + APP + "/rollback";
    private static final ObjectMapper JSON = new ObjectMapper();

    private static final String QUEUED = """
            {"applicationId":"%s","applicationName":"qits-ci","environmentId":"%s",
             "fromVersion":"2026.1121.90000","toVersion":"2026.1120.90000","deploymentId":"%s"}
            """.formatted(APP, ENV, REPLACED);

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
        platform.answer("POST", ROLLBACK, 202, QUEUED);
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
    void postsTheVersionAndReasonAndPrintsOneLine() throws Exception {
        Result r = run("deployments", "rollback", "--application", APP, "--version", "2026.1120.90000",
                "--reason", "the newer version answers 500");

        assertThat(r.exit()).as(r.err()).isZero();
        FakePlatform.Request sent = platform.requests("POST", ROLLBACK).getFirst();
        assertThat(JSON.readTree(sent.body())).isEqualTo(JSON.readTree(
                "{\"version\":\"2026.1120.90000\",\"reason\":\"the newer version answers 500\"}"));
        assertThat(r.out()).isEqualTo("Rolling qits-ci in " + ENV + " back from 2026.1121.90000 to 2026.1120.90000 "
                + "(queued; replaces deployment " + REPLACED + ")\n");
    }

    @Test
    void jsonIsTheServicesAnswer() throws Exception {
        Result r = run("deployments", "rollback", "--application", APP, "--version", "2026.1120.90000",
                "--reason", "why", "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(JSON.readTree(r.out())).isEqualTo(JSON.readTree(QUEUED));
    }

    @Test
    void theApplicationVersionAndReasonAreRequired() {
        assertThat(run("deployments", "rollback", "--version", "v", "--reason", "r").exit()).isEqualTo(2);
        assertThat(run("deployments", "rollback", "--application", APP, "--reason", "r").exit()).isEqualTo(2);
        assertThat(run("deployments", "rollback", "--application", APP, "--version", "v").exit()).isEqualTo(2);
        assertThat(run("deployments", "rollback", "--application", APP, "--version", "v", "--reason", " ").exit())
                .isEqualTo(2);
        assertThat(platform.requests("POST", ROLLBACK)).isEmpty();
    }

    @Test
    void helpAnswersDespiteItsOwnVersionFlag() {
        Result r = run("deployments", "rollback", "--help");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("Usage:").contains("--version=<version>").contains("Takes qits:admin");
    }

    @Test
    void aVersionThatNeverServedRefusesWithExitOneAndTheServicesWords() {
        platform.answer("POST", ROLLBACK, 409, "{\"message\":\"2026.1.1 never served qits-ci here; it served "
                + "2026.1120.90000, 2026.1121.90000\"}");

        Result r = run("deployments", "rollback", "--application", APP, "--version", "2026.1.1", "--reason", "why");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("409").contains("never served qits-ci here");
        assertThat(r.out()).isEmpty();
    }

    @Test
    void anUnknownApplicationRefusesWithExitOne() {
        platform.answer("POST", ROLLBACK, 404, "{\"message\":\"nothing was ever deployed for " + APP + "\"}");

        Result r = run("deployments", "rollback", "--application", APP, "--version", "v", "--reason", "why");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("404");
    }
}
