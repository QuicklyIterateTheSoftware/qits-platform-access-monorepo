package eu.wohlben.qits.cli.access;

import com.fasterxml.jackson.databind.ObjectMapper;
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

/**
 * The five list reads the landing app's Components page makes, as commands (qits-3659): {@code qits
 * deployments applications} and {@code list}, {@code qits targets swarm-services}, {@code qits
 * maintenance artifacts} and {@code qits repositories loc}, each as a table and with {@code -o json},
 * against a fake edge and a fake idp.
 */
class ComponentsListCommandsTest {

    private static final Instant T0 = Instant.parse("2026-12-10T10:00:00Z");
    private static final ObjectMapper JSON = new ObjectMapper();

    private static final String APPLICATIONS = """
            {"applications":[
              {"id":"env-1:qits-ci","repoId":"qits-ci-service","name":"qits-ci","environmentId":"env-1",
               "environmentName":"dev","availableOnEnv":false,"branch":null,"healthPath":"/q/health/ready",
               "createdAt":"2026-12-01T00:00:00Z"},
              {"id":"qits-stt","repoId":null,"name":"qits-stt","environmentId":null,"environmentName":null,
               "availableOnEnv":false,"branch":null,"healthPath":null,"createdAt":"2026-12-02T00:00:00Z"}]}""";

    private static final String DEPLOYMENTS = """
            {"deployments":[
              {"id":"d-1","applicationId":"env-1:qits-ci","applicationName":"qits-ci","version":"2026.1201.1",
               "commitSha":"abc","runId":"r-1","status":"ACTIVE","containerName":"dev-qits-ci","detail":null,
               "createdAt":"2026-12-01T00:00:00Z","finishedAt":"2026-12-01T00:01:00Z","retiredSettings":null},
              {"id":"d-2","applicationId":"env-1:qits-ci","applicationName":"qits-ci","version":"2026.1202.1",
               "commitSha":"def","runId":"r-2","status":"FAILED","containerName":"dev-qits-ci",
               "detail":"health check timed out","createdAt":"2026-12-02T00:00:00Z","finishedAt":null,
               "retiredSettings":null}]}""";

    private static final String SWARM = """
            [{"id":"l2izhr0o4tjq","name":"dev-qits-artifacts","mode":"replicated","replicas":"1/1",
              "image":"registry/qits/qits-artifacts:09920e6","ports":"","updatedAt":null}]""";

    private static final String ARTIFACTS = """
            [{"ecosystem":"maven","name":"eu.wohlben.qits:contract-core","repository":"contract-javalib",
              "latest":"2026.1101.2","version":"2026.1101.2","occurredAt":"2026-01-01T00:00:00Z",
              "sbomStatus":"INGESTED","dependentCount":3,"behindCount":1},
             {"ecosystem":"docker","name":"qits/contract-service","repository":"contract-service","latest":null,
              "version":"2026.1102.1","occurredAt":"2026-01-01T00:00:00Z","sbomStatus":"MISSING",
              "dependentCount":0,"behindCount":0}]""";

    private static final String LOC = """
            {"entries":[
              {"repositoryId":"repo-1","commitSha":"0123456789abcdef0123","status":"COUNTED","languages":[
                {"language":"Java","category":"CODE","mainLines":300,"testLines":200},
                {"language":"Markdown","category":"DOCS","mainLines":10,"testLines":0}]},
              {"repositoryId":"repo-2","commitSha":"fedcba9876543210fedc","status":"PENDING","languages":[]}]}""";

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
        env.put("TZ", "UTC");
        for (String app : new String[] {"DEPLOYMENTS", "SYSTEM", "MAINTENANCE", "GITHOST"}) {
            env.put("QITS_" + app + "_URL", platform.url());
        }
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
    void applicationsAreATableWithADashWhereThereIsNoEnvironment() throws Exception {
        platform.answer("GET", "/deployments/api/applications", APPLICATIONS);

        Result r = run("deployments", "applications");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("NAME", "ENVIRONMENT ID", "REPOSITORY")
                .containsPattern("qits-ci +dev +env-1 +qits-ci-service +- ")
                .containsPattern("qits-stt +- +- +- +- ");
        Result json = run("deployments", "applications", "-o", "json");
        assertThat(JSON.readTree(json.out())).isEqualTo(JSON.readTree(APPLICATIONS));
    }

