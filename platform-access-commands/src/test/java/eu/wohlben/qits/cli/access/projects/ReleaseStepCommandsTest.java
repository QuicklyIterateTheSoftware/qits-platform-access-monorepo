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
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.stream.IntStream;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * {@code qits release-request steps|step|cancel-step|rerun-step} (qits-3953), and the queue the
 * release request lists show, as a person types them, in this process, against a fake platform: the
 * project on qits-projects, the repository on the githost, the steps on qits-release.
 */
class ReleaseStepCommandsTest {

    private static final Instant T0 = Instant.parse("2026-12-15T10:00:00Z");
    private static final ObjectMapper JSON = new ObjectMapper();
    private static final char ESC = 0x1B;
    private static final String QITS = "8f1c2d3e-0000-4000-8000-000000000001";
    private static final String CI = "0a0b0c0d-0000-4000-8000-00000000000a";
    private static final String RR = "11111111-2222-3333-4444-555555555555";
    private static final String STEPS = "/release/api/projects/" + QITS + "/steps";
    private static final String STEP_BASE = "/release/api/repositories/" + CI + "/release-requests/" + RR + "/steps/";

    /** One step row; the values that differ between the rows are the arguments. */
    private static String step(long id, String group, Integer position, String reason, String state, Integer exit,
                               String failure, boolean ended) {
        return """
                {"id":%d,"requestId":"%s","requestQualifiedId":"qits-ci-service-rr-12","requestState":"PENDING",
                 "projectId":"%s","repoId":"%s","repository":"qits-ci-service","worktreeId":7,"worktreeKind":"FOLD",
                 "worktree":"release/qits-ci-service-rr-12","generation":3,"position":2,"phase":"QA",
                 "step":"build-%d","owner":"qits-release","sha":"abc123","state":"%s","attempt":%d,
                 "queue":{"group":"%s","position":%s,"reason":%s,"predictedStartAt":null,
                          "predictedFinishAt":%s},
                 "targetId":"t-1","targetName":"workstation","memoryMb":4000,"memoryHeldMb":%d,
                 "exitCode":%s,"oomKilled":false,"failure":%s,"detail":null,
                 "queuedAt":"2026-12-15T09:00:00Z","startedAt":%s,"finishedAt":%s,
                 "durationSeconds":%s,"expectedSeconds":180,
                 "logPath":"%s%d/log"}
                """.formatted(id, RR, QITS, CI, id, state, "FAILED".equals(state) ? 2 : 1, group,
                position == null ? "null" : position.toString(), reason == null ? "null" : "\"" + reason + "\"",
                ended ? "null" : "\"2026-12-15T10:05:00Z\"", "RUNNING".equals(group) ? 4000 : 0,
                exit == null ? "null" : exit.toString(), failure == null ? "null" : "\"" + failure + "\"",
                "RUNNING".equals(group) || ended ? "\"2026-12-15T09:58:00Z\"" : "null",
                ended ? "\"2026-12-15T09:59:00Z\"" : "null",
                "RUNNING".equals(group) ? "120" : ended ? "60" : "null", STEP_BASE, id);
    }

    private static final String RUNNING_STEP = step(104, "RUNNING", null, null, "RUNNING", null, null, false);
    private static final String FAILED_STEP = step(99, "FINISHED", null, null, "FAILED", 137, "MEMORY", true);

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
        platform.answer("GET", STEPS + "/104", "{\"step\":" + RUNNING_STEP + "}");
        platform.answer("GET", STEPS + "/99", "{\"step\":" + FAILED_STEP + "}");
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

    private List<FakePlatform.Request> sent(String method, String path) {
        return platform.requests(method, path);
    }

    private static FakePlatform.Answer ok(String body) {
        return new FakePlatform.Answer(200, body, Map.of());
    }

    private static String page(String text, boolean truncated, String next, String source) throws Exception {
        return JSON.createObjectNode().put("stepRunId", 104).put("text", text).put("truncated", truncated)
                .put("next", next).put("source", source).toString();
    }

    // --- steps ---

    @Test
    void theStepsKeepTheOrderTheServiceAnswered() {
        // The service's order: running, next by position, waiting, finished newest first. The ids are
        // in no order of their own, so a sort by id, state or time here would show.
        platform.answer("GET", STEPS, """
                {"steps":[%s,%s,%s,%s,%s],"counts":{"running":1,"next":2,"waiting":1,"finished":1}}
                """.formatted(
                step(300, "RUNNING", null, null, "RUNNING", null, null, false),
                step(12, "NEXT", 1, "target workstation has 4000 of 10000 MB free", "QUEUED", null, null, false),
                step(500, "NEXT", 2, "behind step 12 on workstation", "QUEUED", null, null, false),
                step(7, "WAITING", null, "its step build-6 runs first", "QUEUED", null, null, false),
                step(99, "FINISHED", null, null, "FAILED", 137, "MEMORY", true)));

        Result r = run("release-request", "--project", "qits", "steps");

        assertThat(r.exit()).as(r.err()).isZero();
        List<String> lines = r.out().lines().toList();
        assertThat(lines.getFirst()).startsWith("QUEUE").contains("ID", "REQUEST", "REPOSITORY", "STEP", "STATE",
                "EXIT", "TARGET", "MEMORY MB", "SINCE", "TOOK", "ENDS", "REASON");
        assertThat(lines.subList(1, 6)).satisfiesExactly(
                l -> assertThat(l).startsWith("RUNNING").contains(" 300 ", "QA/build-300", "workstation",
                        "4000/4000", "2m00s so far / ~3m00s", "~"),
                l -> assertThat(l).startsWith("NEXT #1").contains(" 12 ", "target workstation has 4000 of 10000 MB free"),
                l -> assertThat(l).startsWith("NEXT #2").contains(" 500 ", "behind step 12"),
                l -> assertThat(l).startsWith("WAITING").contains(" 7 ", "its step build-6 runs first"),
                l -> assertThat(l).startsWith("FINISHED").contains(" 99 ", "FAILED #2", " 137 ", "MEMORY",
                        "1m00s / ~3m00s"));
        assertThat(lines.getLast()).isEqualTo("1 running, 2 next, 1 waiting, 1 finished shown.");
        FakePlatform.Request asked = sent("GET", STEPS).getFirst();
        assertThat(asked.query()).as("no filter, no query").isNull();
    }

