package eu.wohlben.qits.cli.access.checkout;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.FakeIdp;
import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.FakeTime;
import eu.wohlben.qits.cli.access.TestCli;
import eu.wohlben.qits.cli.access.idp.TokenClient;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.session.Session;
import eu.wohlben.qits.cli.access.session.SessionFile;
import eu.wohlben.qits.cli.session.Mode;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.CsvSource;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.time.Instant;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.BooleanSupplier;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * The command against real Git repositories in a temporary directory and a fake platform. No
 * docker, no platform, and no real waiting: the clock and the sleeper are {@link FakeTime}.
 */
class CheckoutDaemonTest {

    private static final Instant T0 = Instant.parse("2026-09-18T10:00:00Z");
    private static final ObjectMapper JSON = new ObjectMapper();
    private static final String PROJECT = "8f1c2d3e-0000-4000-8000-000000000001";
    private static final String REPO = "qits-demo-service";
    private static final String SUB = "qits-demo-sub";
    private static final String VERSION = "2026.918.1";
    private static final String NEXT_VERSION = "2026.918.2";

    @TempDir
    Path tmp;

    private FakeIdp idp;
    private FakePlatform platform;
    private FakeTime time;
    private final Map<String, String> env = new HashMap<>();
    private final ByteArrayOutputStream out = new ByteArrayOutputStream();
    private final ByteArrayOutputStream err = new ByteArrayOutputStream();
    private final AtomicReference<Runnable> stopper = new AtomicReference<>();

    /** Where the git host would serve it: /git/<project id>/<repository>. */
    private Path upstream;
    private Path work;

    @BeforeEach
    void start() throws Exception {
        idp = new FakeIdp();
        platform = new FakePlatform();
        time = new FakeTime(T0);
        Path home = Files.createDirectories(tmp.resolve("home"));
        env.put("XDG_CONFIG_HOME", home.toString());
        env.put("QITS_EVENTS_URL", platform.url());
        // `git config --global` writes here, never to the person's ~/.gitconfig.
        env.put("GIT_CONFIG_GLOBAL", tmp.resolve("gitconfig").toString());
        new SessionFile(home.resolve("qits")).write(new Session(idp.url(), "qits-cli", FakeIdp.SECRET + "access-1",
                T0.plusSeconds(900), idp.issueRefreshToken(), T0.plus(Duration.ofDays(30))));
        // A submodule whose url is a local path is refused by default since git 2.38.
        git(tmp, "config", "--file", tmp.resolve("gitconfig").toString(), "protocol.file.allow", "always");

        upstream = Files.createDirectories(tmp.resolve("git").resolve(PROJECT).resolve(REPO));
        init(upstream);
        commit(upstream, "README.md", "one");
        work = tmp.resolve("work");
        git(tmp, "clone", "-q", upstream.toString(), work.toString());
        platform.answer("GET", "/events/api/events", "{\"events\":[],\"nextCursor\":null}");
    }

    @AfterEach
    void stop() {
        platform.close();
        idp.close();
        assertThat(out() + err()).doesNotContain(FakeIdp.SECRET);
    }

    // ---------- the fixture ----------

    private String out() {
        return out.toString(StandardCharsets.UTF_8);
    }

    private String err() {
        return err.toString(StandardCharsets.UTF_8);
    }

    private String git(Path dir, String... args) throws Exception {
        List<String> argv = new ArrayList<>(List.of("git", "-C", dir.toString()));
        argv.addAll(List.of(args));
        ProcessBuilder builder = new ProcessBuilder(argv).redirectErrorStream(true);
        builder.environment().putAll(env);
        Process process = builder.start();
        String output = new String(process.getInputStream().readAllBytes(), StandardCharsets.UTF_8);
        assertThat(process.waitFor()).as(String.join(" ", argv) + "\n" + output).isZero();
        return output.strip();
    }

    private void init(Path repo) throws Exception {
        git(repo, "init", "-q", "--initial-branch=main");
        git(repo, "config", "user.email", "test@example.invalid");
        git(repo, "config", "user.name", "Test");
    }

    private String commit(Path repo, String file, String text) throws Exception {
        Files.writeString(repo.resolve(file), text);
        git(repo, "add", "-A");
        git(repo, "commit", "-q", "-m", "change " + file);
        return git(repo, "rev-parse", "HEAD");
    }

    private String head(Path repo) throws Exception {
        return git(repo, "rev-parse", "HEAD");
    }

    private String branch(Path repo) throws Exception {
        return git(repo, "rev-parse", "--abbrev-ref", "HEAD");
    }

    /** One released commit in the upstream, tagged the way a release tags it. */
    private String release(String version) throws Exception {
        String sha = commit(upstream, "shipped.txt", version);
        git(upstream, "tag", "-a", version, "-m", "release " + version);
        return sha;
    }

    /** What the query API answers: the newest finalized release request, its payload a JSON string. */
    private void announced(String payload) {
        String envelope = JSON.createObjectNode().put("id", "e-1").put("name", ReleaseWatcher.EVENT)
                .put("occurredAt", "2026-09-18T10:00:01Z").put("payload", payload)
                .putNull("description").put("environment", "dev").toString();
        platform.answer("GET", "/events/api/events", "{\"events\":[" + envelope + "],\"nextCursor\":null}");
    }

    /** A ReleaseRequestStateChanged to FINALIZED of {@code name}'s release {@link #VERSION}. */
    private String payload(String repositoryField, String name) {
        return stateChanged(repositoryField, name, "FINALIZED", VERSION);
    }

