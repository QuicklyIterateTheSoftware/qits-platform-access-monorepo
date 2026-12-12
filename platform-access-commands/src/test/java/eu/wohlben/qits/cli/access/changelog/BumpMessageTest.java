package eu.wohlben.qits.cli.access.changelog;

import static org.assertj.core.api.Assertions.assertThat;

import eu.wohlben.qits.cli.access.AccessCli;
import eu.wohlben.qits.cli.access.daemon.Sleeper;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.publish.StubStore;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.PrintStream;
import java.io.PrintWriter;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Clock;
import java.time.Duration;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.CopyOnWriteArrayList;
import java.util.concurrent.Semaphore;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

/**
 * {@code qits changelog bump-message} the way a bump step runs it: the payload in the environment,
 * the two files on disk, and the docs store stubbed. The expected messages are whole strings.
 */
class BumpMessageTest {

    private static final String DOCS = "/artifacts/docs/docs/@changelog/";
    private static final String MAVEN = "/artifacts/maven/maven/eu/wohlben/qits/";
    private static final String BODY = "- maven eu.wohlben.qits:a 1 -> 2 (pom.xml)\n- npm @qits/b 3 -> 4 (package.json)\n\n\n";

    @TempDir
    Path dir;

    private StubStore store;
    private final Map<String, String> env = new LinkedHashMap<>();

    /** What the command waited between attempts; it waits for nothing (qits-3757). */
    private final List<Duration> slept = new CopyOnWriteArrayList<>();

    /**
     * Released by each wait between attempts, so a stalled reply holds the stub's one dispatcher
     * thread only until the command has given up on it and is about to ask again.
     */
    private final Semaphore unstall = new Semaphore(0);

    private final Sleeper sleeper = duration -> {
        slept.add(duration);
        unstall.release();
    };

    record Run(int code, String out, String err) {
    }

    @BeforeEach
    void setUp() {
        store = new StubStore();
        env.put("QITS_PUBLISH_TOKEN", "token");
    }

    @AfterEach
    void tearDown() {
        unstall.release(100);
        store.close();
    }

    private void changelog(String repository, String version, String text) {
        store.on("GET", DOCS + repository + "/-/" + version + "/CHANGELOG.md", StubStore.Reply.of(200, text));
    }

    private static String doc(String repository, String version, String tickets) {
        return "# " + repository + " " + version + "\n\nRelease request `rr`.\n\nassociated tickets:" + tickets + "\n";
    }

    private Run run(String payload, String applied) throws IOException {
        Path appliedFile = Files.writeString(dir.resolve("applied.tsv"), applied);
        Path bodyFile = Files.writeString(dir.resolve("body.txt"), BODY);
        if (payload != null) {
            env.put("QITS_EVENT_PAYLOAD", payload);
        }
        ByteArrayOutputStream outBuf = new ByteArrayOutputStream();
        ByteArrayOutputStream errBuf = new ByteArrayOutputStream();
        int code;
        try (PrintStream out = new PrintStream(outBuf, true, StandardCharsets.UTF_8);
             PrintStream err = new PrintStream(errBuf, true, StandardCharsets.UTF_8)) {
            CliContext context = new CliContext(Map.copyOf(env), java.io.InputStream.nullInputStream(), out, err,
                    Clock.systemUTC(), sleeper, name -> null, runnable -> {
            });
            picocli.CommandLine cli = new picocli.CommandLine(new AccessCli(), new picocli.CommandLine.IFactory() {
                @Override
                public <K> K create(Class<K> type) throws Exception {
                    K made = picocli.CommandLine.defaultFactory().create(type);
                    if (made instanceof PlatformCommand command) {
                        command.useContext(context);
                    }
                    if (made instanceof BumpMessageCommand command) {
                        command.registryOrigin = store.url();
                        command.timeout = Duration.ofMillis(300);
                    }
                    return made;
                }
            });
            cli.setOut(new PrintWriter(out, true, StandardCharsets.UTF_8));
            cli.setErr(new PrintWriter(err, true, StandardCharsets.UTF_8));
            code = cli.execute("changelog", "bump-message", "--group", "targeted", "--applied", appliedFile.toString(),
                    "--body", bodyFile.toString());
        }
        return new Run(code, outBuf.toString(StandardCharsets.UTF_8), errBuf.toString(StandardCharsets.UTF_8));
    }