    /** qits-4253: JOB comes last, after the 13 columns a script may split on, which keep their names and order. */
    @Test
    void theJobIsTheLastColumnAndASkippedStepSaysWhy() {
        String done = step(99, "FINISHED", null, null, "SUCCEEDED", 0, null, true);
        String automation = done.replace("\"worktreeKind\":\"FOLD\"", "\"worktreeKind\":\"AUTOMATION\"")
                .replace("release/qits-ci-service-rr-12", "pacts-go");
        platform.answer("GET", STEPS, """
                {"steps":[%s,%s,%s,%s,%s],"counts":{"running":0,"next":0,"waiting":0,"finished":5}}
                """.formatted(done, inJob(done, 42474, "CONTAINER"), inJob(automation, 42480, "PREPARER"),
                inJob(done, 42548, "PREPARER").replace("\"worktreeKind\":\"FOLD\"", "\"worktreeKind\":\"RELEASE\"")
                        .replace("SUCCEEDED", "SKIPPED")
                        .replace("\"detail\":null", "\"detail\":\"Kept: prepared at fold 4ddd in job 42474\""),
                inJob(done, 42547, "PREPARER").replace("\"worktreeKind\":\"FOLD\"",
                        "\"worktreeKind\":\"RELEASE_COMMIT\"")));

        Result r = run("release-request", "--project", "qits", "steps");

        assertThat(r.exit()).as(r.err()).isZero();
        List<String> lines = r.out().lines().toList();
        assertThat(lines.getFirst().split(" {2,}")).containsExactly("QUEUE", "ID", "REQUEST", "REPOSITORY", "STEP",
                "STATE", "EXIT", "TARGET", "MEMORY MB", "SINCE", "TOOK", "ENDS", "REASON", "JOB");
        assertThat(lines.subList(1, 6)).extracting(l -> l.split(" {2,}")).satisfiesExactly(
                c -> assertThat(c).hasSize(14).endsWith("-", "-"),
                c -> assertThat(c).hasSize(14).endsWith("-", "42474 fold in container"),
                c -> assertThat(c).hasSize(14).endsWith("-", "42480 pacts-go in preparer"),
                c -> assertThat(c).hasSize(14).endsWith("Kept: prepared at fold 4ddd in job 42474",
                        "42548 release in preparer"),
                c -> assertThat(c).hasSize(14).endsWith("-", "42547 release commit in preparer"));
    }

    private static String inJob(String step, long job, String place) {
        return step.replace("\"worktreeId\":7,", "\"worktreeId\":7,\"jobId\":%d,\"place\":\"%s\",".formatted(job, place));
    }

    @Test
    void aStoppedStepIsShownAndCountedApart() {
        // qits-3973: the waiting steps of a REJECTED request are STOPPED, counted apart from WAITING.
        platform.answer("GET", STEPS, """
                {"steps":[%s,%s],"counts":{"running":0,"next":0,"waiting":1,"stopped":1,"finished":0}}
                """.formatted(
                step(7, "WAITING", null, "its step build-6 runs first", "QUEUED", null, null, false),
                step(8, "STOPPED", null, "The request is REJECTED: an automation failed", "QUEUED", null, null, false)));

        Result r = run("release-request", "--project", "qits", "steps", "--state", "waiting,stopped");

        assertThat(r.exit()).as(r.err()).isZero();
        List<String> lines = r.out().lines().toList();
        assertThat(lines.subList(1, 3)).satisfiesExactly(
                l -> assertThat(l).startsWith("WAITING").contains(" 7 "),
                l -> assertThat(l).startsWith("STOPPED").contains(" 8 ", "The request is REJECTED: an automation failed"));
        assertThat(lines.getLast()).isEqualTo("0 running, 0 next, 1 waiting, 1 stopped, 0 finished shown.");
        assertThat(sent("GET", STEPS).getFirst().query()).isEqualTo("state=WAITING%2CSTOPPED");
    }

