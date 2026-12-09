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

/** `qits deployments decommission` and `decommissions` against a fake edge and a fake idp (qits-3529). */
class DecommissionCommandsTest {

    private static final Instant T0 = Instant.parse("2026-12-09T10:00:00Z");
    private static final String ENV = "6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f";
    private static final String APP = ENV + ":qits-edge-overlay";
    private static final String ROW_ID = "0a1b2c3d-4e5f-6a7b-8c9d-0e1f2a3b4c5d";
    private static final String APPLICATIONS = "/deployments/api/applications";
    /** The paths the fake matches; the client sends the colon as it is, as the provider records it. */
    private static final String DECOMMISSION = APPLICATIONS + "/" + APP + "/decommission";
    private static final String HISTORY = APPLICATIONS + "/" + APP + "/decommissions";
    private static final ObjectMapper JSON = new ObjectMapper();

    private static final String DONE = """
            {"applicationId":"%s","applicationName":"qits-edge-overlay","environmentId":"%s",
             "currentDeploymentId":"%s","previousStatus":"FAILED","decommissionedIds":["%s"],
             "removedArtifacts":[{"type":"oci","repository":"oci","name":"qits/qits-edge-overlay",
                                  "versions":["2026.1201.10000","2026.1202.10000"]}]}
            """.formatted(APP, ENV, ROW_ID, ROW_ID);