    private static String change(String ecosystem, String name, String repository, String... versions) {
        String changelog = repository == null ? ""
                : ",\"changelog\":{\"repository\":\"" + repository + "\",\"versions\":[\""
                        + String.join("\",\"", versions) + "\"]}";
        return "{\"ecosystem\":\"" + ecosystem + "\",\"name\":\"" + name + "\",\"from\":\"1\",\"to\":\"2\"" + changelog + "}";
    }

    private static String pin(String ecosystem, String name, String from, String to, String repository,
                              String... versions) {
        return "{\"ecosystem\":\"" + ecosystem + "\",\"name\":\"" + name + "\",\"from\":\"" + from + "\",\"to\":\""
                + to + "\",\"changelog\":{\"repository\":\"" + repository + "\",\"versions\":[\""
                + String.join("\",\"", versions) + "\"]}}";
    }

    private static String metadata(String... versions) {
        StringBuilder xml = new StringBuilder("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<metadata>\n"
                + "  <groupId>eu.wohlben.qits</groupId>\n  <versioning>\n    <versions>\n");
        for (String version : versions) {
            xml.append("      <version>").append(version).append("</version>\n");
        }
        return xml.append("    </versions>\n  </versioning>\n</metadata>\n").toString();
    }

    private void listing(String artifactId, String... versions) {
        store.on("GET", MAVEN + artifactId + "/maven-metadata.xml", StubStore.Reply.of(200, metadata(versions)));
    }

    private static String payload(String... changes) {
        return "{\"eventId\":\"e\",\"changes\":[" + String.join(",", changes) + "]}";
    }

    /**
     * qits-1193: qits-maintenance leaves 2026.1011.81850 and 2026.1011.115738 out of the range (they
     * published nothing), so the one changelog read is 2026.1011.134206's, which lists their commits.
     * A gitlink has no version listing, so every release of the range counts; the commit list,
     * earlier releases' included, is a count (qits-3431), and the tickets stay.
     */
    @Test
    void aBumpAcrossSkippedReleasesCountsTheirCommits() throws IOException {
        changelog("qits-workspace-daemon", "2026.1011.134206", """
                # qits-workspace-daemon 2026.1011.134206

                Release request `qits-workspace-daemon-rr-102`, released 2026-10-11T13:42:06Z.

                ## Commits

                With the commits of 2026.1011.81850 (`qits-workspace-daemon-rr-100`) and 2026.1011.115738 (`qits-workspace-daemon-rr-101`), which published no changelog.

                - `4ba0369` chore(qits-1174): attach only the central qits MCP server and the browser (wohlben)
                - `cab706e` chore(qits-1174): bump(qits-1174): 2 dependencies (qits maintenance)
                - `285886b` chore(qits-1174): drop the retired-server filter (wohlben)
                - `6d19d76` docs(qits-1174): say why a rerun release step cannot publish the daemon jar again (wohlben)

                ## Tickets

                - [`qits-1174`](https://qits.wohlben.eu/projects/qits/work/detail/qits-1174) Central MCP

                associated tickets: `qits-1174`
                """);

        Run run = run(payload(change("gitlink", "qits-workspace-daemon", "qits-workspace-daemon", "2026.1011.134206")),
                "gitlink\tqits-workspace-daemon\n");

        assertThat(run.code()).as(run.err()).isZero();
        assertThat(run.out()).startsWith("chore(qits-1174): bump(targeted): 1 dependencies\n")
                .contains("""
                        ## gitlink qits-workspace-daemon 1 -> 2
                        submodule qits-workspace-daemon, released by qits-workspace-daemon
                        every qits-workspace-daemon release in the range counts (1): a gitlink pin has no version listing
                        - qits-workspace-daemon 2026.1011.134206 (qits-workspace-daemon-rr-102): `qits-1174`
                        """, """
                        ## Commits

                        4 commits, not quoted.

                        ## Tickets
                        """)
                .doesNotContain("4ba0369", "With the commits of");
        assertThat(store.paths()).containsExactly("GET " + DOCS + "qits-workspace-daemon/-/2026.1011.134206/CHANGELOG.md");
    }

