package eu.wohlben.qits.cli.access.githost;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.io.ByteArrayOutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/** Each githost read (qits-3387): found, empty, not found, githost down, an error with detail, and the cut. */
class GithostApiTest {

    private static final String REPO = "0a0b0c0d-0000-4000-8000-00000000000a";
    private static final String PATH = "/githost/api/repositories/" + REPO;

    private FakePlatform platform;
    private GithostApi api;

    @BeforeEach
    void start() throws Exception {
        platform = new FakePlatform();
        api = new GithostApi(new PlatformClient(() -> "agent-token"), platform.url());
    }

    @AfterEach
    void stop() {
        platform.close();
    }

    @Test
    void aProjectsRepositoriesAreFoundByIdOrSlugWithTheCallersBearer() throws Exception {
        platform.answer("GET", "/githost/api/projects/qits/repositories", """
                {"repositories":[],"entries":[{"repository":{"id":"%s","name":"qits-ci-service"},"declared":true}],
                 "wrapper":{"repositoryId":"w"}}
                """.formatted(REPO));

        JsonNode answer = api.projectRepositories("qits");

        assertThat(answer.path("entries").get(0).path("repository").path("id").asText()).isEqualTo(REPO);
        assertThat(platform.requests("GET", "/githost/api/projects/qits/repositories").getFirst().authorization())
                .isEqualTo("Bearer agent-token");
    }

    @Test
    void anUnknownProjectIsNoEntries() throws Exception {
        platform.answer("GET", "/githost/api/projects/nope/repositories",
                "{\"repositories\":[],\"entries\":[],\"wrapper\":null}");

        assertThat(api.projectRepositories("nope").path("entries")).isEmpty();
    }

    @Test
    void everyRecordAndNone() throws Exception {
        platform.answer("GET", "/githost/api/repository-records",
                "{\"repositories\":[{\"id\":\"%s\",\"declared\":false}]}".formatted(REPO));
        assertThat(api.repositoryRecords().path("repositories").get(0).path("declared").asBoolean(true)).isFalse();

        platform.answer("GET", "/githost/api/repository-records", "{\"repositories\":[]}");
        assertThat(api.repositoryRecords().path("repositories")).isEmpty();
    }

    @Test
    void eachHistoryReadSendsItsPathAndQuery() throws Exception {
        platform.answer("GET", PATH + "/branches", "{\"branches\":[]}");
        platform.answer("GET", PATH + "/commits", "{\"branch\":\"ticket/x\",\"commits\":[],\"truncated\":false}");
        platform.answer("GET", PATH + "/commits/abc/changes", "{\"files\":[],\"truncated\":false,\"total\":0}");
        platform.answer("GET", PATH + "/commits/abc/diff", "{\"diff\":\"\",\"truncated\":false}");
        platform.answer("GET", PATH + "/commit-subjects", "{\"branch\":\"main\"}");

        assertThat(api.branches(REPO).path("branches")).isEmpty();
        assertThat(api.commits(REPO, "ticket/x").path("commits")).isEmpty();
        api.commits(REPO, null);
        api.commitChanges(REPO, "abc", "p0");
        api.commitChanges(REPO, "abc", " ");
        api.commitDiff(REPO, "abc", "a b.md", "p0");
        api.commitSubjects(REPO, "main", 20);
        api.commitSubjects(REPO, null, null);

        assertThat(platform.requests("GET", PATH + "/commits")).extracting(FakePlatform.Request::query)
                .containsExactly("branch=ticket%2Fx", null);
        assertThat(platform.requests("GET", PATH + "/commits/abc/changes")).extracting(FakePlatform.Request::query)
                .containsExactly("parent=p0", null);
        assertThat(platform.requests("GET", PATH + "/commits/abc/diff").getFirst().query())
                .isEqualTo("path=a+b.md&parent=p0");
        assertThat(platform.requests("GET", PATH + "/commit-subjects")).extracting(FakePlatform.Request::query)
                .containsExactly("branch=main&limit=20", null);
    }

    @Test
    void archiveAndUnarchiveSendExpectedPostsAndBodies() throws Exception {
        platform.answer("POST", PATH + "/archive", 200,
                "{\"outcome\":\"archived\",\"archived\":true,\"detail\":\"ok\"}");
        platform.answer("POST", PATH + "/unarchive", 200,
                "{\"outcome\":\"unarchived\",\"archived\":false,\"detail\":\"ok\"}");

        assertThat(api.archiveRepository(REPO).path("archived").asBoolean()).isTrue();
        assertThat(api.archiveRepository(REPO, true).path("outcome").asText()).isEqualTo("archived");
        assertThat(api.unarchiveRepository(REPO).path("archived").asBoolean()).isFalse();

        var archiveRequests = platform.requests("POST", PATH + "/archive");
        assertThat(archiveRequests).hasSize(2);
        assertThat(archiveRequests.get(0).body()).isEmpty();
        assertThat(new ObjectMapper().readTree(archiveRequests.get(1).body()))
                .isEqualTo(new ObjectMapper().readTree("{\"purge\":true}"));

        var unarchiveRequests = platform.requests("POST", PATH + "/unarchive");
        assertThat(unarchiveRequests).hasSize(1);
        assertThat(unarchiveRequests.getFirst().body()).isEmpty();
    }