    /** A ReleaseRequestStateChanged payload as qits-projects writes it: nulls are absent keys. */
    private String stateChanged(String repositoryField, String name, String state, String version) {
        return JSON.createObjectNode().put("eventId", "ev-1").put("releaseRequestId", "rr-1")
                .put("releaseRequestQualifiedId", "qits-rr-1").put("projectId", PROJECT).put("repoId", "repo-1")
                .put(repositoryField, name).put("backingBranch", "release/rr-1").put("state", state)
                .put("previousState", "RELEASED").put("changedAt", "2026-09-18T10:00:01Z").put("version", version)
                .toString();
    }

    /** One frame of the live stream: a ReleaseRequestStateChanged envelope around {@code payload}. */
    private static String frame(String id, String payload) {
        return JSON.createObjectNode().put("id", id).put("name", ReleaseWatcher.EVENT).put("payload", payload)
                .toString();
    }

    /** A ReleaseRequestStateChanged to FINALIZED of this repository's {@code version}, naming the project as {@code project}. */
    private String finalizedIn(String project, String version) throws Exception {
        ObjectNode payload = (ObjectNode) JSON.readTree(stateChanged("repoName", REPO, "FINALIZED", version));
        return payload.put("projectId", project).toString();
    }

    /**
     * Points the checkout's origin at {@code /git/<segment>/<repository>}: the project's UUID, or its
     * slug through a link to the same upstream, as the git host serves both.
     */
    private void originNamesTheProjectAs(String segment) throws Exception {
        Path git = tmp.resolve("git");
        if (!segment.equals(PROJECT)) {
            Files.createSymbolicLink(git.resolve(segment), git.resolve(PROJECT));
        }
        git(work, "remote", "set-url", "origin", git.resolve(segment).resolve(REPO).toString());
    }

    /**
     * A stream that says it is open, waits for {@code go}, sends {@code lines} and stays open: what
     * the query API answers can be set between the connect's reconcile and the frame.
     */
    private FakePlatform.StreamScript heldUntil(CountDownLatch go, String... lines) {
        return exchange -> {
            exchange.getResponseHeaders().set("Content-Type", "text/event-stream");
            exchange.sendResponseHeaders(200, 0);
            OutputStream body = exchange.getResponseBody();
            body.write(": open\n".getBytes(StandardCharsets.UTF_8));
            body.flush();
            go.await();
            for (String line : lines) {
                body.write((line + "\n").getBytes(StandardCharsets.UTF_8));
            }
            body.flush();
            new CountDownLatch(1).await(30, TimeUnit.SECONDS);
        };
    }

    private CliContext context() {
        return new CliContext(Map.copyOf(env), InputStream.nullInputStream(),
                new PrintStream(out, true, StandardCharsets.UTF_8), new PrintStream(err, true, StandardCharsets.UTF_8),
                time, time, TokenClient::new, stopper::set);
    }

    private int run(String... extra) {
        List<String> args = new ArrayList<>(List.of("checkout-daemon", "--path", work.toString()));
        args.addAll(List.of(extra));
        return TestCli.execute(context(), args.toArray(String[]::new));
    }

    private CompletableFuture<Integer> watch(String... extra) {
        return CompletableFuture.supplyAsync(() -> run(extra));
    }

    private static void await(BooleanSupplier condition) throws InterruptedException {
        long deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(20);
        while (!condition.getAsBoolean()) {
            if (System.nanoTime() > deadline) {
                throw new AssertionError("the condition did not hold within 20 s");
            }
            Thread.sleep(20);
        }
    }

    // ---------- reconciling once ----------

    @Test
    void itHoldsTheCheckoutDetachedAtTheReleaseTheEventNames() throws Exception {
        String released = release(VERSION);
        announced(payload("repoName", REPO));

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(released);
        assertThat(branch(work)).as("detached at the release, not on a branch").isEqualTo("HEAD");
        assertThat(out().lines()).containsExactly(VERSION);
        assertThat(err().lines()).allMatch(l -> l.matches("^\\d{4}-\\d\\d-\\d\\dT\\d\\d:\\d\\d:\\d\\d.*"
                + " qits checkout-daemon: .*"));
        String query = platform.requests("GET", "/events/api/events").get(0).query();
        assertThat(query).contains("name=" + ReleaseWatcher.EVENT).contains("attr=reponame=" + REPO)
                .contains("attr=state=finalized").contains("attr=projectid=" + PROJECT)
                .contains("order=desc").contains("limit=1").doesNotContain("SCMRelease");
    }

    @Test
    void itTakesTheRepositoryFromRepositoryNameWhenThePayloadHasNoRepoName() throws Exception {
        String released = release(VERSION);
        announced(payload("repositoryName", REPO));

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(released);
    }

    /**
     * A finalized release request names no commit, and its {@code mergedSha} is the fold's tip: for a
     * repository whose release adds a version-bump commit that is not the tagged one. The tag says.
     */
    @Test
    void aFinalizedReleaseIsFollowedByItsTagAndNeverByItsMergedSha() throws Exception {
        String foldTip = commit(upstream, "fold.txt", "the fold");
        String released = release(VERSION);
        ObjectNode payload = (ObjectNode) JSON.readTree(payload("repoName", REPO));
        announced(payload.put("mergedSha", foldTip).toString());

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(released).isNotEqualTo(foldTip);
    }

    @Test
    void aReleasedReleaseRequestDoesNotMoveTheCheckout() throws Exception {
        String before = head(work);
        release(VERSION);
        announced(stateChanged("repoName", REPO, "RELEASED", VERSION));

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(before);
        assertThat(out()).isEmpty();
    }

    @Test
    void anObsoleteReleaseRequestDoesNotMoveTheCheckout() throws Exception {
        String before = head(work);
        release(VERSION);
        announced(stateChanged("repoName", REPO, "OBSOLETE", VERSION));

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(before);
        assertThat(out()).isEmpty();
    }