    @Test
    void artifactsInPayloadOrderChangelogsByRepositoryOnceEachTicketsUnitedAndSorted() throws IOException {
        changelog("qits-ci", "2026.1009.5", doc("qits-ci", "2026.1009.5", " `qits-10`"));
        changelog("qits-ci", "2026.1010.1", doc("qits-ci", "2026.1010.1", ""));
        changelog("qits-ci", "2026.1010.20", doc("qits-ci", "2026.1010.20", " `qits-9` `qits-10`"));
        changelog("qits-artifacts", "2026.1001.1", doc("qits-artifacts", "2026.1001.1", " `abc-100`") + "\n\n");

        Run run = run(payload(
                        change("npm", "@qits/b", "qits-ci", "2026.1010.20", "2026.1009.5"),
                        change("maven", "eu.wohlben.qits:a", "qits-artifacts", "2026.1001.1"),
                        change("maven", "eu.wohlben.qits:c", "qits-ci", "2026.1010.1", "2026.1010.20")),
                "maven\teu.wohlben.qits:a\nnpm\t@qits/b\nmaven\teu.wohlben.qits:c\n");

        assertThat(run.code()).as(run.err()).isZero();
        assertThat(run.out()).isEqualTo("""
                chore(abc-100, qits-9, qits-10): bump(targeted): 3 dependencies

                - maven eu.wohlben.qits:a 1 -> 2 (pom.xml)
                - npm @qits/b 3 -> 4 (package.json)

                ## npm @qits/b 1 -> 2
                npm artifact published by qits-ci
                every qits-ci release in the range counts (2): the store lists no version of it
                - qits-ci 2026.1009.5 (rr): `qits-10`
                - qits-ci 2026.1010.20 (rr): `qits-9` `qits-10`

                ## maven eu.wohlben.qits:a 1 -> 2
                maven artifact published by qits-artifacts
                every qits-artifacts release in the range counts (1): the store lists no version of it
                - qits-artifacts 2026.1001.1 (rr): `abc-100`

                ## maven eu.wohlben.qits:c 1 -> 2
                maven artifact published by qits-ci
                every qits-ci release in the range counts (2): the store lists no version of it
                - qits-ci 2026.1010.1 (rr): no tickets
                - qits-ci 2026.1010.20 (rr): `qits-9` `qits-10`

                # qits-artifacts 2026.1001.1

                Release request `rr`.

                associated tickets: `abc-100`

                # qits-ci 2026.1009.5

                Release request `rr`.

                associated tickets: `qits-10`

                # qits-ci 2026.1010.1

                Release request `rr`.

                associated tickets:

                # qits-ci 2026.1010.20

                Release request `rr`.

                associated tickets: `qits-9` `qits-10`
                """);
        // Two coordinates name 2026.1010.20: it is read once.
        assertThat(store.paths()).filteredOn(p -> p.contains("2026.1010.20")).hasSize(1);
        assertThat(store.lastRequest().header("Authorization")).isEqualTo("Bearer token");
    }

    @Test
    void noChangelogsIsTodaysMessage() throws IOException {
        Run run = run(payload(change("maven", "eu.wohlben.qits:a", null), change("npm", "@qits/b", null)),
                "maven\teu.wohlben.qits:a\nnpm\t@qits/b\n");

        assertThat(run.code()).as(run.err()).isZero();
        assertThat(run.out()).isEqualTo("""
                bump(targeted): 2 dependencies

                - maven eu.wohlben.qits:a 1 -> 2 (pom.xml)
                - npm @qits/b 3 -> 4 (package.json)
                """);
        assertThat(store.requests()).isEmpty();
    }

