package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.cli.access.AccessCli;
import eu.wohlben.qits.cli.access.FakeIdp;
import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.FakeTime;
import eu.wohlben.qits.cli.access.idp.TokenClient;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.session.Session;
import eu.wohlben.qits.cli.access.session.SessionFile;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import picocli.CommandLine;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.PrintStream;
import java.io.PrintWriter;
import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import java.time.Duration;
import java.time.Instant;
import java.util.HashMap;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * {@code qits release-request comments} and its writes (qits-3639), as a person types them, in this
 * process, against a fake platform: the project on qits-projects, the repository on the githost, and
 * the request and its threads on qits-release.
 */
class ReleaseRequestCommentsCommandsTest {

    private static final Instant T0 = Instant.parse("2026-12-09T10:00:00Z");
    private static final ObjectMapper JSON = new ObjectMapper();
    private static final char ESC = 0x1B;
    private static final String QITS = "8f1c2d3e-0000-4000-8000-000000000001";
    private static final String CI = "0a0b0c0d-0000-4000-8000-00000000000a";
    private static final String OPEN = "11111111-2222-3333-4444-555555555555";
    private static final String DONE = "77777777-2222-3333-4444-555555555555";
    private static final String T1 = "0193a1b2-0000-7000-8000-000000000001";
    private static final String C1 = "0193a1b2-0000-7000-8000-000000000002";
    private static final String REQUESTS = "/release/api/repositories/" + CI + "/release-requests";
    private static final String THREADS = REQUESTS + "/" + OPEN + "/threads";
    private static final String OPENAPI = "/release/q/openapi";

    private static final String DOCUMENT = """
            {"openapi":"3.1.0",
             "components":{"schemas":{
               "StartThread":{"type":"object","required":["body"],
                 "properties":{"body":{"type":"string"},"anchor":{"type":"object"}}},
               "CommentBody":{"type":"object","required":["body"],"properties":{"body":{"type":"string"}}}}},
             "paths":{
               "/release/api/repositories/{repoId}/release-requests/{requestId}/threads":{
                 "post":{"requestBody":{"content":{"application/json":
                   {"schema":{"$ref":"#/components/schemas/StartThread"}}}}}},
               "/release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/comments":{
                 "post":{"requestBody":{"content":{"application/json":
                   {"schema":{"$ref":"#/components/schemas/CommentBody"}}}}}},
               "/release/api/repositories/{repoId}/release-requests/{requestId}/threads/{threadId}/comments/{commentId}":{
                 "patch":{"requestBody":{"content":{"application/json":
                   {"schema":{"$ref":"#/components/schemas/CommentBody"}}}}}}}}
            """;

    private static final String THREAD = """
            {"id":"%s","startedBy":"alice","resolved":%s,"resolvedBy":%s,
             "anchor":{"path":"src/App.java","lineStart":40,"lineEnd":44,"sha":"abc","outdated":true},
             "comments":[
               {"id":"%s","author":"ali\\u001b[2Jce","body":"Why 30s?\\nSecond \\u001b]0;x\\u0007line",
                "createdAt":"2026-12-09T09:00:00Z","editedAt":"2026-12-09T09:30:00Z","revision":2,"read":false}]}
            """;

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
        SessionFile store = new SessionFile(home.resolve("qits"));
        env.put("XDG_CONFIG_HOME", home.toString());
        env.put("QITS_PROJECTS_URL", platform.url());
        env.put("QITS_GITHOST_URL", platform.url());
        env.put("QITS_RELEASE_URL", platform.url());
        store.write(new Session(idp.url(), "qits-cli", FakeIdp.SECRET + "access-0", T0.plus(Duration.ofMinutes(10)),
                idp.issueRefreshToken(), T0.plus(Duration.ofDays(30))));