    @Test
    void deploymentsListOneEnvironment() throws Exception {
        platform.answer("GET", "/deployments/api/deployments", DEPLOYMENTS);

        Result r = run("deployments", "list", "--environment", "env-1");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("GET", "/deployments/api/deployments")).singleElement()
                .satisfies(request -> assertThat(request.query()).isEqualTo("environmentId=env-1"));
        assertThat(r.out()).contains("APPLICATION", "STATUS", "DETAIL")
                .containsPattern("qits-ci +2026\\.1201\\.1 +ACTIVE ")
                .containsPattern("qits-ci +2026\\.1202\\.1 +FAILED .*health check timed out");
        Result json = run("deployments", "list", "--environment", "env-1", "-o", "json");
        assertThat(JSON.readTree(json.out())).isEqualTo(JSON.readTree(DEPLOYMENTS));
    }

    @Test
    void deploymentsListNeedsAnEnvironment() {
        Result r = run("deployments", "list");

        assertThat(r.exit()).isEqualTo(2);
        assertThat(platform.requests("GET", "/deployments/api/deployments")).isEmpty();
    }

    @Test
    void swarmServicesAreATable() throws Exception {
        platform.answer("GET", "/system/api/swarm/services", SWARM);

        Result r = run("targets", "swarm-services");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("REPLICAS", "IMAGE")
                .containsPattern("dev-qits-artifacts +replicated +1/1 +registry/qits/qits-artifacts:09920e6 +- +- ");
        Result json = run("targets", "swarm-services", "-o", "json");
        assertThat(JSON.readTree(json.out())).isEqualTo(JSON.readTree(SWARM));
    }

    @Test
    void noSwarmServicesSaysSo() {
        platform.answer("GET", "/system/api/swarm/services", "[]");

        assertThat(run("targets", "swarm-services").out()).isEqualTo("The swarm runs no services.\n");
    }

    @Test
    void artifactsAreATableAndRepositoryNarrowsIt() throws Exception {
        platform.answer("GET", "/maintenance/api/artifacts", ARTIFACTS);

        Result all = run("maintenance", "artifacts");

        assertThat(all.exit()).as(all.err()).isZero();
        assertThat(all.out()).contains("ECOSYSTEM", "DEPENDENTS", "BEHIND")
                .containsPattern("eu\\.wohlben\\.qits:contract-core +maven +contract-javalib +2026\\.1101\\.2 "
                        + "+2026\\.1101\\.2 .* INGESTED +3 +1")
                .containsPattern("qits/contract-service +docker +contract-service +2026\\.1102\\.1 +- .* MISSING +0 +0");
        Result one = run("maintenance", "artifacts", "--repository", "contract-service");
        assertThat(one.out()).contains("qits/contract-service").doesNotContain("contract-core");
        Result json = run("maintenance", "artifacts", "-o", "json");
        assertThat(JSON.readTree(json.out())).isEqualTo(JSON.readTree(ARTIFACTS));
    }

    @Test
    void artifactsRefuseAProject() {
        Result r = run("maintenance", "--project", "qits", "artifacts");

        assertThat(r.exit()).isEqualTo(2);
        assertThat(platform.requests("GET", "/maintenance/api/artifacts")).isEmpty();
    }

    @Test
    void locIsOneRowPerLanguageNamedFromTheRecords() throws Exception {
        platform.answer("GET", "/githost/api/loc", LOC);
        platform.answer("GET", "/githost/api/repository-records", """
                {"repositories":[{"id":"repo-1","projectId":"p","name":"qits-ci-service","declared":true}]}""");

        Result r = run("repositories", "loc");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("LANGUAGE", "CATEGORY", "MAIN", "TEST")
                .containsPattern("qits-ci-service +COUNTED +0123456789ab +Java +CODE +300 +200")
                .containsPattern("qits-ci-service +COUNTED +0123456789ab +Markdown +DOCS +10 +0")
                .containsPattern("repo-2 +PENDING +fedcba987654 +- +- +- +-");
        Result json = run("repositories", "loc", "-o", "json");
        assertThat(JSON.readTree(json.out())).isEqualTo(JSON.readTree(LOC));
    }

    @Test
    void locShowsTheIdsWhenTheRecordsCannotBeRead() {
        platform.answer("GET", "/githost/api/loc", LOC);

        Result r = run("repositories", "loc");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).containsPattern("repo-1 +COUNTED +0123456789ab +Java");
    }
}