    private static final String RUNS = """
            {"decommissions":[
              {"id":"a1","applicationName":"qits-edge-overlay","environmentId":"%s","actor":"alice",
               "decommissionedAt":"2026-12-08T10:00:00Z","repositories":["qits-edge-overlay-service"],
               "purgeOutcome":"FAILED","removed":null,"failureDetail":"qits-artifacts answered 503"},
              {"id":"a2","applicationName":"qits-edge-overlay","environmentId":"%s","actor":null,
               "decommissionedAt":"2026-12-08T11:00:00Z","repositories":["qits-edge-overlay-service"],
               "purgeOutcome":"PURGED","removed":[{"type":"oci","repository":"oci",
               "name":"qits/qits-edge-overlay","versions":["2026.1201.10000"]}],"failureDetail":null},
              {"id":"a3","applicationName":"qits-edge-overlay","environmentId":"%s","actor":"alice",
               "decommissionedAt":"2026-12-08T12:00:00Z","repositories":[],
               "purgeOutcome":"PURGED","removed":[],"failureDetail":null}]}
            """.formatted(ENV, ENV, ENV);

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
                  {"id":"%s","name":"qits-edge-overlay","environmentId":"%s","environmentName":"dev"}]}
                """.formatted(APP, ENV));
        platform.answer("POST", DECOMMISSION, 200, DONE);
        platform.answer("GET", HISTORY, 200, RUNS);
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
    void eachRepositoryIsSentAndTheDeletedArtifactsArePrinted() throws Exception {
        Result r = run("deployments", "decommission", "--application", APP,
                "--repository", "qits-edge-overlay-service", "--repository", " qits-edge-overlay-oci ");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("GET", APPLICATIONS)).isEmpty();
        FakePlatform.Request sent = platform.requests("POST", DECOMMISSION).getFirst();
        assertThat(JSON.readTree(sent.body())).isEqualTo(JSON.readTree(
                "{\"repositories\":[\"qits-edge-overlay-service\",\"qits-edge-overlay-oci\"]}"));
        assertThat(r.out()).startsWith("Decommissioned qits-edge-overlay in " + ENV + " (was FAILED)\n"
                + "Deleted for good:\n")
                .contains("TYPE").contains("VERSIONS")
                .contains("qits/qits-edge-overlay").contains("2026.1201.10000,2026.1202.10000");
    }

    @Test
    void withoutARepositoryTheBodyIsEmptyAndANameIsLookedUp() throws Exception {
        Result r = run("deployments", "decommission", "--application", "qits-edge-overlay", "--environment", "dev");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("GET", APPLICATIONS)).hasSize(1);
        assertThat(JSON.readTree(platform.requests("POST", DECOMMISSION).getFirst().body()))
                .isEqualTo(JSON.readTree("{}"));
        assertThat(r.out()).startsWith("Decommissioned qits-edge-overlay in dev (was FAILED)\n");
    }

    @Test
    void nothingLeftToDeleteSaysSo() {
        platform.answer("POST", DECOMMISSION, 200, DONE.replaceAll("(?s)\"removedArtifacts\":\\[.*\\]", "\"removedArtifacts\":[]"));

        Result r = run("deployments", "decommission", "--application", APP);

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).endsWith("No published artifact was left to delete.\n").doesNotContain("Deleted for good");
    }

    @Test
    void jsonIsTheServicesAnswer() throws Exception {
        Result r = run("deployments", "decommission", "--application", APP, "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(JSON.readTree(r.out())).isEqualTo(JSON.readTree(DONE));
    }

    @Test
    void usageErrorsDecommissionNothing() {
        Result noEnvironment = run("deployments", "decommission", "--application", "qits-edge-overlay");
        assertThat(noEnvironment.exit()).isEqualTo(2);
        assertThat(noEnvironment.err()).contains("--environment");
        assertThat(run("deployments", "decommission").exit()).isEqualTo(2);
        assertThat(run("deployments", "decommission", "--application", APP, "-o", "yaml").exit()).isEqualTo(2);
        assertThat(run("deployments", "decommission", "--application", APP, "--repository", " ").exit()).isEqualTo(2);
        assertThat(platform.requests("POST", DECOMMISSION)).isEmpty();
    }

    @Test
    void aFailedPurgeIsExitOneWithTheServicesWords() {
        platform.answer("POST", DECOMMISSION, 502, "{\"message\":\"retired, but qits-artifacts could not purge\"}");

        Result r = run("deployments", "decommission", "--application", APP);

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("502").contains("could not purge");
        assertThat(r.out()).isEmpty();
    }

    @Test
    void helpSaysThePackagesAreDeletedForGood() {
        Result r = run("deployments", "decommission", "--help");

        assertThat(r.exit()).isZero();
        String help = r.out().replaceAll("\\s+", " ");
        assertThat(help).contains("Usage:").contains("--repository=<repository>")
                .contains("DELETE FOR GOOD").contains("Nothing restores them")
                .contains("gone for good").contains("Takes qits:admin");
    }

    @Test
    void theHistoryIsOneRowPerRunWithAFailedPurgeSaidPlainly() {
        Result r = run("deployments", "decommissions", "--application", APP);

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("GET", HISTORY)).hasSize(1);
        String[] lines = r.out().split("\n");
        assertThat(lines).hasSize(4);
        assertThat(lines[0]).contains("WHEN").contains("ACTOR").contains("OUTCOME").contains("REPOSITORIES")
                .contains("REMOVED");
        assertThat(lines[1]).contains("alice").contains("FAILED").contains("failed: qits-artifacts answered 503");
        assertThat(lines[2]).contains("an operator").contains("PURGED")
                .contains("oci qits/qits-edge-overlay 2026.1201.10000");
        assertThat(lines[3]).contains("PURGED").contains("nothing left");
    }

    @Test
    void theHistoryLooksUpANameAndPrintsJson() throws Exception {
        Result r = run("deployments", "decommissions", "--application", "qits-edge-overlay", "--environment", "dev",
                "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("GET", APPLICATIONS)).hasSize(1);
        assertThat(JSON.readTree(r.out())).isEqualTo(JSON.readTree(RUNS));
    }

    @Test
    void anEmptyHistorySaysSo() {
        platform.answer("GET", HISTORY, 200, "{\"decommissions\":[]}");

        Result r = run("deployments", "decommissions", "--application", APP);

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).isEqualTo("No decommission run is on record.\n");
    }
}