        platform.answer("GET", "/projects/api/projects", """
                {"entries":[{"project":{"id":"%s","name":"qits platform","slug":"qits","description":"d","dns":null}}]}
                """.formatted(QITS));
        platform.answer("GET", "/githost/api/projects/" + QITS + "/repositories", """
                {"entries":[{"repository":{"id":"%s","name":"qits-ci-service","archetype":"QUARKUS_SERVICE",
                  "component":"qits-ci","projectId":"%s"},"declared":true}],"wrapper":{"repositoryId":"w"}}
                """.formatted(CI, QITS));
        platform.answer("GET", REQUESTS, """
                {"requests":[
                  {"id":"%s","qualifiedId":"qits-ci-service-rr-12","repoId":"%s","state":"PENDING"},
                  {"id":"%s","qualifiedId":"qits-ci-service-rr-11","repoId":"%s","state":"FINALIZED"}]}
                """.formatted(OPEN, CI, DONE, CI));
        platform.answer("GET", "/release/api/projects/" + QITS + "/release-requests/qits-ci-service-rr-12", """
                {"request":{"id":"%s","qualifiedId":"qits-ci-service-rr-12","repoId":"%s","state":"PENDING"}}
                """.formatted(OPEN, CI));
        platform.answer("GET", THREADS, "{\"threads\":[" + THREAD.formatted(T1, "false", "null", C1) + "]}");
        platform.answer("GET", OPENAPI, DOCUMENT);
        platform.answer("POST", THREADS, 201, "{\"thread\":" + THREAD.formatted(T1, "false", "null", C1) + "}");
        platform.answer("POST", THREADS + "/" + T1 + "/comments", 201,
                "{\"comment\":{\"id\":\"c9\",\"author\":\"wohlben\",\"body\":\"ok\",\"revision\":1}}");
        platform.answer("PATCH", THREADS + "/" + T1 + "/comments/" + C1,
                "{\"comment\":{\"id\":\"" + C1 + "\",\"author\":\"wohlben\",\"body\":\"ok\",\"revision\":3}}");
        platform.answer("PUT", THREADS + "/" + T1 + "/resolved",
                "{\"thread\":" + THREAD.formatted(T1, "true", "\"bob\"", C1) + "}");
    }

    @AfterEach
    void stop() {
        platform.close();
        idp.close();
    }

    private Result run(String... args) {
        return runWithInput(InputStream.nullInputStream(), args);
    }

    private Result runWithInput(String stdin, String... args) {
        return runWithInput(new ByteArrayInputStream(stdin.getBytes(StandardCharsets.UTF_8)), args);
    }

    private Result runWithInput(InputStream in, String... args) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        CliContext context = new CliContext(Map.copyOf(env), in,
                new PrintStream(out, true, StandardCharsets.UTF_8),
                new PrintStream(err, true, StandardCharsets.UTF_8), time, time, TokenClient::new, stop -> { });
        CommandLine cli = new CommandLine(new AccessCli(), new CommandLine.IFactory() {
            @Override
            public <K> K create(Class<K> type) throws Exception {
                K made = CommandLine.defaultFactory().create(type);
                if (made instanceof PlatformCommand command) {
                    command.useContext(context);
                }
                return made;
            }
        });
        cli.setOut(new PrintWriter(out, true, StandardCharsets.UTF_8));
        cli.setErr(new PrintWriter(err, true, StandardCharsets.UTF_8));
        int exit = cli.execute(args);
        return new Result(exit, out.toString(StandardCharsets.UTF_8), err.toString(StandardCharsets.UTF_8));
    }

    private boolean anyWrite() {
        synchronized (platform.requests) {
            return platform.requests.stream().anyMatch(r -> !r.method().equals("GET"));
        }
    }

    // --- the listing ---

    @Test
    void theListingTakesTheOneOpenRequestAndPrintsThreadsSafely() {
        Result r = run("release-request", "--project", "qits", "--repository", "qits-ci-service", "comments");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("GET", REQUESTS).getFirst().query()).isNull();
        assertThat(platform.requests("GET", THREADS).getFirst().query()).isEqualTo("includeRead=false");
        assertThat(r.out()).contains("qits-ci-service-rr-12").contains("marked read")
                .contains("Thread " + T1 + "  open  src/App.java:40-44 (outdated)")
                .contains("alice").contains("(edited)")
                .contains("    Why 30s?").contains("    Second line")
                .doesNotContain(String.valueOf(ESC));
        assertThat(platform.requests("GET", THREADS).getFirst().authorization())
                .isEqualTo("Bearer " + FakeIdp.SECRET + "access-0");
    }

    @Test
    void includeReadAndARequestByIdReadEveryStateAndEveryComment() {
        Result r = run("release-request", "--project", "qits", "--repository", "qits-ci-service", "comments",
                "--request", "QITS-CI-SERVICE-RR-12", "--include-read");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("GET", REQUESTS).getFirst().query()).isEqualTo("state=all");
        assertThat(platform.requests("GET", THREADS).getFirst().query()).isEqualTo("includeRead=true");
        assertThat(r.out()).startsWith("Review threads of qits-ci-service-rr-12 (1):");
    }

    @Test
    void withoutARepositoryTheRequestIsFoundThroughTheProject() {
        Result r = run("release-request", "--project", "qits", "comments", "--request", "qits-ci-service-rr-12");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("GET", REQUESTS)).isEmpty();
        assertThat(platform.requests("GET", THREADS)).hasSize(1);
    }

    @Test
    void neitherRepositoryNorRequestIsAUsageError() {
        Result r = run("release-request", "--project", "qits", "comments");

        assertThat(r.exit()).isEqualTo(2);
        assertThat(r.err()).contains("--request");
    }

    @Test
    void anEmptyListingSaysSo() {
        platform.answer("GET", THREADS, "{\"threads\":[]}");

        Result r = run("release-request", "--project", "qits", "--repository", "qits-ci-service", "comments");

        assertThat(r.out()).isEqualTo("No unread comments on qits-ci-service-rr-12.\n");
    }

    @Test
    void jsonIsTheServicesAnswerWithEscapes() throws Exception {
        Result r = run("release-request", "--project", "qits", "--repository", "qits-ci-service", "comments",
                "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).doesNotContain(String.valueOf(ESC));
        assertThat(JSON.readTree(r.out()).path("threads").get(0).path("id").asText()).isEqualTo(T1);
    }

    // --- create ---

    @Test
    void createStartsAnAnchoredThread() throws Exception {
        Result r = runWithInput("{\"body\":\"Why 30s?\"}", "release-request", "--project", "qits",
                "--repository", "qits-ci-service", "comments", "create", "--anchor", "src/App.java:40:44");

        assertThat(r.exit()).as(r.err()).isZero();
        JsonNode sent = JSON.readTree(platform.requests("POST", THREADS).getFirst().body());
        assertThat(sent).isEqualTo(JSON.readTree(
                "{\"body\":\"Why 30s?\",\"anchor\":{\"path\":\"src/App.java\",\"lineStart\":40,\"lineEnd\":44}}"));
        assertThat(r.out()).startsWith("Started thread " + T1 + " on qits-ci-service-rr-12.");
    }

    @Test
    void anAnchorOfOneLineHasNoEnd() throws Exception {
        assertThat(ReleaseRequestCommentsCommand.CreateCommand.anchor("a:b.txt:7"))
                .isEqualTo(JSON.readTree("{\"path\":\"a:b.txt\",\"lineStart\":7}"));
    }

    @Test
    void createWithAThreadReplies() throws Exception {
        Result r = runWithInput("{\"body\":\"ok\"}", "release-request", "--project", "qits",
                "--repository", "qits-ci-service", "comments", "create", "--thread", T1);

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(JSON.readTree(platform.requests("POST", THREADS + "/" + T1 + "/comments").getFirst().body()))
                .isEqualTo(JSON.readTree("{\"body\":\"ok\"}"));
        assertThat(r.out()).contains("comment c9");
    }

    @Test
    void anAnchorWithAThreadOrABrokenAnchorIsAUsageErrorWithNoRequest() {
        Result both = runWithInput("{\"body\":\"ok\"}", "release-request", "--project", "qits", "--repository",
                "qits-ci-service", "comments", "create", "--thread", T1, "--anchor", "a.txt:1");
        Result broken = runWithInput("{\"body\":\"ok\"}", "release-request", "--project", "qits", "--repository",
                "qits-ci-service", "comments", "create", "--anchor", "a.txt:9:3");

        assertThat(both.exit()).isEqualTo(2);
        assertThat(broken.exit()).isEqualTo(2);
        assertThat(anyWrite()).isFalse();
    }

    @Test
    void nothingOnStdinPrintsTheSchemaFromTheReleaseServiceAndSendsNothing() {
        Result start = run("release-request", "comments", "create");
        Result reply = run("release-request", "comments", "create", "--thread", T1);
        Result edit = run("release-request", "comments", "update");

        assertThat(start.exit()).as(start.err()).isZero();
        assertThat(start.out()).contains("Required: body.")
                .contains("POST /release/api/repositories/{repoId}/release-requests/{requestId}/threads, ");
        assertThat(reply.out()).contains("POST " + "/release/api/repositories/{repoId}/release-requests/{requestId}"
                + "/threads/{threadId}/comments, ");
        assertThat(edit.exit()).as(edit.err()).isZero();
        assertThat(edit.out()).contains("PATCH ");
        assertThat(platform.requests("GET", OPENAPI).getFirst().query()).isEqualTo("format=json");
        assertThat(anyWrite()).isFalse();
    }

    // --- update, resolve, unresolve ---

    @Test
    void updateSendsThePayloadToTheComment() throws Exception {
        Result r = runWithInput("{\"body\":\"ok\"}", "release-request", "--project", "qits", "comments",
                "--request", "qits-ci-service-rr-12", "update", "--thread", T1, "--comment", C1);

        assertThat(r.exit()).as(r.err()).isZero();
        FakePlatform.Request sent = platform.requests("PATCH", THREADS + "/" + T1 + "/comments/" + C1).getFirst();
        assertThat(JSON.readTree(sent.body())).isEqualTo(JSON.readTree("{\"body\":\"ok\"}"));
        assertThat(r.out()).isEqualTo("Edited comment " + C1 + " on thread " + T1
                + " of qits-ci-service-rr-12 (revision 3).\n");
    }

    @Test
    void resolveAndUnresolveSendTheFlag() throws Exception {
        Result resolved = run("release-request", "--project", "qits", "--repository", "qits-ci-service", "comments",
                "resolve", "--thread", T1);
        Result reopened = run("release-request", "--project", "qits", "--repository", "qits-ci-service", "comments",
                "unresolve", "--thread", T1);

        assertThat(resolved.exit()).as(resolved.err()).isZero();
        assertThat(reopened.exit()).as(reopened.err()).isZero();
        var sent = platform.requests("PUT", THREADS + "/" + T1 + "/resolved");
        assertThat(JSON.readTree(sent.get(0).body())).isEqualTo(JSON.readTree("{\"resolved\":true}"));
        assertThat(JSON.readTree(sent.get(1).body())).isEqualTo(JSON.readTree("{\"resolved\":false}"));
        assertThat(resolved.out()).startsWith("Resolved thread " + T1 + " of qits-ci-service-rr-12.")
                .contains("resolved by bob");
        assertThat(reopened.out()).startsWith("Reopened thread " + T1);
    }

    @Test
    void aRefusalIsTheServicesWords() {
        platform.answer("PUT", THREADS + "/" + T1 + "/resolved", 403, "{\"message\":\"Only a person may resolve it.\"}");

        Result r = run("release-request", "--project", "qits", "--repository", "qits-ci-service", "comments",
                "resolve", "--thread", T1);

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("403");
    }
}
