package eu.wohlben.qits.cli.access.maintenance;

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

/** `qits maintenance …` against a fake edge (projects and maintenance) and a fake idp. */
class MaintenanceCommandsTest {

    private static final Instant T0 = Instant.parse("2026-10-02T10:00:00Z");
    private static final String REQUEST = "4f2a91c0-2222-3333-4444-555555555555";
    private static final String JOB = "6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f";
    private static final String VERSIONS_DOOR = "/maintenance/api/artifacts/versions";
    private static final String INGEST_DOOR = "/maintenance/api/artifacts/ingest";
    private static final String SBOM_JOB = "7f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e60";
    private static final String STANDING_DOOR = "/maintenance/api/bumps/standing";
    private static final String LATEST_DOOR = "/maintenance/api/adoption/latest";
    private static final String BY_RELEASE_DOOR = "/maintenance/api/adoption/by-release";
    private static final String PROJECT = "00000000-0000-4000-8000-000000000001";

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
        env.put("QITS_PROJECTS_URL", platform.url());
        new SessionFile(home.resolve("qits")).write(new Session(idp.url(), "qits-cli", FakeIdp.SECRET + "access-0",
                T0.plus(Duration.ofMinutes(10)), idp.issueRefreshToken(), T0.plus(Duration.ofDays(30))));
        platform.answer("GET", "/maintenance/api/bumps/" + JOB, """
                {"id":"%s","mode":"AUTOMATION","repository":"qits-landing-app",
                 "branch":"maintenance/automations/screenshot-baselines/%s","status":"SUCCEEDED",
                 "message":"new baselines on maintenance/automations/screenshot-baselines/%s at abc, joined to release request %s",
                 "resultSha":"abc","releaseRequestId":"%s"}
                """.formatted(JOB, REQUEST, REQUEST, REQUEST, REQUEST));
        platform.answer("GET", VERSIONS_DOOR, """
                [{"version":"2026.1104.1","repository":"qits-eventstream-javalib","occurredAt":"2026-10-01T10:00:00Z",
                  "sbomStatus":"PENDING","sbomError":null,"ingestedAt":null},
                 {"version":"2026.1020.1","repository":"qits-eventstream-javalib","occurredAt":"2026-09-20T10:00:00Z",
                  "sbomStatus":"FAILED","sbomError":"the sbom answer is not a CycloneDX document","ingestedAt":null}]
                """);
        platform.answer("POST", INGEST_DOOR, 202, "{\"id\":\"" + SBOM_JOB + "\"}");
        platform.answer("GET", STANDING_DOOR, """
                {"outcome":"WAITING_ON_RELEASES","summary":"all 2 owed bump(s) wait on a release already on its way",
                 "capacity":10,"free":2,"ciQueued":0,"owed":2,"held":1,"picks":[],"refused":[],
                 "standing":[
                  {"repository":"qits-workspace-daemon","reason":"BLOCKED","blockedBy":["qits-workspace-oci"],
                   "changes":[{"ecosystem":"docker","name":"qits/workspace","from":"2026.1216.1","to":"2026.1217.1"},
                              {"ecosystem":"maven","name":"eu.wohlben.qits:qits-eventstream","from":"1","to":"2"}],
                   "owedSince":"2026-12-16T20:00:00Z"},
                  {"repository":"qits-workspace-oci","reason":"HELD","blockedBy":[],
                   "changes":[{"ecosystem":"npm","name":"@qits/cli","from":"2026.1216.1","to":"2026.1217.1"}],
                   "owedSince":null}]}
                """);
        platform.answer("GET", "/projects/api/projects", """
                {"entries":[{"project":{"id":"%s","slug":"qits","name":"qits"}}]}
                """.formatted(PROJECT));
        platform.answer("GET", LATEST_DOOR, """
                {"repositories":[
                  {"repository":"contract-events-javalib","catalogId":"c2","version":"2026.905.3","adopted":0,"adopters":1},
                  {"repository":"contract-ui-jslib","catalogId":"c3","version":"2026.905.1","adopted":1,"adopters":2}]}
                """);
        platform.answer("GET", BY_RELEASE_DOOR, """
                {"repository":"contract-ui-jslib","catalogId":"c1","version":"2026.905.1",
                 "packages":[{"ecosystem":"npm","name":"@qits/contract-ui"}],
                 "adopters":[
                  {"repository":"contract-admin-frontend","catalogId":"c2","repositoryStatus":"OK","archetype":"FRONTEND",
                   "depth":1,"via":["contract-ui-jslib"],"state":"PENDING","adoptedVersion":null,"adoptedAt":null},
                  {"repository":"contract-frontend","catalogId":"c3","repositoryStatus":"OK","archetype":"FRONTEND",
                   "depth":1,"via":["contract-ui-jslib"],"state":"ADOPTED","adoptedVersion":"2026.905.2",
                   "adoptedAt":"2026-01-01T00:00:00Z"},
                  {"repository":"contract-service","catalogId":"c4","repositoryStatus":"OK","archetype":"SERVICE",
                   "depth":2,"via":["contract-admin-frontend","contract-frontend"],"state":"PENDING",
                   "adoptedVersion":null,"adoptedAt":null}]}
                """);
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
    void bumpShowsTheJob() {
        Result r = run("maintenance", "bump", JOB);

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("AUTOMATION").contains("SUCCEEDED").contains("joined to release request " + REQUEST);
    }