    @Test
    void aChangeTheStepDidNotApplyBringsNoChangelog() throws IOException {
        changelog("qits-ci", "2", doc("qits-ci", "2", " `qits-1`"));

        Run run = run(payload(change("maven", "eu.wohlben.qits:a", "qits-ci", "2"),
                        change("npm", "@qits/b", "qits-artifacts", "5")),
                "maven\teu.wohlben.qits:a\n");

        assertThat(run.code()).as(run.err()).isZero();
        assertThat(run.out()).startsWith("chore(qits-1): bump(targeted): 1 dependencies\n\n")
                .doesNotContain("qits-artifacts");
        assertThat(store.paths()).containsExactly("GET " + MAVEN + "a/maven-metadata.xml",
                "GET " + DOCS + "qits-ci/-/2/CHANGELOG.md");
    }

    @Test
    void aChangelogThatIsNotPublishedIsRefused() throws IOException {
        Run run = run(payload(change("maven", "eu.wohlben.qits:a", "qits-ci", "2")), "maven\teu.wohlben.qits:a\n");

        assertThat(run.code()).isEqualTo(1);
        assertThat(run.err()).contains("no changelog for qits-ci 2");
        assertThat(run.out()).isEmpty();
    }

    @Test
    void aStoreFailureIsCouldNotAsk() throws IOException {
        store.on("GET", DOCS + "qits-ci/-/2/CHANGELOG.md", StubStore.Reply.of(503, "down"));

        Run run = run(payload(change("maven", "eu.wohlben.qits:a", "qits-ci", "2")), "maven\teu.wohlben.qits:a\n");

        assertThat(run.code()).isEqualTo(2);
        assertThat(run.out()).isEmpty();
    }

    /** A reply that comes only after the command's timeout: the store stalled before answering. */
    private StubStore.Reply stalled() {
        try {
            unstall.tryAcquire(5, TimeUnit.SECONDS);
        } catch (InterruptedException interrupted) {
            Thread.currentThread().interrupt();
        }
        return StubStore.Reply.of(200, "too late");
    }

    /** The answers of one path, one per request in order; the last answers every later request. */
    @SafeVarargs
    private void replies(String path, java.util.function.Supplier<StubStore.Reply>... replies) {
        AtomicInteger asked = new AtomicInteger();
        store.answer("GET", path, request -> replies[Math.min(asked.getAndIncrement(), replies.length - 1)].get());
    }

    private static final String MAVEN_PAYLOAD = payload(change("maven", "eu.wohlben.qits:a", "qits-ci", "2"));
    private static final String MAVEN_APPLIED = "maven\teu.wohlben.qits:a\n";

    /**
     * qits-3757: the maven-metadata.xml read timed out once and the fold failed. Now the command
     * asks again after 2 s, says so on stderr, and the message is the one an answered read makes.
     */
    @Test
    void aReadThatTimedOutIsAskedAgain() throws IOException {
        replies(MAVEN + "a/maven-metadata.xml", this::stalled, () -> StubStore.Reply.of(200, metadata("2")));
        changelog("qits-ci", "2", doc("qits-ci", "2", " `qits-9`"));

        Run run = run(MAVEN_PAYLOAD, MAVEN_APPLIED);

        assertThat(run.code()).as(run.err()).isZero();
        assertThat(run.out()).startsWith("chore(qits-9): bump(targeted): 1 dependencies\n");
        assertThat(slept).containsExactly(Duration.ofSeconds(2));
        assertThat(run.err().lines()).containsExactly("bump-message: GET " + store.url() + MAVEN
                + "a/maven-metadata.xml attempt 1 of 3 failed (request timed out); trying again in 2 s.");
    }

    @Test
    void aStoreBrieflyAwayIsWaitedOut() throws IOException {
        replies(MAVEN + "a/maven-metadata.xml", () -> StubStore.Reply.of(503, "down"),
                () -> StubStore.Reply.of(503, "down"), () -> StubStore.Reply.of(200, metadata("2")));
        changelog("qits-ci", "2", doc("qits-ci", "2", " `qits-9`"));

        Run run = run(MAVEN_PAYLOAD, MAVEN_APPLIED);

        assertThat(run.code()).as(run.err()).isZero();
        assertThat(slept).containsExactly(Duration.ofSeconds(2), Duration.ofSeconds(5));
        assertThat(run.err().lines()).hasSize(2).allMatch(line -> line.contains("failed (answered HTTP 503)"));
        assertThat(store.paths()).filteredOn(path -> path.endsWith("maven-metadata.xml")).hasSize(3);
    }

