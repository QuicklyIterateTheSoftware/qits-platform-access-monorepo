package eu.wohlben.qits.cli.access.worktree;

import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.FakeTime;
import eu.wohlben.qits.cli.access.TestCli;
import eu.wohlben.qits.cli.access.idp.TokenClient;
import eu.wohlben.qits.cli.access.platform.CliContext;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Instant;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * qits worktree (qits-2982) against real git repositories in a scratch directory, laid out the way a
 * long-running agent's container has them (a wrapper clone with a submodule, worktrees beside it),
 * and a fake platform for the item, the assignment, the deliveries and the commits it holds.
 */
class WorktreeCommandsTest {

    private static final String PROJECT = "00000000-0000-4000-8000-0000000000a1";
    private static final String TICKET = "00000000-0000-4000-8000-000000000007";
    private static final String WRAPPER_ID = "00000000-0000-4000-8000-0000000000e1";
    private static final String SERVICE_ID = "00000000-0000-4000-8000-0000000000e2";
    private static final String REQUEST = "00000000-0000-4000-8000-0000000000f1";
    private static final String SERVICE = "qits-demo-service";
    private static final String SERVICE_PATH = "components/qits-demo/qits-demo-service";
    private static final String BRANCH = "ticket/qits-7";

    @TempDir
    Path scratch;

    private FakePlatform platform;
    private Path origins;
    private Path checkout;
    private Path root;
    private final Map<String, String> env = new HashMap<>();

    record Result(int exit, String out, String err) {
    }

    @BeforeEach
    void scene() throws Exception {
        platform = new FakePlatform();
        env.put("QITS_TOKEN", "SECRET-agent-token");
        env.put("QITS_DOMAIN", "wohlben.eu");
        env.put("QITS_PROJECTS_URL", platform.url());
        env.put("QITS_GITHOST_URL", platform.url());
        env.put("QITS_RELEASE_URL", platform.url());
        env.put("QITS_WORKSPACES_URL", platform.url());
        env.put("HOME", scratch.resolve("home").toString());
        env.put("GIT_CONFIG_GLOBAL", scratch.resolve("gitconfig").toString());
        env.put("GIT_CONFIG_NOSYSTEM", "1");
        env.put("GIT_CONFIG_COUNT", "1");
        env.put("GIT_CONFIG_KEY_0", "protocol.file.allow");
        env.put("GIT_CONFIG_VALUE_0", "always");
        env.put("GIT_AUTHOR_NAME", "tests");
        env.put("GIT_AUTHOR_EMAIL", "tests@example.test");
        env.put("GIT_COMMITTER_NAME", "tests");
        env.put("GIT_COMMITTER_EMAIL", "tests@example.test");
        Files.writeString(scratch.resolve("gitconfig"), "");

        origins = scratch.resolve("origins");
        Files.createDirectories(origins);
        git(origins, "init", "-q", "-b", "main", SERVICE);
        commit(origins.resolve(SERVICE), "Service.java", "one");
        git(origins, "init", "-q", "-b", "main", "qits-qits");
        commit(origins.resolve("qits-qits"), "README.md", "one");
        git(origins.resolve("qits-qits"), "submodule", "add", "-q", "--name", SERVICE, "../" + SERVICE, SERVICE_PATH);
        git(origins.resolve("qits-qits"), "commit", "-qm", "declare the service");

        Path workspace = scratch.resolve("workspace");
        Files.createDirectories(workspace);
        git(workspace, "clone", "-q", origins.resolve("qits-qits").toString(), "qits-qits");
        checkout = workspace.resolve("qits-qits");
        git(checkout, "submodule", "update", "-q", "--init");
        root = workspace.resolve("worktrees");
        env.put("QITS_WORKTREE_CHECKOUT", checkout.toString());

        platform.answer("GET", "/workspaces/api/agents/me",
                "{\"id\":\"00000000-0000-4000-8000-0000000000a1\",\"kind\":\"STANDING\","
                        + "\"project\":\"qits\",\"projectId\":\"" + PROJECT
                        + "\",\"name\":\"developer\",\"workId\":null}");
        platform.answer("GET", "/githost/api/projects/" + PROJECT + "/repositories", """
                {"entries":[{"repository":{"id":"%s","name":"qits-qits"}},
                            {"repository":{"id":"%s","name":"%s"}}]}
                """.formatted(WRAPPER_ID, SERVICE_ID, SERVICE));
        item("TICKET", "IMPLEMENTING", null);
        platform.route("PATCH", "/projects/api/work/" + TICKET, request -> new FakePlatform.Answer(200,
                ticket("TICKET", "IMPLEMENTING", "developer"), Map.of()));
        deliveries("");
        for (String id : List.of(WRAPPER_ID, SERVICE_ID)) {
            platform.answer("GET", "/githost/api/repositories/" + id + "/branches",
                    "{\"branches\":[{\"name\":\"main\"}]}");
        }
    }