    @Test
    void theFiltersGoToTheService() {
        platform.answer("GET", STEPS, "{\"steps\":[],\"counts\":{\"running\":0,\"next\":0,\"waiting\":0,\"finished\":0}}");

        Result r = run("release-request", "--project", "qits", "--repository", "qits-ci-service", "steps",
                "--state", "next, waiting", "--request", "qits-ci-service-rr-12", "--limit", "5");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).isEqualTo("No steps of project qits match." + System.lineSeparator());
        assertThat(sent("GET", STEPS).getFirst().query())
                .isEqualTo("state=NEXT%2CWAITING&repository=qits-ci-service&request=qits-ci-service-rr-12&limit=5");
        assertThat(sent("GET", "/githost/api/projects/" + QITS + "/repositories"))
                .as("the service finds the repository by its name").isEmpty();
    }

    @Test
    void theStepsAsJsonAreTheAnswerWithControlCharactersEscaped() throws Exception {
        platform.answer("GET", STEPS, """
                {"steps":[%s,%s],"counts":{"running":1,"next":0,"waiting":0,"finished":1}}
                """.formatted(RUNNING_STEP, FAILED_STEP.replace("\"detail\":null", "\"detail\":\"bad\\u001b[2J\"")));

        Result r = run("release-request", "--project", "qits", "steps", "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).doesNotContain(String.valueOf(ESC));
        JsonNode printed = JSON.readTree(r.out());
        assertThat(printed.path("steps")).extracting(s -> s.path("id").asLong()).containsExactly(104L, 99L);
        assertThat(printed.path("steps").get(1).path("detail").asText()).isEqualTo("bad" + ESC + "[2J");
    }

    @Test
    void aLimitOutsideTheRangeIsRefusedHereAndAnUnknownStateThere() {
        assertThat(run("release-request", "--project", "qits", "steps", "--limit", "0").exit()).isEqualTo(2);
        assertThat(run("release-request", "--project", "qits", "steps", "--limit", "501").exit()).isEqualTo(2);
        assertThat(sent("GET", STEPS)).isEmpty();

        platform.answer("GET", STEPS, 400, "{\"message\":\"unknown state BOGUS\"}");
        Result r = run("release-request", "--project", "qits", "steps", "--state", "bogus");
        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("does not know that --state or --limit (HTTP 400)");
    }

    // --- preparers (qits-4253) ---

    private static final String PREPARERS = "/release/api/preparers";

    private static String preparer(String name, String detail, int held, String commands, String last) {
        return """
                {"targetId":"28272007-0418-45c1-97f3-6505a89c6502","targetName":%s,"leaseId":"l","state":"RUNNING",
                 "detail":%s,"memoryHeldMb":%d,"memoryAskedMb":%d,"memoryLimitMb":%s,"startedAt":null,
                 "commands":[%s],"lastCommand":%s}
                """.formatted(quoted(name), quoted(detail), held, held, name == null ? "null" : "128", commands, last);
    }

    private static String command(String state, String detail, String started, String finished) {
        return """
                {"stepId":9,"requestQualifiedId":"qdegs-rr-30","projectId":"%s","repository":"r","phase":"checkout",
                 "step":"checkout","state":"%s","detail":%s,"startedAt":%s,"finishedAt":%s,"memoryMb":320}
                """.formatted(QITS, state, quoted(detail), quoted(started), quoted(finished));
    }

    private static String quoted(String value) {
        return value == null ? "null" : "\"" + value + "\"";
    }

    @Test
    void thePreparersAreARowEach() {
        String last = command("SUCCEEDED", null, "2026-12-15T09:00:00Z", "2026-12-15T09:00:01Z");
        String running = command("RUNNING", null, "2026-12-15T09:59:48Z", null);
        String waiting = command("WAITING", "Waiting: 320 MB", null, null);
        platform.answer("GET", PREPARERS, "{\"preparers\":[" + String.join(",",
                preparer("idle", null, 0, "", last),
                preparer("failed", null, 0, "", last.replace("SUCCEEDED", "FAILED")),
                preparer("fresh", null, 0, "", "null"),
                preparer("busy", "waits to grow", 320, waiting + "," + running, last),
                preparer("waits", null, 0, waiting, last),
                preparer("pushing", null, 1000, "", last),
                preparer(null, "the target it is pinned to is gone", 0, "", "null")) + "]}");

        Result r = run("release-request", "preparers");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out().lines()).extracting(l -> List.of(l.split(" {2,}"))).containsExactly(
                List.of("TARGET", "STATE", "MEMORY MB", "LIMIT MB", "RUNNING", "WAITING", "NOW / LAST"),
                List.of("idle", "RUNNING", "0/0", "128", "0", "0", "last: qdegs-rr-30 checkout/checkout, 1s"),
                List.of("failed", "RUNNING", "0/0", "128", "0", "0", "last: qdegs-rr-30 checkout/checkout, 1s, FAILED"),
                List.of("fresh", "RUNNING", "0/0", "128", "0", "0", "-"),
                List.of("busy", "RUNNING", "320/320", "128", "1", "1", "now: qdegs-rr-30 checkout/checkout, 12s"),
                List.of("waits", "RUNNING", "0/0", "128", "0", "1",
                        "waiting: qdegs-rr-30 checkout/checkout: Waiting: 320 MB"),
                List.of("pushing", "RUNNING", "1000/1000", "128", "0", "0",
                        "busy: holds 1000 MB for work not listed here, such as an image push"),
                List.of("28272007", "RUNNING", "0/0", "-", "0", "0", "the target it is pinned to is gone"));
    }

    @Test
    void thePreparersAsJsonAreTheAnswer() throws Exception {
        String answer = "{\"preparers\":[" + preparer(null, "gone", 0, "", "null") + "],\"later\":1}";
        platform.answer("GET", PREPARERS, answer);

        Result r = run("release-request", "preparers", "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(JSON.readTree(r.out())).isEqualTo(JSON.readTree(answer));
    }

    @Test
    void preparersThatCannotBeReadAreAFailureNotAnEmptyList() {
        platform.answer("GET", PREPARERS, 503,
                "{\"error\":\"PREPARERS_UNAVAILABLE\",\"message\":\"qits-system cannot be read\"}");

        Result r = run("release-request", "preparers");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.out()).isEmpty();
        assertThat(r.err()).contains("cannot read the preparers now", "HTTP 503", "qits-system cannot be read");
    }

    // --- step ---

    @Test
    void aStepShowsEveryField() {
        platform.answer("GET", STEPS + "/104", "{\"step\":" + inJob(RUNNING_STEP, 42474, "CONTAINER") + "}");
        Result r = run("release-request", "--project", "qits", "step", "104");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).startsWith("Step 104  QA/build-104")
                .contains("queue", "RUNNING")
                .contains("qits-ci-service-rr-12 PENDING (" + RR + ")")
                .contains("FOLD release/qits-ci-service-rr-12 (move 3)")
                .containsPattern("job +42474 fold in container")
                .contains("workstation (t-1)")
                .contains("4000/4000 (held/asked)")
                .contains("2m00s so far / ~3m00s")
                .contains(STEP_BASE + "104/log");
        assertThat(sent("GET", STEP_BASE + "104/log")).as("a running step's log only with --logs").isEmpty();
    }

    @Test
    void aFailedStepShowsTheLastLinesOfItsLog() throws Exception {
        String log = IntStream.rangeClosed(1, 30).mapToObj(i -> "2026-12-15T09:58:%02dZ line %d".formatted(i, i))
                .reduce("", (a, b) -> a + b + "\n");
        // Blank lines at the end are not counted.
        platform.answer("GET", STEP_BASE + "99/log", page(log + "Killed\u001b[31m\n\n\n", false, "", "STORED"));

        Result r = run("release-request", "--project", "qits", "step", "99");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("FAILED #2", "137", "MEMORY", "1m00s / ~3m00s")
                .contains("--- its last 20 lines ---")
                .doesNotContain("line 11" + System.lineSeparator())
                .contains("line 12", "line 30", "Killed")
                .doesNotContain(String.valueOf(ESC))
                .contains("All of it: qits release-request --project qits step 99 --logs");
    }

    @Test
    void logsReadEveryPage() throws Exception {
        String first = page("2026-12-15T09:58:01Z one\n2026-12-15T09:58:02Z t\u001b]0;x\u0007wo\n", true,
                "2026-12-15T09:58:02Z", "LEASE");
        String second = page("2026-12-15T09:58:03Z three\n", false, "2026-12-15T09:58:03Z", "LEASE");
        platform.route("GET", STEP_BASE + "104/log", request -> ok(request.query() == null ? first : second));

        Result r = run("release-request", "--project", "qits", "step", "104", "--logs");

        assertThat(r.exit()).as(r.err()).isZero();
        String nl = System.lineSeparator();
        assertThat(r.out()).contains("--- log of step 104 ---" + nl + "2026-12-15T09:58:01Z one" + nl
                + "2026-12-15T09:58:02Z two" + nl + "2026-12-15T09:58:03Z three" + nl);
        assertThat(sent("GET", STEP_BASE + "104/log")).extracting(FakePlatform.Request::query)
                .containsExactly(null, "after=2026-12-15T09%3A58%3A02Z");
    }

    /**
     * qits-3990: a command's log pages by byte offset (qpros-rr-25's step 77913 answered next
     * "262078"); the CLI passes each next back as it is, to the page that names none, the log's last
     * line, and so does -o json, which the MCP tool prints.
     */
    @Test
    void logsFollowAByteOffsetCursorToTheLastLine() throws Exception {
        Map<String, String> pages = Map.of(
                "", page("[INFO] Scanning for projects...\n", true, "262078", "LEASE"),
                "after=262078", page("WARN pact\n", true, "524156", "LEASE"),
                "after=524156", page("[ERROR] Tests run: 9, Failures: 1\n[INFO] BUILD FAILURE\n", false, "", "LEASE"));
        platform.route("GET", STEP_BASE + "104/log",
                request -> ok(pages.get(request.query() == null ? "" : request.query())));

        Result r = run("release-request", "--project", "qits", "step", "104", "--logs");

        assertThat(r.exit()).as(r.err()).isZero();
        String nl = System.lineSeparator();
        assertThat(r.out()).contains("--- log of step 104 ---" + nl + "[INFO] Scanning for projects..." + nl
                + "WARN pact" + nl + "[ERROR] Tests run: 9, Failures: 1" + nl + "[INFO] BUILD FAILURE" + nl);
        assertThat(r.out()).doesNotContain("stopped after");
        assertThat(sent("GET", STEP_BASE + "104/log")).extracting(FakePlatform.Request::query)
                .containsExactly(null, "after=262078", "after=524156");

        Result json = run("release-request", "--project", "qits", "step", "104", "--logs", "-o", "json");

        assertThat(json.exit()).as(json.err()).isZero();
        assertThat(JSON.readTree(json.out()).path("log").path("text").asText()).isEqualTo(
                "[INFO] Scanning for projects...\nWARN pact\n[ERROR] Tests run: 9, Failures: 1\n[INFO] BUILD FAILURE\n");
    }

    @Test
    void logsSayWhenThereIsNothingToShow() throws Exception {
        platform.answer("GET", STEP_BASE + "104/log", page("", false, "", "LEASE"));

        Result r = run("release-request", "--project", "qits", "step", "104", "--logs");

        assertThat(r.exit()).isZero();
        assertThat(r.out()).contains("(no output yet)");
    }

    @Test
    void logsAsJsonCarryTheWholeText() throws Exception {
        platform.answer("GET", STEP_BASE + "99/log", page("2026-12-15T09:58:01Z Killed\n", false, "", "STORED"));

        Result r = run("release-request", "--project", "qits", "step", "99", "--logs", "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        JsonNode printed = JSON.readTree(r.out());
        assertThat(printed.path("step").path("id").asLong()).isEqualTo(99);
        assertThat(printed.path("log").path("text").asText()).isEqualTo("2026-12-15T09:58:01Z Killed\n");
        assertThat(printed.path("log").path("source").asText()).isEqualTo("STORED");
    }

    @Test
    void aStepIdIsANumberAndAnotherProjectsStepIsNotFound() {
        Result word = run("release-request", "--project", "qits", "step", "abc");
        assertThat(word.exit()).isEqualTo(2);
        assertThat(word.err()).contains("A step id is a whole number");

        platform.answer("GET", STEPS + "/5", 404, "{\"message\":\"no such step\"}");
        Result missing = run("release-request", "--project", "qits", "step", "5");
        assertThat(missing.exit()).isEqualTo(1);
        assertThat(missing.err()).contains("Project qits has no step 5 (HTTP 404)")
                .contains("qits release-request --project qits steps");
    }

    @Test
    void followPrintsTheLogUntilTheStepEndsWithNoLineTwice() throws Exception {
        // The state is read before each round of log pages: RUNNING, RUNNING, then ended. The log
        // pages: two lines from the lease, one more, then the container is gone and the stored tail
        // holds all three and a last line: only that last line is new.
        AtomicInteger stateReads = new AtomicInteger();
        String ended = step(104, "FINISHED", null, null, "SUCCEEDED", 0, null, true);
        platform.route("GET", STEPS + "/104", request -> ok("{\"step\":"
                + (stateReads.incrementAndGet() < 3 ? RUNNING_STEP : ended) + "}"));
        List<String> pages = List.of(
                page("2026-12-15T09:58:01Z one\n2026-12-15T09:58:02Z two\n", false, "2026-12-15T09:58:02Z", "LEASE"),
                page("2026-12-15T09:58:03Z three\n", false, "2026-12-15T09:58:03Z", "LEASE"),
                page("2026-12-15T09:58:01Z one\n2026-12-15T09:58:02Z two\n2026-12-15T09:58:03Z three\n"
                        + "2026-12-15T09:58:04Z four\n", false, "", "STORED"));
        AtomicInteger logReads = new AtomicInteger();
        platform.route("GET", STEP_BASE + "104/log", request -> ok(pages.get(Math.min(logReads.getAndIncrement(), 2))));

        Result r = run("release-request", "--project", "qits", "step", "104", "--follow");

        assertThat(r.exit()).as(r.err()).isZero();
        List<String> log = r.out().lines().dropWhile(l -> !l.startsWith("--- following")).toList();
        assertThat(log).containsExactly(
                "--- following the log of step 104; Ctrl-C stops ---",
                "2026-12-15T09:58:01Z one",
                "2026-12-15T09:58:02Z two",
                "2026-12-15T09:58:03Z three",
                "--- the container is gone; the rest of the log, as kept when the step ended ---",
                "2026-12-15T09:58:04Z four",
                "--- step 104 ended: SUCCEEDED, exit 0, took 1m00s / ~3m00s ---");
        assertThat(sent("GET", STEP_BASE + "104/log")).extracting(FakePlatform.Request::query)
                .containsExactly(null, "after=2026-12-15T09%3A58%3A02Z", "after=2026-12-15T09%3A58%3A03Z");
        assertThat(time.instant()).as("it waited between the rounds").isEqualTo(T0.plusSeconds(4));
    }

    /**
     * qits-4003: a command's log pages by byte offset and its lines carry no timestamps. Once the
     * container is gone the service answers the lease's cursor with the stored tail, the END of the
     * log: it is printed once, under a line that says so, from after the last lines already printed.
     */
    @Test
    void followPrintsTheStoredTailOfACommandsLogFromAfterTheLinesPrinted() throws Exception {
        AtomicInteger stateReads = new AtomicInteger();
        String failed = step(104, "FINISHED", null, null, "FAILED", 1, "STEP_FAILED", true);
        platform.route("GET", STEPS + "/104", request -> ok("{\"step\":"
                + (stateReads.incrementAndGet() < 4 ? RUNNING_STEP : failed) + "}"));
        String stored = page("[INFO] Scanning for projects...\nWARN pact\n[ERROR] Tests run: 9, Failures: 1\n"
                + "[INFO] BUILD FAILURE\n", false, "", "STORED");
        List<String> pages = List.of(
                page("[INFO] Scanning for projects...\nWARN pact\n", false, "262078", "LEASE"),
                stored, stored);
        AtomicInteger logReads = new AtomicInteger();
        platform.route("GET", STEP_BASE + "104/log", request -> ok(pages.get(Math.min(logReads.getAndIncrement(), 2))));

        Result r = run("release-request", "--project", "qits", "step", "104", "--follow");

        assertThat(r.exit()).as(r.err()).isZero();
        List<String> log = r.out().lines().dropWhile(l -> !l.startsWith("--- following")).toList();
        assertThat(log).containsExactly(
                "--- following the log of step 104; Ctrl-C stops ---",
                "[INFO] Scanning for projects...",
                "WARN pact",
                "--- the container is gone; the rest of the log, as kept when the step ended ---",
                "[ERROR] Tests run: 9, Failures: 1",
                "[INFO] BUILD FAILURE",
                "--- step 104 ended: FAILED #2, exit 1, took 1m00s / ~3m00s ---");
        assertThat(sent("GET", STEP_BASE + "104/log")).extracting(FakePlatform.Request::query)
                .containsExactly(null, "after=262078", "after=262078", "after=262078");
    }

    /**
     * qits-4003: a stored tail that does not hold the last lines printed (more was written between
     * the last page read and the end) is printed whole, saying it may repeat lines.
     */
    @Test
    void followPrintsAStoredTailWithNoOverlapWholeAndSaysSo() throws Exception {
        AtomicInteger stateReads = new AtomicInteger();
        String failed = step(104, "FINISHED", null, null, "FAILED", 1, "STEP_FAILED", true);
        platform.route("GET", STEPS + "/104", request -> ok("{\"step\":"
                + (stateReads.incrementAndGet() < 2 ? RUNNING_STEP : failed) + "}"));
        List<String> pages = List.of(
                page("compiling\n", false, "10", "LEASE"),
                page("[ERROR] Tests run: 9, Failures: 1\n[INFO] BUILD FAILURE\n", false, "", "STORED"));
        AtomicInteger logReads = new AtomicInteger();
        platform.route("GET", STEP_BASE + "104/log", request -> ok(pages.get(Math.min(logReads.getAndIncrement(), 1))));

        Result r = run("release-request", "--project", "qits", "step", "104", "--follow");

        assertThat(r.exit()).as(r.err()).isZero();
        List<String> log = r.out().lines().dropWhile(l -> !l.startsWith("--- following")).toList();
        assertThat(log).containsExactly(
                "--- following the log of step 104; Ctrl-C stops ---",
                "compiling",
                "--- the container is gone; the log, as kept when the step ended (it may repeat "
                        + "lines above) ---",
                "[ERROR] Tests run: 9, Failures: 1",
                "[INFO] BUILD FAILURE",
                "--- step 104 ended: FAILED #2, exit 1, took 1m00s / ~3m00s ---");
    }

    /**
     * qits-4038: every ended step keeps its whole log, from its start, paged by stored cursors. It is
     * read to its last page and printed from after as many lines as were printed, though the last
     * lines printed come earlier in it too.
     */
    @Test
    void followReadsTheWholeStoredLogAndPicksUpAfterTheLinesPrinted() throws Exception {
        AtomicInteger stateReads = new AtomicInteger();
        String cancelled = step(104, "FINISHED", null, null, "FAILED", null, "CANCELLED", true);
        platform.route("GET", STEPS + "/104", request -> ok("{\"step\":"
                + (stateReads.incrementAndGet() < 2 ? RUNNING_STEP : cancelled) + "}"));
        String ticks = "tick\n".repeat(25);
        Map<String, String> pages = Map.of(
                "", page(ticks, false, "125", "LEASE"),
                "after=125", page(ticks, true, "stored:125", "STORED"),
                "after=stored%3A125", page("tick\ntick\ntick\ntick\ntick\ncancelled\n", false, "", "STORED"));
        platform.route("GET", STEP_BASE + "104/log",
                request -> ok(pages.get(request.query() == null ? "" : request.query())));

        Result r = run("release-request", "--project", "qits", "step", "104", "--follow");

        assertThat(r.exit()).as(r.err()).isZero();
        List<String> log = r.out().lines().dropWhile(l -> !l.startsWith("--- following")).toList();
        assertThat(log).hasSize(1 + 25 + 1 + 6 + 1);
        assertThat(log.subList(26, 33)).containsExactly(
                "--- the container is gone; the rest of the log, as kept when the step ended ---",
                "tick", "tick", "tick", "tick", "tick", "cancelled");
        assertThat(sent("GET", STEP_BASE + "104/log")).extracting(FakePlatform.Request::query)
                .containsExactly(null, "after=125", "after=stored%3A125");
    }

    @Test
    void followOnAnEndedStepPrintsTheStoredTailAndStops() throws Exception {
        platform.answer("GET", STEP_BASE + "99/log", page("2026-12-15T09:58:01Z Killed\n", false, "", "STORED"));

        Result r = run("release-request", "--project", "qits", "step", "99", "--follow");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("2026-12-15T09:58:01Z Killed")
                .contains("--- step 99 ended: FAILED #2, exit 137, took 1m00s / ~3m00s ---");
        assertThat(time.instant()).isEqualTo(T0);
    }

    @Test
    void followSaysWhenAWaitingStepStarts() throws Exception {
        String waiting = step(104, "NEXT", 1, "target busy", "QUEUED", null, null, false);
        String ended = step(104, "FINISHED", null, null, "SUCCEEDED", 0, null, true);
        List<String> answers = List.of(waiting, RUNNING_STEP, ended);
        AtomicInteger reads = new AtomicInteger();
        platform.route("GET", STEPS + "/104", request -> ok("{\"step\":"
                + answers.get(Math.min(reads.getAndIncrement(), 2)) + "}"));
        platform.answer("GET", STEP_BASE + "104/log", page("", false, "", "LEASE"));

        Result r = run("release-request", "--project", "qits", "step", "104", "--follow");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("--- step 104 is RUNNING on workstation ---")
                .contains("--- step 104 ended: SUCCEEDED, exit 0");
    }

    @Test
    void followTakesNoJsonAndTheMcpServiceRefusesIt() {
        Result json = run("release-request", "--project", "qits", "step", "104", "--follow", "-o", "json");
        assertThat(json.exit()).isEqualTo(2);
        assertThat(json.err()).contains("--follow prints log lines");

        String previous = System.getProperty(CliContext.MCP_SERVICE);
        System.setProperty(CliContext.MCP_SERVICE, "true");
        try {
            Result refused = run("release-request", "--project", "qits", "step", "104", "--follow");
            assertThat(refused.exit()).isEqualTo(2);
            assertThat(refused.err()).contains("a tool call cannot stream");
        } finally {
            if (previous == null) {
                System.clearProperty(CliContext.MCP_SERVICE);
            } else {
                System.setProperty(CliContext.MCP_SERVICE, previous);
            }
        }
        assertThat(sent("GET", STEPS + "/104")).as("nothing was read").isEmpty();
    }

    // --- cancel-step and rerun-step ---

    @Test
    void cancelStepPostsTheReasonUnderTheStepsRequest() throws Exception {
        String cancelled = step(104, "FINISHED", null, null, "FAILED", null, "CANCELLED", true)
                .replace("\"detail\":null", "\"detail\":\"cancelled by wohlben: superseded\"");
        platform.answer("POST", STEP_BASE + "104/cancel", "{\"step\":" + cancelled + "}");

        Result r = run("release-request", "--project", "qits", "cancel-step", "104", "--reason", " superseded ");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).startsWith("Step 104 is cancelled.").contains("CANCELLED", "cancelled by wohlben");
        FakePlatform.Request posted = sent("POST", STEP_BASE + "104/cancel").getFirst();
        assertThat(JSON.readTree(posted.body()).path("reason").asText()).isEqualTo("superseded");
    }

    @Test
    void cancelStepWithoutReasonSendsAnEmptyBody() throws Exception {
        platform.answer("POST", STEP_BASE + "104/cancel", "{\"step\":" + RUNNING_STEP + "}");

        assertThat(run("release-request", "--project", "qits", "cancel-step", "104").exit()).isZero();
        assertThat(JSON.readTree(sent("POST", STEP_BASE + "104/cancel").getFirst().body())).isEmpty();
    }

    @Test
    void cancelStepRefusalsGetTheirOwnSentence() {
        platform.answer("POST", STEP_BASE + "99/cancel", 409, "{\"message\":\"step 99 ended\"}");
        Result ended = run("release-request", "--project", "qits", "cancel-step", "99");
        assertThat(ended.exit()).isEqualTo(1);
        assertThat(ended.err()).contains("Step 99 has ended, or is a publish step").contains("step 99 ended");

        platform.answer("POST", STEP_BASE + "104/cancel", 503, "{\"message\":\"busy\"}");
        Result busy = run("release-request", "--project", "qits", "cancel-step", "104");
        assertThat(busy.exit()).isEqualTo(1);
        assertThat(busy.err()).contains("is busy; ask again in a moment (HTTP 503)");
    }

    @Test
    void rerunStepNamesTheScopeAndHowToFollowIt() {
        platform.answer("POST", STEP_BASE + "99/rerun", """
                {"step":%s,"scope":"QA","detail":"the QA phase runs again"}
                """.formatted(FAILED_STEP));

        Result r = run("release-request", "--project", "qits", "rerun-step", "99");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).startsWith("Step 99 runs again: scope QA. the QA phase runs again")
                .contains("Follow it:  qits release-request --project qits steps --request qits-ci-service-rr-12")
                .contains("Step 99  QA/build-99");
        assertThat(sent("POST", STEP_BASE + "99/rerun")).hasSize(1);
    }

    @Test
    void rerunStepWhileItsPipelineRunsIsRefused() {
        platform.answer("POST", STEP_BASE + "104/rerun", 409, "{\"message\":\"its pipeline still runs\"}");

        Result r = run("release-request", "--project", "qits", "rerun-step", "104");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("Step 104 cannot run again now (HTTP 409)").contains("its pipeline still runs");
    }

    // --- the queue on the release request lists ---

    private static String request(String id, String qualifiedId, String repo, String group, Integer position,
                                  String reason, String finish) {
        return """
                {"id":"%s","qualifiedId":"%s","repoName":"%s","state":"PENDING","approvalState":"NOT_REQUIRED",
                 "priority":"MEDIUM","sources":[],"version":null,"updatedAt":"2026-12-15T09:00:00Z",
                 "queue":{"group":"%s","position":%s,"reason":%s,"predictedStartAt":null,"predictedFinishAt":%s}}
                """.formatted(id, qualifiedId, repo, group, position == null ? "null" : position,
                reason == null ? "null" : "\"" + reason + "\"", finish == null ? "null" : "\"" + finish + "\"");
    }

    @Test
    void theProjectListKeepsTheServicesOrderAndShowsTheQueue() {
        // Oldest updated first and ids out of order: a sort by either would move the rows.
        platform.answer("GET", "/release/api/projects/" + QITS + "/release-requests", "{\"requests\":["
                + String.join(",",
                request("c", "zeta-rr-3", "zeta", "RUNNING", null, null, "2026-12-15T10:30:00Z"),
                request("a", "alpha-rr-9", "alpha", "NEXT", 1, "target workstation is full", null),
                request("b", "beta-rr-1", "beta", "WAITING", null, "approval by a person", null),
                request("d", "alpha-rr-8", "alpha", "FINISHED", null, null, null)) + "]}");

        Result r = run("release-request", "--project", "qits", "list");

        assertThat(r.exit()).as(r.err()).isZero();
        List<String> lines = r.out().lines().toList();
        assertThat(lines.getFirst()).startsWith("ID").contains("REPOSITORY", "QUEUE", "NODE", "NOW", "ENDS", "STATE");
        assertThat(lines.subList(1, lines.size())).satisfiesExactly(
                l -> assertThat(l).startsWith("zeta-rr-3").contains("RUNNING", "~"),
                l -> assertThat(l).startsWith("alpha-rr-9").containsPattern("NEXT #1\\s+-\\s+target workstation is full"),
                l -> assertThat(l).startsWith("beta-rr-1").containsPattern("WAITING\\s+-\\s+approval by a person"),
                l -> assertThat(l).startsWith("alpha-rr-8").contains("FINISHED"));
    }

    @Test
    void theRepositoryListKeepsTheServicesOrderUnderALimit() {
        platform.answer("GET", "/release/api/repositories/" + CI + "/release-requests", "{\"requests\":["
                + String.join(",",
                request("2", "qits-ci-service-rr-14", "qits-ci-service", "RUNNING", null, null, null),
                request("1", "qits-ci-service-rr-13", "qits-ci-service", "NEXT", 1, "behind rr-14", null),
                request("3", "qits-ci-service-rr-12", "qits-ci-service", "WAITING", null, "a conflict", null)) + "]}");

        Result r = run("release-request", "--project", "qits", "--repository", "qits-ci-service", "list",
                "--limit", "2");

        assertThat(r.exit()).as(r.err()).isZero();
        List<String> ids = new ArrayList<>(r.out().lines().skip(1).map(l -> l.split("\\s+")[0]).toList());
        assertThat(ids).containsExactly("qits-ci-service-rr-14", "qits-ci-service-rr-13");
        assertThat(r.out().lines().toList().get(2)).containsPattern("NEXT #1\\s+-\\s+behind rr-14");
    }

    @Test
    void anOlderServiceWithNoQueueShowsDashes() {
        platform.answer("GET", "/release/api/projects/" + QITS + "/release-requests", """
                {"requests":[{"id":"a","qualifiedId":"alpha-rr-1","repoName":"alpha","state":"PENDING","sources":[]}]}
                """);

        Result r = run("release-request", "--project", "qits", "list");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out().lines().toList().get(1)).matches("alpha-rr-1\\s+alpha\\s+-\\s+-\\s+-\\s+-\\s+PENDING.*");
    }

    @Test
    void theListShowsWhereEachRequestRunsAndWhatItDoes() {
        // qits-3961: the node, its container's memory, and the step it runs or what it waits for.
        platform.answer("GET", "/release/api/projects/" + QITS + "/release-requests", """
                {"requests":[
                 {"id":"c","qualifiedId":"zeta-rr-3","repoName":"zeta","state":"FOLDED","sources":[],
                  "queue":{"group":"RUNNING","position":null,"reason":null,"predictedStartAt":null,"predictedFinishAt":null},
                  "placement":{"targetId":"t1","node":"laptop","volume":"HELD","containerId":"l1",
                   "containerState":"RUNNING","memoryMb":6000,"requestedMb":null,"stepRunId":4,"phase":"build",
                   "step":"npm test","since":"2026-12-15T10:00:00Z","wait":null,"waitNode":null,"detail":null}},
                 {"id":"a","qualifiedId":"alpha-rr-9","repoName":"alpha","state":"FOLDED","sources":[],
                  "queue":{"group":"NEXT","position":1,"reason":"build/test: Waiting","predictedStartAt":null,"predictedFinishAt":null},
                  "placement":{"targetId":"t1","node":"laptop","volume":"HELD","containerId":"l2",
                   "containerState":"RUNNING","memoryMb":1000,"requestedMb":6000,"stepRunId":5,"phase":"build",
                   "step":"test","since":null,"wait":"MEMORY","waitNode":"laptop","detail":"build/test: Waiting"}},
                 {"id":"b","qualifiedId":"beta-rr-1","repoName":"beta","state":"FOLDED","sources":[],
                  "queue":{"group":"WAITING","position":null,"reason":"Waits for approval by a person.","predictedStartAt":null,"predictedFinishAt":null},
                  "placement":{"targetId":null,"node":null,"volume":null,"containerId":null,"containerState":null,
                   "memoryMb":null,"requestedMb":null,"stepRunId":null,"phase":null,"step":null,"since":null,
                   "wait":"APPROVAL","waitNode":null,"detail":"Waits for approval by a person."}}]}
                """);

        Result r = run("release-request", "--project", "qits", "list");

        assertThat(r.exit()).as(r.err()).isZero();
        List<String> lines = r.out().lines().toList();
        assertThat(lines.subList(1, lines.size())).satisfiesExactly(
                l -> assertThat(l).startsWith("zeta-rr-3").containsPattern("RUNNING\\s+laptop 6000 MB\\s+build/npm test since "),
                l -> assertThat(l).startsWith("alpha-rr-9")
                        .containsPattern("NEXT #1\\s+laptop 1000->6000 MB\\s+MEMORY on laptop: build/test: Waiting"),
                l -> assertThat(l).startsWith("beta-rr-1").containsPattern("WAITING\\s+-\\s+APPROVAL: Waits for approval"));

        Result json = run("release-request", "--project", "qits", "list", "-o", "json");

        assertThat(json.exit()).as(json.err()).isZero();
        assertThat(json.out()).contains("\"placement\"", "\"node\" : \"laptop\"", "\"wait\" : \"MEMORY\"");
    }
}