    @Test
    void threeTimeoutsAreCouldNotAsk() throws IOException {
        replies(MAVEN + "a/maven-metadata.xml", this::stalled);

        Run run = run(MAVEN_PAYLOAD, MAVEN_APPLIED);

        assertThat(run.code()).isEqualTo(2);
        assertThat(run.out()).isEmpty();
        assertThat(slept).containsExactly(Duration.ofSeconds(2), Duration.ofSeconds(5));
        assertThat(run.err()).contains("Cannot reach " + store.url() + MAVEN + "a/maven-metadata.xml: request timed out");
    }

    @Test
    void aFourHundredIsNotAskedAgain() throws IOException {
        Run run = run(MAVEN_PAYLOAD, MAVEN_APPLIED);

        assertThat(run.code()).isEqualTo(1);
        assertThat(run.err()).contains("no changelog for qits-ci 2").doesNotContain("trying again");
        assertThat(slept).isEmpty();
        assertThat(store.paths()).containsExactly("GET " + MAVEN + "a/maven-metadata.xml",
                "GET " + DOCS + "qits-ci/-/2/CHANGELOG.md");
    }

    @Test
    void aChangelogWithoutItsLastLineIsRefused() throws IOException {
        changelog("qits-ci", "2", "# qits-ci 2\n\nno tickets line\n");

        Run run = run(payload(change("maven", "eu.wohlben.qits:a", "qits-ci", "2")), "maven\teu.wohlben.qits:a\n");

        assertThat(run.code()).isEqualTo(1);
        assertThat(run.err()).contains("qits-ci 2 is malformed");
    }

    @Test
    void noPayloadIsRefused() throws IOException {
        Run run = run(null, "maven\teu.wohlben.qits:a\n");

        assertThat(run.code()).isEqualTo(1);
        assertThat(run.err()).contains("QITS_EVENT_PAYLOAD");
    }

    private static final String PACT = "qits-maintenance-service-pacts-qits-deployments-service";

    /**
     * qits-3431: five qits-maintenance-service releases after the old pin, of which only two
     * published the pact package. Only those two are quoted, with a provenance line each; the other
     * three bring neither their changelog, their commits nor their tickets.
     */
    @Test
    void onlyTheReleasesThatPublishedTheArtifactAreQuoted() throws IOException {
        String[] range = {"2026.1101.1", "2026.1102.1", "2026.1103.1", "2026.1104.1", "2026.1105.1"};
        String[] tickets = {" `qits-11`", " `qits-12`", " `qits-13`", " `qits-14`", " `qits-15`"};
        for (int i = 0; i < range.length; i++) {
            changelog("qits-maintenance-service", range[i], "# qits-maintenance-service " + range[i] + "\n\n"
                    + "Release request `qits-maintenance-service-rr-" + (10 + i) + "`, released 2026-11-01T00:00:00Z.\n\n"
                    + "## Commits\n\n- `abc000" + i + "` feat(qits-1" + (1 + i) + "): commit of release " + i + "\n\n"
                    + "associated tickets:" + tickets[i] + "\n");
        }
        // The listing also names versions outside the range: the old pin and one before it.
        listing(PACT, "2026.1020.1", "2026.1031.1", "2026.1102.1", "2026.1105.1");

        Run run = run(payload(pin("maven", "eu.wohlben.qits:" + PACT, "2026.1031.1", "2026.1105.1",
                        "qits-maintenance-service", range)), "maven\teu.wohlben.qits:" + PACT + "\n");

        assertThat(run.code()).as(run.err()).isZero();
        assertThat(run.out()).isEqualTo("""
                chore(qits-12, qits-15): bump(targeted): 1 dependencies

                - maven eu.wohlben.qits:a 1 -> 2 (pom.xml)
                - npm @qits/b 3 -> 4 (package.json)

                ## maven eu.wohlben.qits:qits-maintenance-service-pacts-qits-deployments-service 2026.1031.1 -> 2026.1105.1
                consumer pact package: what qits-maintenance-service expects of qits-deployments-service, published by qits-maintenance-service and pinned by that provider
                published by 2 of the 5 qits-maintenance-service releases in the range; the other 3 are not quoted
                - qits-maintenance-service 2026.1102.1 (qits-maintenance-service-rr-11): `qits-12`
                - qits-maintenance-service 2026.1105.1 (qits-maintenance-service-rr-14): `qits-15`

                # qits-maintenance-service 2026.1102.1

                Release request `qits-maintenance-service-rr-11`, released 2026-11-01T00:00:00Z.

                ## Commits

                1 commit, not quoted.

                associated tickets: `qits-12`

                # qits-maintenance-service 2026.1105.1

                Release request `qits-maintenance-service-rr-14`, released 2026-11-01T00:00:00Z.

                ## Commits

                1 commit, not quoted.

                associated tickets: `qits-15`
                """);
        // The three releases that did not publish it are not even read.
        assertThat(store.paths()).containsExactly("GET " + MAVEN + PACT + "/maven-metadata.xml",
                "GET " + DOCS + "qits-maintenance-service/-/2026.1102.1/CHANGELOG.md",
                "GET " + DOCS + "qits-maintenance-service/-/2026.1105.1/CHANGELOG.md");
    }