    @Test
    void anotherRepositorysFinalizedReleaseDoesNotMoveTheCheckout() throws Exception {
        String before = head(work);
        release(VERSION);
        announced(payload("repoName", "qits-other-service"));

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(before);
        assertThat(out()).isEmpty();
        assertThat(err()).contains("does not name " + REPO);
    }

    @Test
    void calverIsOrderedSegmentBySegmentAsNumbers() {
        assertThat(ReleaseWatcher.older("2026.1020.72749", "2026.1020.103656")).isTrue();
        assertThat(ReleaseWatcher.older("2026.1020.103656", "2026.1020.72749")).isFalse();
        assertThat(ReleaseWatcher.older("2026.919.235959", "2026.1020.1")).isTrue();
        assertThat(ReleaseWatcher.older("2026.1020.1", "2026.1020.1")).isFalse();
        assertThat(ReleaseWatcher.older("2026.1020.1", null)).isFalse();
        assertThat(ReleaseWatcher.older("v1-beta", "2026.1020.1")).as("not calver: held as before").isFalse();
    }

    @Test
    void aCheckoutWithLocalChangesIsLeftAloneAndOnceExitsOne() throws Exception {
        release(VERSION);
        announced(payload("repoName", REPO));
        String before = head(work);
        Files.writeString(work.resolve("README.md"), "somebody is working here");

        assertThat(run("--once")).isEqualTo(1);

        assertThat(head(work)).isEqualTo(before);
        assertThat(Files.readString(work.resolve("README.md"))).isEqualTo("somebody is working here");
        assertThat(err()).contains("has local changes").contains(work.toString())
                .contains("README.md (a tracked change)");
        assertThat(err().lines()).allMatch(l -> l.matches("^\\d{4}-\\d\\d-\\d\\dT\\d\\d:\\d\\d:\\d\\d.*"
                + " qits checkout-daemon: .*"));
    }

    /**
     * The regression of 2026-09-19. An untracked path is not work this command can destroy:
     * {@code git checkout --detach} never deletes one. Counting them froze every checkout that
     * outlived a submodule removal, because the stranded directory never goes away.
     */
    @Test
    void anUntrackedFileOrDirectoryIsNotALocalChangeAndTheCheckoutStillMoves() throws Exception {
        String released = release(VERSION);
        announced(payload("repoName", REPO));
        Files.writeString(work.resolve("scratch.txt"), "nobody tracked this");
        Path stray = Files.createDirectories(work.resolve("components/qits-artifacts/qits-artifacts-cli"));
        Files.writeString(stray.resolve("pom.xml"), "left behind by a removed submodule");

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(released);
        assertThat(branch(work)).isEqualTo("HEAD");
        assertThat(Files.readString(work.resolve("scratch.txt"))).as("untracked work is still there")
                .isEqualTo("nobody tracked this");
        assertThat(Files.readString(stray.resolve("pom.xml"))).isEqualTo("left behind by a removed submodule");
    }

    /** Staged is tracked: the guard must still refuse, or the checkout would move under the work. */
    @Test
    void aStagedChangeIsStillALocalChange() throws Exception {
        release(VERSION);
        announced(payload("repoName", REPO));
        String before = head(work);
        Files.writeString(work.resolve("new.txt"), "staged, not committed");
        git(work, "add", "new.txt");

        assertThat(run("--once")).isEqualTo(1);

        assertThat(head(work)).isEqualTo(before);
        assertThat(err()).contains("has local changes").contains(work.toString()).contains("new.txt (a tracked change)");
    }

    /**
     * What keeps {@code --ignore-submodules=none} in the guard. The entry says {@code ignore = all},
     * the way every wrapper's does, so without the flag Git's status says the root is clean and the
     * checkout would move out from under somebody's work in the submodule.
     */
    @Test
    void aDirtySubmoduleUnderACleanRootStillRefuses() throws Exception {
        Path checkedOut = addSubmodule();
        release(VERSION);
        announced(payload("repoName", REPO));
        String before = head(work);
        Files.writeString(checkedOut.resolve("lib.txt"), "somebody is working in the submodule");

        assertThat(run("--once")).isEqualTo(1);

        assertThat(head(work)).isEqualTo(before);
        assertThat(Files.readString(checkedOut.resolve("lib.txt"))).isEqualTo("somebody is working in the submodule");
        assertThat(err()).contains("has local changes").contains(work.toString())
                .contains("components/demo/" + SUB + " (changes in the submodule)");
    }

    /**
     * A workstation clone: the submodule follows {@code main}, which is a commit past the gitlink,
     * and nothing in it is uncommitted. That is not work the move can lose, because {@code main}
     * still holds the commit, so the release is followed and the submodule put back at the gitlink.
     */
    @Test
    void aCleanSubmoduleOnMainAheadOfItsGitlinkIsMovedToTheGitlink() throws Exception {
        Path checkedOut = addSubmodule();
        String pinned = head(checkedOut);
        String ahead = aheadOnMain(checkedOut);
        String released = release(VERSION);
        announced(payload("repoName", REPO));

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(released);
        assertThat(head(checkedOut)).as("the gitlink the release recorded").isEqualTo(pinned).isNotEqualTo(ahead);
        assertThat(git(checkedOut, "rev-parse", "main")).as("main still holds the later commit").isEqualTo(ahead);
        assertThat(err()).doesNotContain("has local changes");
    }

    /** {@code --untracked-files=no} does not reach into a submodule, so the submodule is asked itself. */
    @Test
    void anUntrackedFileInASubmoduleIsNotALocalChangeAndTheCheckoutStillMoves() throws Exception {
        Path checkedOut = addSubmodule();
        String released = release(VERSION);
        announced(payload("repoName", REPO));
        Files.writeString(checkedOut.resolve("scratch.txt"), "nobody tracked this");

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(released);
        assertThat(Files.readString(checkedOut.resolve("scratch.txt"))).isEqualTo("nobody tracked this");
        assertThat(err()).doesNotContain("has local changes");
    }