    @Test
    void bumpsListsEveryOwedBumpWithItsStateWhatItWaitsOnAndWhatItMoves() {
        Result r = run("maintenance", "bumps");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("all 2 owed bump(s) wait on a release already on its way")
                .contains("2 owed, 1 in flight")
                .contains("REPOSITORY").contains("STATE").contains("WAITS ON").contains("CHANGES")
                .contains("qits-workspace-daemon").contains("WAITING").contains("qits-workspace-oci")
                .contains("qits/workspace 2026.1216.1 → 2026.1217.1 (+1 more)")
                .contains("IN FLIGHT").contains("@qits/cli 2026.1216.1 → 2026.1217.1");
    }

    @Test
    void bumpsSaysSoWhenNoneIsOwed() {
        platform.answer("GET", STANDING_DOOR, """
                {"outcome":"NOTHING_OWED","summary":"nothing is owed a bump","owed":0,"held":0,"picks":[],
                 "standing":[],"refused":[]}
                """);
        Result r = run("maintenance", "bumps");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("No version bump is owed.").doesNotContain("REPOSITORY");
    }

    @Test
    void bumpsJsonPrintsTheAnswerAsIs() {
        Result r = run("maintenance", "bumps", "-o", "json");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("\"standing\"").contains("\"blockedBy\"");
    }

    @Test
    void adoptionLatestListsEachLibrarysNewestReleaseWithAdoptedOfAdopters() {
        Result r = run("maintenance", "adoption", "latest");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("REPOSITORY").contains("VERSION").contains("ADOPTED").contains("ADOPTERS")
                .contains("contract-events-javalib").contains("2026.905.3")
                .contains("contract-ui-jslib").contains("2026.905.1");
        assertThat(platform.requests("GET", LATEST_DOOR).getFirst().query()).isNull();
    }

    @Test
    void adoptionLatestOfAProjectSendsTheProjectsId() {
        Result r = run("maintenance", "--project", "qits", "adoption", "latest");

        assertThat(r.exit()).isZero();
        assertThat(platform.requests("GET", LATEST_DOOR).getFirst().query()).isEqualTo("project=" + PROJECT);
    }

    @Test
    void adoptionLatestSaysSoWhenNothingIsConsumed() {
        platform.answer("GET", LATEST_DOOR, "{\"repositories\":[]}");
        Result r = run("maintenance", "adoption", "latest", "--project", "qits");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("No released library of project qits is consumed by another repository.")
                .doesNotContain("REPOSITORY");
    }

    @Test
    void adoptionLatestJsonPrintsTheAnswerAsIs() {
        Result r = run("maintenance", "adoption", "latest", "-o", "json");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("\"repositories\"").contains("\"adopters\" : 2");
    }

    @Test
    void adoptionReleaseFollowsTheReleaseThroughEveryDownstreamRepository() {
        Result r = run("maintenance", "adoption", "release", "contract-ui-jslib", "2026.905.1");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("contract-ui-jslib 2026.905.1 (npm @qits/contract-ui)")
                .contains("1 of 3 downstream repositories adopted it")
                .contains("STATE").contains("DEPTH").contains("ADOPTED IN").contains("VIA")
                .contains("contract-frontend").contains("ADOPTED").contains("2026.905.2")
                .contains("contract-service").contains("PENDING")
                .contains("contract-admin-frontend, contract-frontend");
        assertThat(platform.requests("GET", BY_RELEASE_DOOR).getFirst().query())
                .isEqualTo("repository=contract-ui-jslib&version=2026.905.1");
    }

    @Test
    void adoptionReleaseNobodyConsumesSaysSo() {
        platform.answer("GET", BY_RELEASE_DOOR, """
                {"repository":"contract-ui-jslib","catalogId":"c1","version":"2026.905.1",
                 "packages":[{"ecosystem":"npm","name":"@qits/contract-ui"}],"adopters":[]}
                """);
        Result r = run("maintenance", "adoption", "release", "contract-ui-jslib", "2026.905.1");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("contract-ui-jslib 2026.905.1").contains("No repository consumes it.")
                .doesNotContain("STATE");
    }

    @Test
    void adoptionReleaseJsonPrintsTheAnswerAsIs() {
        Result r = run("maintenance", "adoption", "release", "contract-ui-jslib", "2026.905.1", "-o", "json");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("\"adopters\"").contains("\"adoptedVersion\"");
    }