    /**
     * A published version whose own changelog is missing (its publish never stored one, qits-1193 and
     * qits-1209) is carried by the next changelog of the range, and the line says so.
     */
    @Test
    void aPublishedVersionWithoutAChangelogIsCarriedByTheNextOne() throws IOException {
        changelog("qits-projects-service", "2026.1012.1", doc("qits-projects-service", "2026.1012.1", " `qits-7`"));
        changelog("qits-projects-service", "2026.1013.1", doc("qits-projects-service", "2026.1013.1", " `qits-8`"));
        listing("qits-projects-golden-masters", "2026.1011.230000");

        Run run = run(payload(pin("maven", "eu.wohlben.qits:qits-projects-golden-masters", "2026.1010.1",
                        "2026.1011.230000", "qits-projects-service", "2026.1012.1", "2026.1013.1")),
                "maven\teu.wohlben.qits:qits-projects-golden-masters\n");

        assertThat(run.code()).as(run.err()).isZero();
        assertThat(run.out()).startsWith("chore(qits-7): bump(targeted): 1 dependencies\n").contains("""
                ## maven eu.wohlben.qits:qits-projects-golden-masters 2026.1010.1 -> 2026.1011.230000
                golden masters of qits-projects, published by qits-projects-service and pinned by a consumer
                published by 1 of the 2 qits-projects-service releases in the range; the other 1 is not quoted
                - qits-projects-service 2026.1012.1 (rr): `qits-7`; carries the published 2026.1011.230000, which has no changelog of its own
                """).doesNotContain("qits-8");
    }

    @Test
    void anNpmPackageIsFilteredByItsPackument() throws IOException {
        changelog("qits-ci-frontend", "2026.1101.1", doc("qits-ci-frontend", "2026.1101.1", " `qits-1`"));
        changelog("qits-ci-frontend", "2026.1102.1", doc("qits-ci-frontend", "2026.1102.1", " `qits-2`"));
        store.on("GET", "/artifacts/npm/npm/@qits/ci-frontend-pacts-qits-ci", StubStore.Reply.of(200,
                "{\"name\":\"@qits/ci-frontend-pacts-qits-ci\",\"versions\":{\"2026.1102.1\":{}}}"));

        Run run = run(payload(pin("npm", "@qits/ci-frontend-pacts-qits-ci", "2026.1031.1", "2026.1102.1",
                        "qits-ci-frontend", "2026.1101.1", "2026.1102.1")),
                "npm\t@qits/ci-frontend-pacts-qits-ci\n");

        assertThat(run.code()).as(run.err()).isZero();
        assertThat(run.out()).startsWith("chore(qits-2): bump(targeted): 1 dependencies\n")
                .contains("consumer pact package: what ci-frontend expects of qits-ci",
                        "published by 1 of the 2 qits-ci-frontend releases in the range; the other 1 is not quoted",
                        "- qits-ci-frontend 2026.1102.1 (rr): `qits-2`")
                .doesNotContain("qits-1`");
    }