    @Test
    void restoreSendsTheNameAndOnlyTheFieldsGiven() throws Exception {
        String restore = "/githost/api/projects/qits/repositories/restore";
        platform.answer("POST", restore, 201, """
                {"repository":{"id":"%s","name":"archived_qits-old-service","archived":true},"projectId":"p"}
                """.formatted(REPO));

        api.restoreRepository("qits", "qits-old-service", null, null, null);
        api.restoreRepository("qits", "qits-old-service", " https://github.com/o/qits-old-service.git ",
                "qits-old", "service");

        var sent = platform.requests("POST", restore);
        assertThat(sent).hasSize(2);
        ObjectMapper json = new ObjectMapper();
        assertThat(json.readTree(sent.get(0).body())).isEqualTo(json.readTree("{\"name\":\"qits-old-service\"}"));
        assertThat(json.readTree(sent.get(1).body())).isEqualTo(json.readTree("""
                {"name":"qits-old-service","url":"https://github.com/o/qits-old-service.git",
                 "component":"qits-old","archetype":"SERVICE"}
                """));
    }

    @Test
    void deletingARepositoryWithHistoryThatIsNotArchivedIsRefusedWithTheGithostsSentence() {
        platform.answer("DELETE", PATH, 409, "{\"error\":\"archive-first\",\"detail\":\"Archive it first.\"}");

        assertThatThrownBy(() -> api.deleteRepository(REPO)).isInstanceOfSatisfying(CliFailure.class, f -> {
            assertThat(f.status()).isEqualTo(409);
            assertThat(f.getMessage()).contains("HTTP 409: archive-first: Archive it first.");
        });
    }

    @Test
    void aRepositoryTheGithostDoesNotHoldIsA404WithItsError() {
        platform.answer("GET", PATH + "/branches", 404, "{\"error\":\"no-such-repository\"}");

        assertThatThrownBy(() -> api.branches(REPO)).isInstanceOf(CliFailure.class)
                .hasMessageContaining("HTTP 404: no-such-repository");
    }

    @Test
    void theGithostsDetailIsShown() {
        platform.answer("GET", PATH + "/commits/abc/diff", 400, "{\"error\":\"bad-request\",\"detail\":\"path is required\"}");

        assertThatThrownBy(() -> api.commitDiff(REPO, "abc", null, null))
                .hasMessageContaining("HTTP 400: bad-request: path is required");
    }

    @Test
    void aGithostThatIsDownIsSaidSo() {
        GithostApi down = new GithostApi(new PlatformClient(() -> "t"), "http://127.0.0.1:1");

        assertThatThrownBy(() -> down.repositoryRecords()).isInstanceOf(CliFailure.class)
                .hasMessageContaining("Cannot reach http://127.0.0.1:1/githost/api/repository-records");
    }

    @Test
    void anAddressWithoutAHostIsAUsageError() {
        GithostApi bad = new GithostApi(new PlatformClient(() -> "t"), "githost");

        assertThatThrownBy(() -> bad.branches(REPO)).isInstanceOf(CliFailure.class)
                .hasMessage("'githost' is not a usable githost address.")
                .satisfies(e -> assertThat(((CliFailure) e).exitCode()).isEqualTo(CliFailure.USAGE));
        assertThatThrownBy(() -> new GithostApi(new PlatformClient(() -> "t"), "http://a b").branches(REPO))
                .hasMessageContaining("is not a usable githost address.");
    }

    @Test
    void aCutAnswerIsOneLineAndAnUncutOneIsNone() throws Exception {
        ObjectMapper json = new ObjectMapper();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        PrintStream stream = new PrintStream(err, true, StandardCharsets.UTF_8);

        GithostApi.truncation(stream, json.readTree("{\"truncated\":false}"), "not this");
        GithostApi.truncation(stream, json.readTree("{}"), "nor this");
        GithostApi.truncation(stream, null, "nor null");
        GithostApi.truncation(stream, json.readTree("{\"truncated\":true}"), "cut");

        assertThat(err.toString(StandardCharsets.UTF_8)).isEqualTo("cut" + System.lineSeparator());
    }
}