    @Test
    void adoptionReleaseWithoutAVersionIsAUsageError() {
        Result r = run("maintenance", "adoption", "release", "contract-ui-jslib");

        assertThat(r.exit()).isEqualTo(2);
        assertThat(platform.requests("GET", BY_RELEASE_DOOR)).isEmpty();
    }

    @Test
    void adoptionReleaseRefusesTheInheritedRepositoryOption() {
        Result r = run("maintenance", "--repository", "contract-ui-jslib", "adoption", "release",
                "contract-ui-jslib", "2026.905.1");

        assertThat(r.exit()).isEqualTo(2);
        assertThat(r.err()).contains("name the repository as the first parameter");
        assertThat(platform.requests("GET", BY_RELEASE_DOOR)).isEmpty();
    }

    @Test
    void adoptionReleaseHelpWorksDespiteItsVersionParameter() {
        Result r = run("maintenance", "adoption", "release", "--help");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("Usage:").contains("<repository>").contains("<version>");
        assertThat(r.err()).isEmpty();
    }

    @Test
    void theHelpNamesRemainingCommandsAndNotAutomations() {
        Result r = run("maintenance", "--help");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("bump").contains("bumps").contains("sbom").contains("artifacts").contains("adoption")
                .doesNotContain("automations").doesNotContain("screenshot-baselines");
    }

    @Test
    void sbomVersionsListsEachVersionWithItsStatus() {
        Result r = run("maintenance", "sbom", "versions", "--ecosystem", "maven", "--name",
                "eu.wohlben.qits:qits-eventstream-javalib");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("VERSION").contains("STATUS").contains("REPOSITORY").contains("RELEASED")
                .contains("ERROR").contains("2026.1104.1").contains("PENDING").contains("2026.1020.1")
                .contains("FAILED").contains("the sbom answer is not a CycloneDX document")
                .contains("qits-eventstream-javalib");
        FakePlatform.Request sent = platform.requests("GET", VERSIONS_DOOR).getFirst();
        assertThat(sent.query()).isEqualTo("ecosystem=maven&name=eu.wohlben.qits%3Aqits-eventstream-javalib");
    }

    @Test
    void sbomVersionsJsonPrintsTheAnswerAsIs() {
        Result r = run("maintenance", "sbom", "versions", "--ecosystem", "maven", "--name", "x", "-o", "json");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("\"version\"").contains("\"sbomStatus\"");
    }

    @Test
    void anEmptyVersionsListSaysNoReleaseIsKnown() {
        platform.answer("GET", VERSIONS_DOOR, "[]");
        Result r = run("maintenance", "sbom", "versions", "--ecosystem", "maven", "--name", "eu.wohlben.qits:none");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("No released version of eu.wohlben.qits:none (maven) is known.");
    }

    @Test
    void sbomVersionsOfABadEcosystemIsRefused() {
        platform.answer("GET", VERSIONS_DOOR, 400, "{\"message\":\"ecosystem is maven, npm, docker or daemon\"}");
        Result r = run("maintenance", "sbom", "versions", "--ecosystem", "bogus", "--name", "x");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("ecosystem is maven, npm, docker or daemon");
    }

    @Test
    void sbomRereadQueuesAJobAndPrintsItsId() {
        Result r = run("maintenance", "sbom", "reread", "--ecosystem", "maven", "--name",
                "eu.wohlben.qits:qits-eventstream-javalib", "--version", "2026.1020.1");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("Queued an SBOM read of eu.wohlben.qits:qits-eventstream-javalib 2026.1020.1 "
                + "(maven): job " + SBOM_JOB).contains("read asynchronously");
        assertThat(platform.requests("POST", INGEST_DOOR)).hasSize(1);
        FakePlatform.Request sent = platform.requests("POST", INGEST_DOOR).getFirst();
        assertThat(sent.body()).contains("\"ecosystem\":\"maven\"")
                .contains("\"name\":\"eu.wohlben.qits:qits-eventstream-javalib\"")
                .contains("\"version\":\"2026.1020.1\"");
    }

    @Test
    void sbomRereadRefusalIsPassedOn() {
        platform.answer("POST", INGEST_DOOR, 403, "{\"message\":\"this credential is qits:agent, which reads but "
                + "does not write\"}");
        Result r = run("maintenance", "sbom", "reread", "--ecosystem", "maven", "--name",
                "eu.wohlben.qits:qits-eventstream-javalib", "--version", "2026.1020.1");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("this credential is qits:agent, which reads but does not write");
    }

    @Test
    void sbomRereadHelpWorksDespiteItsOwnVersionFlag() {
        // Regression: --version collides with the mixin's -V/--version, so this command cannot use
        // mixinStandardHelpOptions. See AGENTS.md.
        Result r = run("maintenance", "sbom", "reread", "--help");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("Usage:");
        assertThat(r.err()).isEmpty();
    }
}
