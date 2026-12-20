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

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.PrintStream;
import java.io.PrintWriter;
import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import java.time.Duration;
import java.time.Instant;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * {@code qits release-request parity} and {@code qits parity list|ticket|ignore} (qits-3721), as a
 * person types them, in this process, against a fake platform: the project on qits-projects, the
 * repository on the githost, the parity on qits-release.
 */
class ParityCommandsTest {

    private static final Instant T0 = Instant.parse("2026-12-20T10:00:00Z");
    private static final ObjectMapper JSON = new ObjectMapper();
    private static final char ESC = 0x1B;
    private static final String QITS = "8f1c2d3e-0000-4000-8000-000000000001";
    private static final String LANDING = "0a0b0c0d-0000-4000-8000-00000000000a";
    private static final String RR = "11111111-2222-3333-4444-555555555555";
    private static final String REQUESTS = "/release/api/repositories/" + LANDING + "/release-requests";
    private static final String PARITY = "/release/api/projects/" + QITS + "/parity";

    private static final String MEMORY = """
            {"provider":"qits-observability-goservice","operationId":"getMemoryReport","madeBy":"qits-landing-app",
             "lackedBy":"qits-platform-access-monorepo","status":"unmatched","reason":"",
             "pact":"pacts/qits-landing-app_qits-observability-goservice.json",
             "introduction":{"sha":"4539b547c0000000000000000000000000000000","shortSha":"4539b547c",
               "subject":"feat(qits-3830): memory","author":"A Person","date":"2026-12-01T00:00:00Z",
               "tickets":["qits-3830"]}%s}
            """;
    private static final String DAEMONS = """
            {"provider":"qits-artifacts-goservice","operationId":"listDaemonVersions","madeBy":"qits-landing-app",
             "lackedBy":"qits-platform-access-monorepo","status":"ignored","reason":"no command yet",
             "pact":"pacts/qits-landing-app_qits-artifacts-goservice.json"%s}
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
                {"entries":[{"repository":{"id":"%s","name":"qits-landing-app","archetype":"SPA",
                  "component":"qits-landing","projectId":"%s"},"declared":true}],"wrapper":{"repositoryId":"w"}}
                """.formatted(LANDING, QITS));
        platform.answer("GET", REQUESTS, """
                {"requests":[{"id":"%s","qualifiedId":"qits-landing-app-rr-84","state":"PENDING"}]}
                """.formatted(RR));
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

    // --- release-request parity ---

    @Test
    void theRequestsReportShowsWhatTheFoldAddsAndEveryEntry() {
        platform.answer("GET", REQUESTS + "/" + RR + "/reports", """
                {"sha":"9b87508e00000000000000000000000000000000","parity":{"repository":"qits-landing-app",
                 "counterpart":"qits-platform-access-monorepo","counterpartAt":"release 2026.1220.121151",
                 "entries":[%s,%s],"unmatched":1,"ignored":1,
                 "main":{"version":"2026.1220.112310","sha":"c3366a92","unmatched":0},
                 "added":[%s],"closed":[]}}
                """.formatted(MEMORY.formatted(""), DAEMONS.formatted(""), MEMORY.formatted("")));

        Result r = run("release-request", "--project", "qits", "--repository", "qits-landing-app", "parity",
                "--request", "qits-landing-app-rr-84");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("Parity of qits-landing-app (qits-landing-app-rr-84 at 9b87508e0000) with "
                + "qits-platform-access-monorepo at release 2026.1220.121151: 1 unmatched, 1 ignored.");
        assertThat(r.out()).contains("Compared with the release 2026.1220.112310 (0 unmatched): 1 added, 0 closed.");
        List<String> lines = r.out().lines().toList();
        int added = lines.indexOf("Added by this fold:");
        assertThat(lines.get(added + 2)).contains("unmatched", "getMemoryReport", "4539b547c qits-3830", "-");
        assertThat(lines.get(lines.indexOf("Closed by this fold:") + 1)).isEqualTo("  No entries.");
        assertThat(r.out()).contains("no command yet");
        assertThat(lines).anySatisfy(l -> assertThat(l).contains("listDaemonVersions").contains("ignored")
                .contains(" - "));
    }

    @Test
    void aFoldWithNoReportSaysSo() {
        platform.answer("GET", REQUESTS + "/" + RR + "/reports", "{\"sha\":\"9b87508e\",\"parity\":null}");

        Result r = run("release-request", "--project", "qits", "--repository", "qits-landing-app", "parity");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).startsWith("No parity report for qits-landing-app-rr-84 at 9b87508e yet");
    }

    // --- parity list ---

    @Test
    void theListShowsEachAppWithItsActionsAndFilters() {
        platform.answer("GET", PARITY, """
                {"repositories":[{"repoId":"%s","repoName":"qits-landing-app","version":"2026.1220.112310",
                  "sha":"c3366a92","counterpart":"qits-platform-access-monorepo",
                  "counterpartAt":"release 2026.1220.121151","unmatched":1,"ignored":1,"entries":[%s,%s]},
                 {"repoId":"x","repoName":"qits-platform-access-monorepo","version":"2026.1220.121151","sha":"7e",
                  "counterpart":"qits-landing-app","counterpartAt":"release 2026.1220.112310","unmatched":0,
                  "ignored":0,"entries":[]}]}
                """.formatted(LANDING,
                MEMORY.formatted(",\"actions\":{\"add\":{\"kind\":\"add\",\"state\":\"done\",\"ticket\":\"qits-900\","
                        + "\"actor\":\"a\",\"at\":\"2026-12-20T09:00:00Z\"},\"remove\":null,\"ignore\":{\"kind\":"
                        + "\"ignore\",\"state\":\"pending\",\"ticket\":null,\"request\":\"qplam-rr-9\",\"actor\":\"a\","
                        + "\"at\":\"2026-12-20T09:00:00Z\"}}"),
                DAEMONS.formatted(",\"actions\":{\"add\":null,\"remove\":null,\"ignore\":null}")));

        Result all = run("parity", "--project", "qits", "list");

        assertThat(all.exit()).as(all.err()).isZero();
        assertThat(all.out()).contains("qits-landing-app at 2026.1220.112310: 1 unmatched, 1 ignored, compared with "
                + "qits-platform-access-monorepo at release 2026.1220.121151.");
        assertThat(all.out()).contains("add qits-900; ignore qplam-rr-9 (pending)");
        assertThat(all.out()).contains("listDaemonVersions");
        assertThat(all.out()).contains("qits-platform-access-monorepo at 2026.1220.121151: 0 unmatched");

        Result one = run("parity", "--project", "qits", "list", "--repository", "qits-landing-app", "--unmatched");

        assertThat(one.exit()).as(one.err()).isZero();
        assertThat(one.out()).contains("getMemoryReport").doesNotContain("listDaemonVersions")
                .doesNotContain("qits-platform-access-monorepo at 2026");
    }

    @Test
    void theJsonFormIsTheAnswerWithItsControlCharactersEscaped() throws Exception {
        platform.answer("GET", PARITY, "{\"repositories\":[{\"repoName\":\"a\\u001b[31m\",\"entries\":[]}]}");

        Result r = run("parity", "--project", "qits", "list", "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).doesNotContain(String.valueOf(ESC));
        assertThat(JSON.readTree(r.out()).path("repositories").get(0).path("repoName").asText()).startsWith("a");
    }

    // --- parity ticket and ignore ---

    @Test
    void aTicketSendsTheEntryAndKindAndPrintsTheTicket() throws Exception {
        platform.answer("POST", PARITY + "/tickets", 201, """
                {"kind":"add","state":"done","ticket":"qits-901","repoId":null,"branch":null,"commit":null,
                 "requestId":null,"request":null,"reason":null,"actor":"a-person","at":"2026-12-20T10:00:00Z"}
                """);

        Result r = run("parity", "--project", "qits", "ticket", "--kind", "ADD", "--provider",
                "qits-observability-goservice", "--operation", "getMemoryReport", "--made-by", "qits-landing-app");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).startsWith("add ticket qits-901 for qits-observability-goservice getMemoryReport "
                + "(made by qits-landing-app) (done).");
        JsonNode sent = JSON.readTree(platform.requests("POST", PARITY + "/tickets").getFirst().body());
        assertThat(sent).isEqualTo(JSON.readTree("""
                {"provider":"qits-observability-goservice","operationId":"getMemoryReport",
                 "madeBy":"qits-landing-app","kind":"add"}"""));
    }

    @Test
    void aKindOtherThanAddOrRemoveIsRefusedBeforeAnythingIsSent() {
        Result r = run("parity", "--project", "qits", "ticket", "--kind", "ignore", "--provider", "p",
                "--operation", "o", "--made-by", "m");

        assertThat(r.exit()).isEqualTo(2);
        assertThat(r.err()).contains("--kind is add or remove");
        assertThat(platform.requests("POST", PARITY + "/tickets")).isEmpty();
    }

    @Test
    void anIgnoreSendsTheReasonAndPrintsTheCommitAndRequest() throws Exception {
        platform.answer("POST", PARITY + "/ignores", 201, """
                {"kind":"ignore","state":"done","ticket":null,"repoId":"r",
                 "branch":"maintenance/automations/parity-ignore/qits-observability-goservice/getMemoryReport",
                 "commit":"0123456789abcdef0123456789abcdef01234567","requestId":"q","request":"qplam-rr-80",
                 "reason":"the CLI shows no memory report yet","actor":"a-person","at":"2026-12-20T10:00:00Z"}
                """);

        Result r = run("parity", "--project", "qits", "ignore", "--provider", "qits-observability-goservice",
                "--operation", "getMemoryReport", "--made-by", "qits-landing-app", "--reason",
                "the CLI shows no memory report yet");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("commit 0123456789ab on maintenance/automations/parity-ignore/"
                + "qits-observability-goservice/getMemoryReport, release request qplam-rr-80.");
        assertThat(JSON.readTree(platform.requests("POST", PARITY + "/ignores").getFirst().body()).path("reason")
                .asText()).isEqualTo("the CLI shows no memory report yet");
    }

    @Test
    void anIgnoreByAnyoneButAnAdminShowsThe403AndWhatToDoInstead() {
        platform.answer("POST", PARITY + "/ignores", 403, "");

        Result r = run("parity", "--project", "qits", "ignore", "--provider", "qits-observability-goservice",
                "--operation", "getMemoryReport", "--made-by", "qits-landing-app", "--reason", "why");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("HTTP 403").contains(ParityCommand.IgnoreCommand.ADMIN_ONLY);
    }

    @Test
    void anEntryAlreadyIgnoredShowsTheServicesMessage() {
        platform.answer("POST", PARITY + "/ignores", 409,
                "{\"message\":\"qits-platform-access-monorepo already excludes it\"}");

        Result r = run("parity", "--project", "qits", "ignore", "--provider", "p", "--operation", "o",
                "--made-by", "m", "--reason", "why");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("HTTP 409").contains("already excludes it");
    }
}