    /**
     * The root is at the release already, but the submodule is not at the gitlink. That is not
     * "already at": the submodule is moved, and the release is printed as held.
     */
    @Test
    void aRootAtTheReleaseStillHasItsSubmodulesMovedToTheirGitlinks() throws Exception {
        Path checkedOut = addSubmodule();
        String pinned = head(checkedOut);
        String released = release(VERSION);
        git(work, "fetch", "-q", "origin", "refs/tags/" + VERSION + ":refs/tags/" + VERSION);
        git(work, "checkout", "-q", "--detach", VERSION);
        aheadOnMain(checkedOut);
        announced(payload("repoName", REPO));

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(released);
        assertThat(head(checkedOut)).isEqualTo(pinned);
        assertThat(err()).doesNotContain("already at").contains("moved the submodules");
        assertThat(out().lines()).containsExactly(VERSION);
    }

    /** With every submodule at its gitlink too, a root at the release is left alone. */
    @Test
    void aRootAndSubmodulesAtTheReleaseAreAlreadyThere() throws Exception {
        Path checkedOut = addSubmodule();
        String pinned = head(checkedOut);
        release(VERSION);
        git(work, "fetch", "-q", "origin", "refs/tags/" + VERSION + ":refs/tags/" + VERSION);
        git(work, "checkout", "-q", "--detach", VERSION);
        announced(payload("repoName", REPO));

        assertThat(run("--once")).isZero();

        assertThat(head(checkedOut)).isEqualTo(pinned);
        assertThat(err()).contains("already at " + VERSION);
        assertThat(out()).isEmpty();
    }

    /**
     * A commit made on a detached submodule is held by no branch or tag. Moving the submodule would
     * leave it to the reflog, so that is work, and the message says where.
     */
    @Test
    void aSubmoduleCommitNoRefHoldsIsRefusedAndNamed() throws Exception {
        Path checkedOut = addSubmodule();
        release(VERSION);
        announced(payload("repoName", REPO));
        String before = head(work);
        git(checkedOut, "config", "user.email", "test@example.invalid");
        git(checkedOut, "config", "user.name", "Test");
        git(checkedOut, "checkout", "-q", "--detach");
        String orphan = commit(checkedOut, "lib.txt", "committed, but on no branch");

        assertThat(run("--once")).isEqualTo(1);

        assertThat(head(work)).isEqualTo(before);
        assertThat(head(checkedOut)).isEqualTo(orphan);
        assertThat(err()).contains("has local changes").contains(work.toString())
                .contains("components/demo/" + SUB + " (a commit in the submodule that no branch or tag holds)");
    }

    /**
     * A project agent container: the submodule sits detached at its gitlink, a commit fetched by
     * its id that no ref in the submodule holds. The wrapper's history holds it, so that is not work
     * the move could lose, and the release is followed.
     */
    @Test
    void aSubmoduleAtItsGitlinkThatNoRefHoldsStillMoves() throws Exception {
        Path checkedOut = addSubmodule();
        String pinned = head(checkedOut);
        String released = release(VERSION);
        announced(payload("repoName", REPO));
        git(checkedOut, "checkout", "-q", "--detach");
        for (String ref : git(checkedOut, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes",
                "refs/tags").lines().filter(line -> !line.isBlank()).toList()) {
            git(checkedOut, "update-ref", "-d", ref);
        }
        assertThat(git(checkedOut, "for-each-ref", "--contains", "HEAD", "refs/heads", "refs/remotes", "refs/tags"))
                .as("no ref in the submodule holds its HEAD").isEmpty();

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(released);
        assertThat(head(checkedOut)).isEqualTo(pinned);
        assertThat(err()).doesNotContain("has local changes");
    }

    /**
     * {@code --ignore-submodules=all} hides a staged gitlink at the root, and {@code git add -A}
     * stages one without a word under {@code ignore = all}. It is still a change at the root.
     */
    @Test
    void aStagedGitlinkAtTheRootIsALocalChange() throws Exception {
        Path checkedOut = addSubmodule();
        release(VERSION);
        announced(payload("repoName", REPO));
        String before = head(work);
        aheadOnMain(checkedOut);
        git(work, "add", "components/demo/" + SUB);

        assertThat(run("--once")).isEqualTo(1);

        assertThat(head(work)).isEqualTo(before);
        assertThat(err()).contains("components/demo/" + SUB + " (a tracked change)");
    }

    /**
     * One commit in the submodule's own repository, and the checked-out submodule on {@code main}
     * at it: where a workstation clone that follows {@code main} sits. Answers the commit.
     */
    private String aheadOnMain(Path checkedOut) throws Exception {
        String ahead = commit(tmp.resolve("git").resolve(PROJECT).resolve(SUB), "lib.txt", "ahead of the gitlink");
        git(checkedOut, "fetch", "-q", "origin");
        git(checkedOut, "checkout", "-q", "-B", "main", "origin/main");
        assertThat(head(checkedOut)).isEqualTo(ahead);
        return ahead;
    }

    /**
     * The live case, end to end. A release removes a component; the move leaves its working
     * directory on disk, untracked, forever. The next release must still be followed — before the
     * fix this checkout was frozen from here on, and in watch mode silently so.
     */
    @Test
    void aStrandedSubmoduleDirectoryDoesNotFreezeTheNextRelease() throws Exception {
        Path checkedOut = addSubmodule();

        git(upstream, "rm", "-q", "-f", "components/demo/" + SUB);
        git(upstream, "commit", "-q", "-m", "remove the component");
        String withoutIt = release(VERSION);
        announced(payloadFor(VERSION));

        assertThat(run("--once")).isZero();
        assertThat(head(work)).isEqualTo(withoutIt);
        // Git collapses it to the first untracked directory, which is the whole point: it is there,
        // it is untracked, and nothing this command does will ever remove it.
        assertThat(git(work, "status", "--porcelain")).as("the directory git left behind")
                .startsWith("?? components/");
        assertThat(Files.exists(checkedOut.resolve("lib.txt"))).isTrue();

        out.reset();
        err.reset();
        String next = release(NEXT_VERSION);
        announced(payloadFor(NEXT_VERSION));

        assertThat(run("--once")).isZero();

        assertThat(head(work)).as("it followed the next release with the stranded directory there").isEqualTo(next);
        assertThat(err()).doesNotContain("has local changes");
    }