    @Test
    void aListingTheStoreCannotAnswerIsCouldNotAsk() throws IOException {
        store.on("GET", MAVEN + "a/maven-metadata.xml", StubStore.Reply.of(503, "down"));

        Run run = run(payload(change("maven", "eu.wohlben.qits:a", "qits-ci", "2")), "maven\teu.wohlben.qits:a\n");

        assertThat(run.code()).isEqualTo(2);
        assertThat(run.out()).isEmpty();
    }

    /**
     * The motivating bump (qits-deployments-service, e94bd493): the qits-maintenance-service pact
     * pin moved 2026.1018.165353 -> 2026.1128.191745 across its releases, each changelog with long
     * bump subjects in its commits, and the message was about 1.6 MB. Here: 60 releases. The pact package was published in
     * three of them; quoting those keeps the message far under qits-3631's 16 KiB event cap.
     */
    @Test
    void theMotivatingPactBumpStaysSmall() throws IOException {
        java.util.List<String> range = new java.util.ArrayList<>();
        StringBuilder longScope = new StringBuilder();
        for (int id = 1100; id < 1400; id += 5) {
            longScope.append(longScope.isEmpty() ? "" : ", ").append("qits-").append(id);
        }
        for (int day = 0; day < 60; day++) {
            String version = "2026.1100." + (10000 + day);
            range.add(version);
            StringBuilder text = new StringBuilder("# qits-maintenance-service " + version + "\n\nRelease request "
                    + "`qits-maintenance-service-rr-" + (100 + day) + "`, released 2026-11-01T00:00:00Z.\n\n## Commits\n\n");
            for (int c = 0; c < 8; c++) {
                text.append("- `").append(String.format("%07x", day * 100 + c)).append("` chore(").append(longScope)
                        .append("): bump(qits-1149): 1 dependencies (qits maintenance)\n");
            }
            text.append("\n## Tickets\n\n- [`qits-").append(2000 + day).append("`](https://qits.example/work/qits-")
                    .append(2000 + day).append(") A ticket title of a realistic length for a changelog\n\n")
                    .append("associated tickets: `qits-").append(2000 + day).append("`\n");
            changelog("qits-maintenance-service", version, text.toString());
        }
        java.util.List<String> sorted = range.stream().sorted(BumpMessageCommand.VERSION_ORDER).toList();
        listing(PACT, sorted.get(0), sorted.get(30), sorted.get(59));

        Run run = run(payload(pin("maven", "eu.wohlben.qits:" + PACT, "2026.1018.165353", sorted.get(59),
                        "qits-maintenance-service", sorted.toArray(String[]::new))),
                "maven\teu.wohlben.qits:" + PACT + "\n");

        assertThat(run.code()).as(run.err()).isZero();
        int size = run.out().getBytes(StandardCharsets.UTF_8).length;
        assertThat(size).as("the message's size in bytes").isLessThan(16 * 1024);
        assertThat(run.out()).contains("published by 3 of the 60 qits-maintenance-service releases in the range;"
                + " the other 57 are not quoted");
        assertThat(run.out().lines().filter(line -> line.startsWith("# qits-maintenance-service "))).hasSize(3);
    }

    @Test
    void calendarVersionsSortNumerically() {
        assertThat(java.util.stream.Stream.of("2026.1010.20", "2026.909.3", "2026.1010.3", "2026.1010")
                .sorted(BumpMessageCommand.VERSION_ORDER).toList())
                .containsExactly("2026.909.3", "2026.1010", "2026.1010.3", "2026.1010.20");
    }
}