    @AfterEach
    void stop() {
        platform.close();
    }

    // --- take ---

    @Test
    void takeAssignsTheItemThenMakesTheWrapperAndItsRepositoryWorktreesAndTheMavenRepository() throws Exception {
        Result r = run("worktree", "take", "qits-7");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("PATCH", "/projects/api/work/" + TICKET)).singleElement()
                .satisfies(patch -> assertThat(patch.body()).isEqualTo("{\"assignee\":\"developer\"}"));
        Path wrapper = root.resolve("qits-7/qits-qits");
        Path service = root.resolve("qits-7/" + SERVICE);
        assertThat(r.out()).contains("assignee  qits-7 is now assigned to developer")
                .contains("worktree  qits-qits  " + wrapper + "  created on " + BRANCH + " from origin/main")
                .contains("worktree  " + SERVICE + "  " + service + "  created on " + BRANCH + " from origin/main")
                .contains("maven     -Dmaven.repo.local=" + root.resolve("qits-7/.m2/repository"));
        assertThat(git(wrapper, "symbolic-ref", "--short", "HEAD")).isEqualTo(BRANCH);
        assertThat(git(service, "symbolic-ref", "--short", "HEAD")).isEqualTo(BRANCH);
        assertThat(git(service, "rev-parse", "HEAD")).isEqualTo(git(origins.resolve(SERVICE), "rev-parse", "main"));
        // Made through the submodule's own clone, not a clone of its own.
        assertThat(git(checkout.resolve(SERVICE_PATH), "worktree", "list")).contains(service.toString());
        assertThat(root.resolve("qits-7/.m2/repository")).isDirectory();
        // The checkout's working tree is untouched.
        assertThat(git(checkout, "status", "--porcelain", "--ignore-submodules=none")).isEmpty();
    }

    @Test
    void takingTwiceReusesTheWorktreesAndDoesNotAssignAgain() throws Exception {
        assertThat(run("worktree", "take", "qits-7").exit()).isZero();
        item("TICKET", "IMPLEMENTING", "developer");

        Result again = run("worktree", "take", "qits-7");

        assertThat(again.exit()).as(again.err()).isZero();
        assertThat(platform.requests("PATCH", "/projects/api/work/" + TICKET)).hasSize(1);
        assertThat(again.out()).contains("qits-7 is already assigned to developer")
                .contains("qits-qits  " + root.resolve("qits-7/qits-qits") + "  reused, on " + BRANCH)
                .contains(SERVICE + "  " + root.resolve("qits-7/" + SERVICE) + "  reused, on " + BRANCH);
    }

    @Test
    void anItemSomebodyElseHoldsIsRefusedBeforeAnythingIsMade() {
        item("TICKET", "REFINED", "alice");

        Result r = run("worktree", "take", "qits-7");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("qits-7 is assigned to alice, not to developer");
        assertThat(platform.requests("PATCH", "/projects/api/work/" + TICKET)).isEmpty();
        assertThat(root).doesNotExist();
    }

    @Test
    void anEpicIsWorkedOnItsEpicBranchAndATaskIsRefused() throws Exception {
        item("EPIC", "IMPLEMENTING", "developer");
        Result epic = run("worktree", "create", "qits-7");
        assertThat(epic.exit()).as(epic.err()).isZero();
        assertThat(git(root.resolve("qits-7/qits-qits"), "symbolic-ref", "--short", "HEAD")).isEqualTo("epic/qits-7");

        item("TASK", "IMPLEMENTING", "developer");
        Result task = run("worktree", "create", "qits-7");
        assertThat(task.exit()).isEqualTo(2);
        assertThat(task.err()).contains("only a ticket or an epic has a branch of its own");
    }

    @Test
    void aBranchAlreadyOnOriginIsTrackedRatherThanStartedAgain() throws Exception {
        Path service = origins.resolve(SERVICE);
        git(service, "switch", "-q", "-c", BRANCH);
        commit(service, "Service.java", "on the branch");
        String tip = git(service, "rev-parse", "HEAD");
        git(service, "switch", "-q", "main");

        Result r = run("worktree", "create", "qits-7", "--repo", SERVICE);

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("created on " + BRANCH + " from origin/" + BRANCH);
        assertThat(git(root.resolve("qits-7/" + SERVICE), "rev-parse", "HEAD")).isEqualTo(tip);
    }

    @Test
    void aRepositoryTheWrapperDoesNotDeclareIsNamedAndTheOthersAreStillMade() {
        Result r = run("worktree", "create", "qits-7", "--repo", "qits-nowhere-service");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.out()).contains("qits-nowhere-service").contains("declares no submodule qits-nowhere-service")
                .contains("qits-qits  " + root.resolve("qits-7/qits-qits") + "  created");
        assertThat(r.err()).contains("One step failed");
    }

    // --- the off switch ---

    @Test
    void theOffSwitchRefusesEveryCommandAndNamesTheVariable() {
        env.put("QITS_WORKTREE_COMMANDS", "false");
        for (String[] args : List.of(new String[] {"worktree", "take", "qits-7"},
                new String[] {"worktree", "create", "qits-7"}, new String[] {"worktree", "remove", "qits-7"},
                new String[] {"worktree", "finish", "qits-7"}, new String[] {"worktree", "show", "qits-7"},
                new String[] {"worktree", "drop-artifact", "qits-7", "a:b"})) {
            Result r = run(args);
            assertThat(r.exit()).as(String.join(" ", args)).isEqualTo(2);
            assertThat(r.err()).contains("QITS_WORKTREE_COMMANDS=false");
        }
        assertThat(platform.requests).isEmpty();
        assertThat(root).doesNotExist();
    }

    @Test
    void anythingButAnOffWordLeavesTheGroupOn() {
        env.put("QITS_WORKTREE_COMMANDS", "true");
        assertThat(run("worktree", "show", "qits-7").exit()).isZero();
    }

    // --- finish ---

    @Test
    void finishRefusesWhileAWorktreeHasChangesOrUnpushedCommitsOrTheItemIsNotResolved() throws Exception {
        assertThat(run("worktree", "take", "qits-7").exit()).isZero();
        Path service = root.resolve("qits-7/" + SERVICE);
        commit(service, "Service.java", "not pushed");
        Files.writeString(root.resolve("qits-7/qits-qits/README.md"), "edited");

        Result r = run("worktree", "finish", "qits-7");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("Not finished, nothing was removed")
                .contains("qits-7 is IMPLEMENTING, not VERIFIED, DONE or DROPPED")
                .contains("qits-qits: uncommitted changes or untracked files: README.md")
                .contains(SERVICE + ": 1 commit(s) the platform does not hold on " + BRANCH);
        assertThat(service).isDirectory();
        assertThat(root.resolve("qits-7/qits-qits")).isDirectory();
    }

    @Test
    void finishRefusesWhileARepositoryOfTheBranchIsNotLive() throws Exception {
        assertThat(run("worktree", "take", "qits-7").exit()).isZero();
        item("TICKET", "VERIFIED", "developer");
        deliveries(delivery(SERVICE, SERVICE_ID, "RELEASED"));

        Result r = run("worktree", "finish", "qits-7");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains(BRANCH + " is RELEASED in " + SERVICE + " (qits-demo-service-rr-3), not LIVE");
        assertThat(root.resolve("qits-7/" + SERVICE)).isDirectory();
    }

    @Test
    void anEarlierWithdrawnDeliveryGivesWayToALaterLiveOne() throws Exception {
        assertThat(run("worktree", "take", "qits-7").exit()).isZero();
        item("TICKET", "VERIFIED", "developer");
        deliveries(delivery(SERVICE, SERVICE_ID, "LIVE", "qits-demo-service-rr-9", "2026-12-12T10:00:00Z") + ","
                + delivery(SERVICE, SERVICE_ID, "WITHDRAWN", "qits-demo-service-rr-3", "2026-12-11T10:00:00Z"));

        Result r = run("worktree", "finish", "qits-7");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(root.resolve("qits-7")).doesNotExist();
    }

    @Test
    void anEarlierMovedDeliveryGivesWayToALaterLiveOne() throws Exception {
        assertThat(run("worktree", "take", "qits-7").exit()).isZero();
        item("TICKET", "VERIFIED", "developer");
        deliveries(delivery(SERVICE, SERVICE_ID, "MOVED", "qits-demo-service-rr-3", "2026-12-11T10:00:00Z") + ","
                + delivery(SERVICE, SERVICE_ID, "LIVE", "qits-demo-service-rr-4", "2026-12-11T12:00:00.5Z"));

        Result r = run("worktree", "finish", "qits-7");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(root.resolve("qits-7")).doesNotExist();
    }

    @Test
    void aWithdrawnBranchWhoseWorkIsOnMainAndWhoseRemoteIsGoneFinishes() throws Exception {
        assertThat(run("worktree", "take", "qits-7").exit()).isZero();
        item("TICKET", "VERIFIED", "developer");
        // Withdrawn in the service, and in a retired repository the project no longer lists and nobody
        // has a worktree of: the branch is gone from both (branches answers only main).
        String retiredId = "00000000-0000-4000-8000-0000000000e9";
        platform.answer("GET", "/githost/api/repositories/" + retiredId + "/branches",
                "{\"branches\":[{\"name\":\"main\"}]}");
        deliveries(delivery("qits-retired-service", retiredId, "WITHDRAWN") + ","
                + delivery(SERVICE, SERVICE_ID, "WITHDRAWN"));

        Result r = run("worktree", "finish", "qits-7");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(root.resolve("qits-7")).doesNotExist();
    }

    @Test
    void aWithdrawnBranchWithCommitsMainLacksIsRefused() throws Exception {
        assertThat(run("worktree", "take", "qits-7").exit()).isZero();
        Path service = root.resolve("qits-7/" + SERVICE);
        commit(service, "Service.java", "withdrawn, never released");
        String head = git(service, "rev-parse", "HEAD");
        item("TICKET", "VERIFIED", "developer");
        // The withdrawn request held the commit, so it is pushed, but main never got it.
        deliveries(delivery(SERVICE, SERVICE_ID, "WITHDRAWN"));
        platform.answer("GET", "/release/api/repositories/" + SERVICE_ID + "/release-requests/" + REQUEST + "/commits",
                "{\"commits\":[{\"hash\":\"" + head + "\"}]}");

        Result r = run("worktree", "finish", "qits-7");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains(BRANCH + " is WITHDRAWN in " + SERVICE + " (qits-demo-service-rr-3), not LIVE, "
                + "and the worktree has 1 commit(s) main lacks: " + head.substring(0, 8));
        assertThat(service).isDirectory();
    }

    @Test
    void aMovedBranchThatStillHoldsCommitsOnTheGitHostIsRefused() throws Exception {
        assertThat(run("worktree", "take", "qits-7").exit()).isZero();
        item("TICKET", "VERIFIED", "developer");
        // Nothing local, but the branch on the git host carries a commit main lacks.
        deliveries(delivery(SERVICE, SERVICE_ID, "MOVED"));
        platform.answer("GET", "/githost/api/repositories/" + SERVICE_ID + "/branches",
                "{\"branches\":[{\"name\":\"main\"},{\"name\":\"" + BRANCH + "\"}]}");
        platform.answer("GET", "/githost/api/repositories/" + SERVICE_ID + "/commits",
                "{\"commits\":[{\"hash\":\"0123456789abcdef\"}]}");

        Result r = run("worktree", "finish", "qits-7");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains(BRANCH + " is MOVED in " + SERVICE + " (qits-demo-service-rr-3), not LIVE, "
                + "and the branch still holds 1 commit(s) main lacks: 01234567");
        assertThat(root.resolve("qits-7/" + SERVICE)).isDirectory();
    }

    @Test
    void finishRemovesEveryWorktreeAndTheMavenRepositoryOnceTheReleasedCommitsAreLive() throws Exception {
        assertThat(run("worktree", "take", "qits-7").exit()).isZero();
        Path service = root.resolve("qits-7/" + SERVICE);
        commit(service, "Service.java", "released");
        String head = git(service, "rev-parse", "HEAD");
        item("TICKET", "VERIFIED", "developer");
        // The release deleted the branch (branches answers only main): what it carried is what counts.
        deliveries(delivery(SERVICE, SERVICE_ID, "LIVE"));
        platform.answer("GET", "/release/api/repositories/" + SERVICE_ID + "/release-requests/" + REQUEST + "/commits",
                "{\"commits\":[{\"hash\":\"" + head + "\"}]}");

        Result r = run("worktree", "finish", "qits-7");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains(SERVICE + "  " + service + "  removed")
                .contains("qits-qits  " + root.resolve("qits-7/qits-qits") + "  removed")
                .contains("maven     removed " + root.resolve("qits-7/.m2"));
        assertThat(root.resolve("qits-7")).doesNotExist();
        assertThat(git(checkout.resolve(SERVICE_PATH), "worktree", "list")).doesNotContain(service.toString());
        assertThat(git(checkout, "worktree", "list")).doesNotContain("qits-7");
        // The branch stays: removing a worktree loses no commit.
        assertThat(git(checkout.resolve(SERVICE_PATH), "rev-parse", BRANCH)).isEqualTo(head);
    }

    @Test
    void finishTakesTheBranchThePlatformHoldsAsPushed() throws Exception {
        assertThat(run("worktree", "take", "qits-7").exit()).isZero();
        Path service = root.resolve("qits-7/" + SERVICE);
        commit(service, "Service.java", "pushed");
        String head = git(service, "rev-parse", "HEAD");
        item("TICKET", "DROPPED", "developer");
        platform.answer("GET", "/githost/api/repositories/" + SERVICE_ID + "/branches",
                "{\"branches\":[{\"name\":\"main\"},{\"name\":\"" + BRANCH + "\"}]}");
        platform.answer("GET", "/githost/api/repositories/" + SERVICE_ID + "/commits",
                "{\"commits\":[{\"hash\":\"" + head + "\"}]}");

        Result r = run("worktree", "finish", "qits-7");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(platform.requests("GET", "/githost/api/repositories/" + SERVICE_ID + "/commits").getFirst().query())
                .isEqualTo("branch=ticket%2Fqits-7");
        assertThat(root.resolve("qits-7")).doesNotExist();
    }

    // --- remove, show, drop-artifact ---

    @Test
    void removeGoesThroughTheCloneAndGitRefusesAWorktreeWithChanges() throws Exception {
        assertThat(run("worktree", "take", "qits-7").exit()).isZero();
        Files.writeString(root.resolve("qits-7/qits-qits/new.txt"), "untracked");
        int before = platform.requests.size();

        Result r = run("worktree", "remove", "qits-7");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.out()).contains(SERVICE + "  " + root.resolve("qits-7/" + SERVICE) + "  removed")
                .contains("qits-qits  " + root.resolve("qits-7/qits-qits") + "  failed:");
        assertThat(root.resolve("qits-7/qits-qits")).isDirectory();
        assertThat(root.resolve("qits-7/.m2/repository")).isDirectory();
        assertThat(platform.requests).hasSize(before);
    }

    @Test
    void showPrintsEachWorktreeAndTheMavenFlags() throws Exception {
        assertThat(run("worktree", "take", "qits-7").exit()).isZero();
        String head = git(root.resolve("qits-7/qits-qits"), "rev-parse", "HEAD").substring(0, 8);

        Result r = run("worktree", "show", "qits-7");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("worktree  qits-qits  " + root.resolve("qits-7/qits-qits") + "  " + BRANCH
                        + " at " + head)
                .contains("maven     -Dmaven.repo.local=" + root.resolve("qits-7/.m2/repository"));
    }

    @Test
    void theMavenTailIsTheSharedRepositoryWhenThereIsOne() throws Exception {
        Path shared = scratch.resolve("home/.m2/repository");
        Files.createDirectories(shared);

        Result r = run("worktree", "take", "qits-7");

        assertThat(r.out()).contains("-Dmaven.repo.local.tail=" + shared);
        assertThat(shared.toFile().list()).isEmpty();
    }

    @Test
    void dropArtifactDeletesOneVersionOrEveryVersionFromTheItemsRepositoryOnly() throws Exception {
        Path artifact = root.resolve("qits-7/.m2/repository/eu/wohlben/qits/qits-agents-contract");
        Files.createDirectories(artifact.resolve("2026.1130.222625"));
        Files.writeString(artifact.resolve("2026.1130.222625/a.jar"), "jar");
        Files.createDirectories(artifact.resolve("2026.1201.1"));

        Result one = run("worktree", "drop-artifact", "qits-7", "eu.wohlben.qits:qits-agents-contract:2026.1130.222625");
        assertThat(one.exit()).as(one.err()).isZero();
        assertThat(one.out()).contains("dropped " + artifact.resolve("2026.1130.222625"));
        assertThat(artifact.resolve("2026.1130.222625")).doesNotExist();
        assertThat(artifact.resolve("2026.1201.1")).isDirectory();

        Result again = run("worktree", "drop-artifact", "qits-7", "eu.wohlben.qits:qits-agents-contract:2026.1130.222625");
        assertThat(again.exit()).isZero();
        assertThat(again.out()).contains("nothing to drop");

        assertThat(run("worktree", "drop-artifact", "qits-7", "eu.wohlben.qits:qits-agents-contract").exit()).isZero();
        assertThat(artifact).doesNotExist();

        for (String bad : List.of("..:x", "a", "a:b:c:d", "a/b:c")) {
            assertThat(run("worktree", "drop-artifact", "qits-7", bad).exit()).as(bad).isEqualTo(2);
        }
        assertThat(run("worktree", "drop-artifact", "../x", "a:b").exit()).isEqualTo(2);
    }

    // --- the fakes ---

    private void item(String archetype, String status, String assignee) {
        String row = ticket(archetype, status, assignee);
        platform.answer("GET", "/projects/api/work/qits-7", row);
        platform.answer("GET", "/projects/api/work/" + TICKET, row);
    }

    private static String ticket(String archetype, String status, String assignee) {
        return """
                {"id":"%s","archetype":"%s","projectId":"%s","number":7,"qualifiedId":"qits-7","title":"t",
                 "status":"%s","assignee":%s,"repositoryId":"%s"}
                """.formatted(TICKET, archetype, PROJECT, status, assignee == null ? "null" : "\"" + assignee + "\"",
                SERVICE_ID);
    }

    // --- Layout ---

    @Test
    void layoutUsesWorktreeWrapperOverCheckoutBasenameAndFallsBackToLegacyEnv() throws Exception {
        Path ws = scratch.resolve("layout-ws");
        Path base = ws.resolve("base");
        Files.createDirectories(base.resolve(".git"));

        Layout withWrapper = Layout.of(null, Map.of(
                "QITS_WORKTREE_CHECKOUT", base.toString(),
                "QITS_WORKTREE_WRAPPER", "qits-qits"));
        assertThat(withWrapper.checkout).isEqualTo(base.toAbsolutePath().normalize());
        assertThat(withWrapper.wrapper).isEqualTo("qits-qits");
        assertThat(withWrapper.root).isEqualTo(ws.resolve("worktrees").toAbsolutePath().normalize());

        Layout withLegacy = Layout.of(null, Map.of(
                "QITS_WORKTREE_CHECKOUT", base.toString(),
                "QITS_AGENTS_DAEMON_WRAPPER", "qits-qits"));
        assertThat(withLegacy.wrapper).isEqualTo("qits-qits");
        assertThat(withLegacy.root).isEqualTo(ws.resolve("worktrees").toAbsolutePath().normalize());

        Layout preferred = Layout.of(null, Map.of(
                "QITS_WORKTREE_CHECKOUT", base.toString(),
                "QITS_WORKTREE_WRAPPER", "qits-new",
                "QITS_AGENTS_DAEMON_WRAPPER", "qits-old"));
        assertThat(preferred.wrapper).isEqualTo("qits-new");

        Layout fromDir = Layout.of(null, Map.of("QITS_WORKTREE_CHECKOUT", checkout.toString()));
        assertThat(fromDir.wrapper).isEqualTo("qits-qits");
    }

    private void deliveries(String rows) {
        platform.answer("GET", "/release/api/branch-deliveries",
                "{\"branch\":\"" + BRANCH + "\",\"deliveries\":[" + rows + "]}");
    }

    private static String delivery(String repository, String repoId, String step) {
        return delivery(repository, repoId, step, repository + "-rr-3", "2026-12-06T09:00:00Z");
    }

    private static String delivery(String repository, String repoId, String step, String qualifiedId,
                                   String changedAt) {
        return """
                {"projectId":"%s","repoId":"%s","repository":"%s","step":"%s","requestId":"%s",
                 "qualifiedId":"%s","version":"2026.1206.1","changedAt":"%s"}
                """.formatted(PROJECT, repoId, repository, step, REQUEST, qualifiedId, changedAt);
    }

    private void commit(Path repo, String file, String text) throws Exception {
        Files.writeString(repo.resolve(file), text);
        git(repo, "add", file);
        git(repo, "commit", "-qm", file + ": " + text);
    }

    private String git(Path dir, String... args) throws IOException, InterruptedException {
        List<String> argv = new ArrayList<>(List.of("git", "-C", dir.toString()));
        argv.addAll(List.of(args));
        ProcessBuilder builder = new ProcessBuilder(argv).redirectErrorStream(true);
        builder.environment().putAll(env);
        Process process = builder.start();
        String out = new String(process.getInputStream().readAllBytes(), StandardCharsets.UTF_8);
        if (process.waitFor() != 0) {
            throw new IllegalStateException(String.join(" ", argv) + ": " + out);
        }
        return out.strip();
    }

    private Result run(String... args) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        FakeTime time = new FakeTime(Instant.parse("2026-12-06T10:00:00Z"));
        CliContext context = new CliContext(Map.copyOf(env), InputStream.nullInputStream(),
                new PrintStream(out, true, StandardCharsets.UTF_8), new PrintStream(err, true, StandardCharsets.UTF_8),
                time, time, TokenClient::new, stop -> { });
        int exit = TestCli.execute(context, args);
        String said = out.toString(StandardCharsets.UTF_8) + err.toString(StandardCharsets.UTF_8);
        assertThat(said).doesNotContain("SECRET");
        return new Result(exit, out.toString(StandardCharsets.UTF_8), err.toString(StandardCharsets.UTF_8));
    }
}