    /** The submodule as a wrapper declares it — {@code ignore = all} and all — initialised here. */
    private Path addSubmodule() throws Exception {
        Path sub = Files.createDirectories(tmp.resolve("git").resolve(PROJECT).resolve(SUB));
        init(sub);
        commit(sub, "lib.txt", "one");
        git(upstream, "submodule", "add", "--name", SUB, sub.toString(), "components/demo/" + SUB);
        git(upstream, "config", "-f", ".gitmodules", "submodule." + SUB + ".ignore", "all");
        git(upstream, "add", "-A");
        git(upstream, "commit", "-q", "-m", "declare the submodule");

        git(work, "fetch", "-q", "origin");
        git(work, "reset", "--hard", "-q", "origin/main");
        git(work, "-c", "submodule." + SUB + ".url=" + sub, "submodule", "update", "--init", "--",
                "components/demo/" + SUB);
        return work.resolve("components/demo/" + SUB);
    }

    // ---------- submodules of submodules (qits-290) ----------

    private static final String NESTED = "qits-demo-webui";
    private static final String NESTED_PATH = "service/src/main/webui";
    private static final String NESTED_FROM_ROOT = "components/demo/" + SUB + "/" + NESTED_PATH;

    /**
     * Two levels, the way the estate is: the wrapper declares {@link #SUB} with {@code ignore = all},
     * and {@link #SUB} declares its webui with {@code ignore = all} and {@code update = merge}. Both
     * initialised here. Answers the checked-out submodule; its webui is {@link #nestedIn}.
     */
    private Path addNestedSubmodules() throws Exception {
        Path nested = Files.createDirectories(tmp.resolve("git").resolve(PROJECT).resolve(NESTED));
        init(nested);
        commit(nested, "index.html", "one");
        Path sub = Files.createDirectories(tmp.resolve("git").resolve(PROJECT).resolve(SUB));
        init(sub);
        commit(sub, "lib.txt", "one");
        git(sub, "submodule", "add", "-q", "--name", NESTED, nested.toString(), NESTED_PATH);
        git(sub, "config", "-f", ".gitmodules", "submodule." + NESTED + ".ignore", "all");
        git(sub, "config", "-f", ".gitmodules", "submodule." + NESTED + ".update", "merge");
        git(sub, "add", ".gitmodules", NESTED_PATH);
        git(sub, "commit", "-q", "-m", "declare the webui");

        git(upstream, "submodule", "add", "-q", "--name", SUB, sub.toString(), "components/demo/" + SUB);
        git(upstream, "config", "-f", ".gitmodules", "submodule." + SUB + ".ignore", "all");
        git(upstream, "add", ".gitmodules", "components/demo/" + SUB);
        git(upstream, "commit", "-q", "-m", "declare the submodule");

        git(work, "fetch", "-q", "origin");
        git(work, "reset", "--hard", "-q", "origin/main");
        git(work, "-c", "submodule." + SUB + ".url=" + sub, "submodule", "update", "--init", "--recursive", "--",
                "components/demo/" + SUB);
        Path checkedOut = work.resolve("components/demo/" + SUB);
        assertThat(Files.exists(nestedIn(checkedOut).resolve("index.html"))).as("the webui is checked out").isTrue();
        return checkedOut;
    }

    private static Path nestedIn(Path checkedOut) {
        return checkedOut.resolve(NESTED_PATH);
    }

    /**
     * A webui bump as the estate makes one: a commit in the webui, the submodule's gitlink moved to
     * it, and the wrapper's gitlink moved to that. Answers the webui's and the submodule's commits.
     */
    private String[] bumpNested() throws Exception {
        Path nested = tmp.resolve("git").resolve(PROJECT).resolve(NESTED);
        Path sub = tmp.resolve("git").resolve(PROJECT).resolve(SUB);
        String webui = commit(nested, "index.html", "two");
        Path inSub = sub.resolve(NESTED_PATH);
        git(inSub, "fetch", "-q", "origin");
        git(inSub, "checkout", "-q", "--detach", webui);
        git(sub, "add", NESTED_PATH);
        git(sub, "commit", "-q", "-m", "bump the webui");
        String subCommit = head(sub);
        Path inUpstream = upstream.resolve("components/demo/" + SUB);
        git(inUpstream, "fetch", "-q", "origin");
        git(inUpstream, "checkout", "-q", "--detach", subCommit);
        git(upstream, "add", "components/demo/" + SUB);
        git(upstream, "commit", "-q", "-m", "bump the submodule");
        return new String[] {webui, subCommit};
    }

    /**
     * The freeze of qits-290. A release that bumps a webui moves the submodule and its webui to the
     * commits it recorded, and the release after it is followed, not refused for good.
     */
    @Test
    void aNestedBumpMovesTheNestedSubmoduleAndDoesNotFreezeTheNextRelease() throws Exception {
        Path checkedOut = addNestedSubmodules();
        String[] bumped = bumpNested();
        String released = release(VERSION);
        announced(payloadFor(VERSION));

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(released);
        assertThat(head(checkedOut)).as("the gitlink the release recorded").isEqualTo(bumped[1]);
        assertThat(head(nestedIn(checkedOut))).as("the gitlink the submodule now records").isEqualTo(bumped[0]);
        assertThat(branch(nestedIn(checkedOut))).as("detached, update = merge or not").isEqualTo("HEAD");

        out.reset();
        err.reset();
        String next = release(NEXT_VERSION);
        announced(payloadFor(NEXT_VERSION));

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(next);
        assertThat(err()).doesNotContain("has local changes");
    }

    @Test
    void anUntrackedFileInANestedSubmoduleIsNotALocalChange() throws Exception {
        Path checkedOut = addNestedSubmodules();
        String released = release(VERSION);
        announced(payloadFor(VERSION));
        Files.writeString(nestedIn(checkedOut).resolve("scratch.txt"), "nobody tracked this");

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(released);
        assertThat(Files.readString(nestedIn(checkedOut).resolve("scratch.txt"))).isEqualTo("nobody tracked this");
        assertThat(err()).doesNotContain("has local changes");
    }

    @Test
    void aTrackedChangeInANestedSubmoduleRefusesAndIsNamedFromTheRoot() throws Exception {
        Path checkedOut = addNestedSubmodules();
        release(VERSION);
        announced(payloadFor(VERSION));
        String before = head(work);
        Files.writeString(nestedIn(checkedOut).resolve("index.html"), "somebody is working in the webui");

        assertThat(run("--once")).isEqualTo(1);

        assertThat(head(work)).isEqualTo(before);
        assertThat(Files.readString(nestedIn(checkedOut).resolve("index.html")))
                .isEqualTo("somebody is working in the webui");
        assertThat(err()).contains("has local changes")
                .contains(NESTED_FROM_ROOT + " (changes in the submodule)")
                .doesNotContain("components/demo/" + SUB + " (changes in the submodule)");
    }

    @Test
    void aNestedSubmoduleCommitNoRefHoldsIsRefusedAndNamedFromTheRoot() throws Exception {
        Path checkedOut = addNestedSubmodules();
        release(VERSION);
        announced(payloadFor(VERSION));
        String before = head(work);
        Path webui = nestedIn(checkedOut);
        git(webui, "config", "user.email", "test@example.invalid");
        git(webui, "config", "user.name", "Test");
        git(webui, "checkout", "-q", "--detach");
        String orphan = commit(webui, "index.html", "committed, but on no branch");

        assertThat(run("--once")).isEqualTo(1);

        assertThat(head(work)).isEqualTo(before);
        assertThat(head(webui)).isEqualTo(orphan);
        assertThat(err()).contains("has local changes")
                .contains(NESTED_FROM_ROOT + " (a commit in the submodule that no branch or tag holds)");
    }

    /** "Already at" is never claimed while a nested submodule sits off its gitlink. */
    @Test
    void aRootAndSubmoduleAtTheReleaseWithANestedSubmoduleElsewhereIsNotAlreadyThere() throws Exception {
        Path checkedOut = addNestedSubmodules();
        String pinnedSub = head(checkedOut);
        Path webui = nestedIn(checkedOut);
        String pinnedWebui = head(webui);
        String released = release(VERSION);
        git(work, "fetch", "-q", "origin", "refs/tags/" + VERSION + ":refs/tags/" + VERSION);
        git(work, "checkout", "-q", "--detach", VERSION);
        String ahead = commit(tmp.resolve("git").resolve(PROJECT).resolve(NESTED), "index.html", "ahead");
        git(webui, "fetch", "-q", "origin");
        git(webui, "checkout", "-q", "-B", "main", "origin/main");
        assertThat(head(webui)).isEqualTo(ahead);
        announced(payloadFor(VERSION));

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(released);
        assertThat(head(checkedOut)).isEqualTo(pinnedSub);
        assertThat(head(webui)).as("back at the gitlink the submodule records").isEqualTo(pinnedWebui);
        assertThat(err()).doesNotContain("already at").contains("moved the submodules");
        assertThat(out().lines()).containsExactly(VERSION);
    }

    private String payloadFor(String version) {
        return stateChanged("repoName", REPO, "FINALIZED", version);
    }

    /**
     * The whole reason {@code submodule update} is passed {@code --checkout}. The submodule sits on
     * {@code main}, which is where a wrapper checkout leaves it, and its entry says
     * {@code update = merge}: without the flag Git merges the recorded commit into that branch and
     * leaves the submodule on it, so the tree is not the tree the release recorded.
     */
    @Test
    void aSubmoduleThatSaysUpdateMergeStillEndsDetachedAtTheGitlink() throws Exception {
        Path sub = Files.createDirectories(tmp.resolve("git").resolve(PROJECT).resolve(SUB));
        init(sub);
        String first = commit(sub, "lib.txt", "one");

        git(upstream, "submodule", "add", "--name", SUB, sub.toString(), "components/demo/" + SUB);
        // As the wrapper declares it: a relative url that resolves nowhere from this clone (so only
        // the url the command passes can work), and the update mode that would merge.
        git(upstream, "config", "-f", ".gitmodules", "submodule." + SUB + ".url", "../../nowhere/" + SUB);
        git(upstream, "config", "-f", ".gitmodules", "submodule." + SUB + ".update", "merge");
        git(upstream, "config", "-f", ".gitmodules", "submodule." + SUB + ".branch", "main");
        git(upstream, "add", "-A");
        git(upstream, "commit", "-q", "-m", "declare the submodule");

        // The checkout as a person leaves it: the submodule initialised and on main, at the pin.
        git(work, "fetch", "-q", "origin");
        git(work, "reset", "--hard", "-q", "origin/main");
        Path checkedOut = work.resolve("components/demo/" + SUB);
        git(work, "-c", "submodule." + SUB + ".url=" + sub, "submodule", "update", "--init", "--", "components/demo/" + SUB);
        git(checkedOut, "checkout", "-q", "main");
        assertThat(head(checkedOut)).isEqualTo(first);

        // The release moves the gitlink on, and main in the submodule moves with it.
        String pinned = commit(sub, "lib.txt", "two");
        Path inUpstream = upstream.resolve("components/demo/" + SUB);
        git(inUpstream, "fetch", "-q", "origin");
        git(inUpstream, "checkout", "-q", "--detach", pinned);
        git(upstream, "add", "-A");
        git(upstream, "commit", "-q", "-m", "move the gitlink on");
        String released = release(VERSION);
        announced(payload("repoName", REPO));

        assertThat(run("--once")).isZero();

        assertThat(head(work)).isEqualTo(released);
        assertThat(head(checkedOut)).as("the gitlink the release recorded").isEqualTo(pinned).isNotEqualTo(first);
        assertThat(branch(checkedOut)).as("detached, which is what --checkout does and merge does not")
                .isEqualTo("HEAD");
    }

    @Test
    void anOriginThatNamesTheRepositoryByItsIdIsRefusedUntilRepositoryIsGiven() throws Exception {
        git(work, "remote", "set-url", "origin", "http://githost.dev.invalid/git/" + PROJECT);
        git(tmp, "config", "--file", tmp.resolve("gitconfig").toString(),
                "credential.http://githost.dev.invalid.helper", "!qits git-credential");

        assertThat(run("--once")).isEqualTo(2);
        assertThat(err()).contains("--repository").contains("internal storage scheme");

        out.reset();
        err.reset();
        assertThat(run("--once", "--repository", REPO)).isZero();
        assertThat(err()).contains("nothing is released yet");
    }

    @Test
    void anOriginWhoseHostHasNoCredentialHelperIsRefusedBeforeAnythingIsFetched() throws Exception {
        git(work, "remote", "set-url", "origin", "https://githost.dev.invalid/git/" + PROJECT + "/" + REPO);

        assertThat(run("--once")).isEqualTo(2);

        assertThat(err()).contains("qits git-login").contains("githost.dev.invalid");
        assertThat(platform.requests("GET", "/events/api/events")).isEmpty();
    }

    /**
     * {@code QITS_PLATFORM} by hand and no {@code QITS_TOKEN}: refused before any git work. The
     * origin names no repository and has no helper, so reaching Git at all would fail differently.
     */
    @Test
    void inThePlatformItRefusesAtTheStartNamingTheToken() throws Exception {
        git(work, "remote", "set-url", "origin", "https://githost.dev.invalid/git/" + PROJECT);
        env.put(Mode.OVERRIDE, "true");

        assertThat(run("--once")).isEqualTo(2);

        assertThat(err()).contains(Mode.TOKEN).doesNotContain("--repository").doesNotContain("credential helper");
        assertThat(out()).isEmpty();
        assertThat(platform.requests("GET", "/events/api/events")).isEmpty();
    }

    // ---------- watching ----------

    @Test
    void aReleaseOnTheStreamIsHeldAndStopEndsTheWatchWithZero() throws Exception {
        String released = release(VERSION);
        platform.streams.add(platform.stream(true, ": open", "id:e-1", "data:" + frame("e-1", payload("repoName", REPO)),
                ""));

        CompletableFuture<Integer> run = watch();
        await(() -> fileEquals(released));
        await(() -> stopper.get() != null);
        stopper.get().run();

        assertThat(run.get(20, TimeUnit.SECONDS)).isZero();
        assertThat(branch(work)).isEqualTo("HEAD");
        assertThat(err()).contains("stopped");
    }

    @Test
    void aReleaseThatNeverReachedTheStreamIsFoundWhenItConnectsAgain() throws Exception {
        String released = release(VERSION);
        CountDownLatch drop = new CountDownLatch(1);
        platform.streams.add(exchange -> {
            exchange.getResponseHeaders().set("Content-Type", "text/event-stream");
            exchange.sendResponseHeaders(200, 0);
            OutputStream body = exchange.getResponseBody();
            body.write(": open\n".getBytes(StandardCharsets.UTF_8));
            body.flush();
            drop.await();
        });
        platform.streams.add(platform.stream(true, ": open"));
        platform.streams.add(platform.stream(true, ": open"));

        CompletableFuture<Integer> run = watch();
        // The stream is open and has nothing to say, and the release happens now: no frame for it.
        await(() -> platform.requests("GET", "/events/api/events").size() >= 2);
        announced(payload("repoName", REPO));
        drop.countDown();

        await(() -> fileEquals(released));
        await(() -> stopper.get() != null);
        stopper.get().run();

        assertThat(run.get(20, TimeUnit.SECONDS)).isZero();
        assertThat(err()).contains("connected again to");
        assertThat(time.sleeps).as("it waited through the sleeper, never in real time").isNotEmpty();
    }

    /**
     * The stream carries every release request's every state change, estate-wide. None but this
     * repository's finalization moves the checkout, and none of the others is worth a line.
     */
    @Test
    void onTheStreamOnlyThisRepositorysFinalizationIsHeldAndTheRestIsIgnoredSilently() throws Exception {
        release(VERSION);
        String next = release(NEXT_VERSION);
        platform.streams.add(platform.stream(true, ": open",
                "id:e-1", "data:" + frame("e-1", stateChanged("repoName", REPO, "RELEASED", VERSION)), "",
                "id:e-2", "data:" + frame("e-2", stateChanged("repoName", REPO, "OBSOLETE", VERSION)), "",
                "id:e-3", "data:" + frame("e-3", stateChanged("repoName", "qits-other-service", "FINALIZED", VERSION)),
                "",
                "id:e-4", "data:" + frame("e-4", stateChanged("repoName", REPO, "FINALIZED", NEXT_VERSION)), ""));

        CompletableFuture<Integer> run = watch();
        await(() -> fileEquals(next));
        await(() -> stopper.get() != null);
        stopper.get().run();

        assertThat(run.get(20, TimeUnit.SECONDS)).isZero();
        assertThat(out().lines()).as("only the finalization was held").containsExactly(NEXT_VERSION);
        assertThat(err()).doesNotContain(VERSION + " ").doesNotContain("qits-other-service")
                .doesNotContain("RELEASED").doesNotContain("OBSOLETE");
    }

    /**
     * Release requests finalize in the order they finish. A late finalization of an older release
     * must not move the checkout back; the versions are the ones that sort wrongly as text.
     */
    @Test
    void anOlderFinalizedReleaseAfterANewerOneDoesNotMoveTheCheckoutBack() throws Exception {
        String older = "2026.1020.72749";
        String newer = "2026.1020.103656";
        release(older);
        String newest = release(newer);
        platform.streams.add(platform.stream(true, ": open",
                "id:e-1", "data:" + frame("e-1", stateChanged("repoName", REPO, "FINALIZED", newer)), "",
                "id:e-2", "data:" + frame("e-2", stateChanged("repoName", REPO, "FINALIZED", older)), ""));

        CompletableFuture<Integer> run = watch();
        await(() -> err().contains("is older than"));
        await(() -> stopper.get() != null);
        stopper.get().run();

        assertThat(run.get(20, TimeUnit.SECONDS)).isZero();
        assertThat(head(work)).isEqualTo(newest);
        assertThat(out().lines()).containsExactly(newer);
    }

    // ---------- the project by its UUID or its slug (epic qits-2909) ----------

    private static final String SLUG = "qits";

    /**
     * Once: the query's projectid filter matched the project by either name, so its answer is held
     * whichever name it carries and whichever the origin uses.
     */
    @ParameterizedTest(name = "origin /git/{0}/, event names {1}")
    @CsvSource({"uuid, uuid", "uuid, slug", "slug, uuid", "slug, slug"})
    void onceHoldsTheNewestReleaseWhicheverNameTheProjectGoesBy(String origin, String event) throws Exception {
        originNamesTheProjectAs(origin.equals("slug") ? SLUG : PROJECT);
        String released = release(VERSION);
        announced(finalizedIn(event.equals("slug") ? SLUG : PROJECT, VERSION));

        assertThat(run("--once")).as(err()).isZero();

        assertThat(head(work)).isEqualTo(released);
        assertThat(out().lines()).containsExactly(VERSION);
        assertThat(platform.requests("GET", "/events/api/events").get(0).query())
                .contains("attr=projectid=" + (origin.equals("slug") ? SLUG : PROJECT));
    }

    /**
     * On the stream: a frame naming the project as the origin does is held at once; one naming it
     * the other way is read back from the query, which knows both names, and held from there.
     */
    @ParameterizedTest(name = "origin /git/{0}/, event names {1}")
    @CsvSource({"uuid, uuid", "uuid, slug", "slug, uuid", "slug, slug"})
    void aFrameNamingTheProjectEitherWayIsHeldForEitherOrigin(String origin, String event) throws Exception {
        originNamesTheProjectAs(origin.equals("slug") ? SLUG : PROJECT);
        String released = release(VERSION);
        String finalized = finalizedIn(event.equals("slug") ? SLUG : PROJECT, VERSION);
        CountDownLatch go = new CountDownLatch(1);
        platform.streams.add(heldUntil(go, "id:e-1", "data:" + frame("e-1", finalized), ""));

        CompletableFuture<Integer> run = watch();
        // The start's reconcile and the connect's have read an empty store; the release lands now,
        // stored before it is streamed.
        await(() -> platform.requests("GET", "/events/api/events").size() >= 2);
        announced(finalized);
        go.countDown();

        await(() -> fileEquals(released));
        await(() -> stopper.get() != null);
        stopper.get().run();

        assertThat(run.get(20, TimeUnit.SECONDS)).isZero();
        assertThat(out().lines()).containsExactly(VERSION);
        assertThat(platform.requests("GET", "/events/api/events"))
                .as("a frame naming the project as the origin does needs no read back")
                .hasSize(origin.equals(event) ? 2 : 3);
    }

    /**
     * A repository's name is unique only within its project. Another project's finalization of a
     * repository by this name is read back from the query, which answers this project's release,
     * and the checkout stays where it is.
     */
    @ParameterizedTest(name = "origin /git/{0}/")
    @CsvSource({"uuid", "slug"})
    void anotherProjectsRepositoryOfTheSameNameDoesNotMoveTheCheckout(String origin) throws Exception {
        originNamesTheProjectAs(origin.equals("slug") ? SLUG : PROJECT);
        String held = release(VERSION);
        release(NEXT_VERSION);
        announced(finalizedIn(PROJECT, VERSION));
        CountDownLatch go = new CountDownLatch(1);
        platform.streams.add(heldUntil(go, "id:e-2",
                "data:" + frame("e-2", finalizedIn("0d0d0d0d-0000-4000-8000-000000000009", NEXT_VERSION)), ""));

        CompletableFuture<Integer> run = watch();
        await(() -> fileEquals(held));
        await(() -> platform.requests("GET", "/events/api/events").size() >= 2);
        go.countDown();
        await(() -> platform.requests("GET", "/events/api/events").size() >= 3);
        await(() -> stopper.get() != null);
        stopper.get().run();

        assertThat(run.get(20, TimeUnit.SECONDS)).isZero();
        assertThat(head(work)).isEqualTo(held);
        assertThat(out().lines()).containsExactly(VERSION);
    }

    private boolean fileEquals(String sha) {
        try {
            return head(work).equals(sha);
        } catch (Exception notYet) {
            return false;
        }
    }
}
