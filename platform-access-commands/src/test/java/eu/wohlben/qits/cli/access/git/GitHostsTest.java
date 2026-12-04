package eu.wohlben.qits.cli.access.git;

import eu.wohlben.qits.cli.access.FakeIdp;
import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.FakeTime;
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
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.time.Instant;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * qits-3152: workstation Git follows the githost toggles. The toggles are read with the person's own
 * session when the command runs; one that cannot be read is off. The rewrites send reads and pushes
 * to the Go git host, and with both toggles off the Git config holds none of them.
 */
class GitHostsTest {

    private static final Instant T0 = Instant.parse("2026-12-04T10:00:00Z");
    private static final String READS = "/toggles/api/toggle/githost-go-agent-reads/boolean";
    private static final String WRITES = "/toggles/api/toggle/githost-go-writes/boolean";
    private static final GitHosts HOSTS = new GitHosts("https://githost.qits.wohlben.eu",
            "https://githost-go.qits.wohlben.eu");
    private static final String REMOTE = "https://githost.qits.wohlben.eu/git/qits/qits-ci";
    private static final String GO_REMOTE = "https://githost-go.qits.wohlben.eu/git/qits/qits-ci";

    @TempDir
    Path home;

    private FakeIdp idp;
    private FakePlatform platform;
    private final Map<String, String> env = new HashMap<>();

    @BeforeEach
    void start() throws Exception {
        idp = new FakeIdp();
        platform = new FakePlatform();
        env.put("XDG_CONFIG_HOME", home.toString());
        env.put("QITS_TOGGLES_URL", platform.url());
        env.put("GIT_CONFIG_GLOBAL", home.resolve("gitconfig").toString());
        env.put("GIT_CONFIG_NOSYSTEM", "1");
        new SessionFile(home.resolve("qits")).write(new Session(idp.url(), "qits-cli", FakeIdp.SECRET + "access-0",
                T0.plus(Duration.ofMinutes(10)), idp.issueRefreshToken(), T0.plus(Duration.ofDays(30))));
    }

    @AfterEach
    void stop() {
        platform.close();
        idp.close();
    }

    private GitHosts.Choice choice(ByteArrayOutputStream warnings) throws Exception {
        FakeTime time = new FakeTime(T0);
        CliContext context = new CliContext(Map.copyOf(env), InputStream.nullInputStream(),
                new PrintStream(new ByteArrayOutputStream(), true, StandardCharsets.UTF_8),
                new PrintStream(new ByteArrayOutputStream(), true, StandardCharsets.UTF_8),
                time, time, TokenClient::new, stop -> { });
        return GitHosts.choice(context, new PrintStream(warnings, true, StandardCharsets.UTF_8));
    }

    @Test
    void bothTogglesOffIsToday() throws Exception {
        platform.answer("GET", READS, "false");
        platform.answer("GET", WRITES, "false");
        ByteArrayOutputStream warnings = new ByteArrayOutputStream();
        assertThat(choice(warnings)).isEqualTo(GitHosts.Choice.TODAY);
        assertThat(warnings.toString(StandardCharsets.UTF_8)).isEmpty();
        assertThat(platform.requests("GET", READS).getFirst().authorization()).isEqualTo("Bearer " + FakeIdp.SECRET + "access-0");
    }

    @Test
    void eachToggleIsReadOnItsOwn() throws Exception {
        platform.answer("GET", READS, "true");
        platform.answer("GET", WRITES, "false");
        assertThat(choice(new ByteArrayOutputStream())).isEqualTo(new GitHosts.Choice(true, false));
    }

    @Test
    void aToggleThatFailsIsOffAndSaysWhy() throws Exception {
        platform.answer("GET", READS, 500, "{\"error\":\"down\"}");
        platform.answer("GET", WRITES, "true");
        ByteArrayOutputStream warnings = new ByteArrayOutputStream();
        assertThat(choice(warnings)).isEqualTo(new GitHosts.Choice(false, true));
        assertThat(warnings.toString(StandardCharsets.UTF_8)).contains("githost-go-agent-reads")
                .doesNotContain(FakeIdp.SECRET);
    }

    @Test
    void aSlowToggleIsOff() throws Exception {
        platform.route("GET", READS, request -> {
            try {
                Thread.sleep(GitHosts.TOGGLE_TIMEOUT.toMillis() + 1_000);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
            }
            return new FakePlatform.Answer(200, "true", Map.of());
        });
        platform.answer("GET", WRITES, "false");
        assertThat(choice(new ByteArrayOutputStream())).isEqualTo(GitHosts.Choice.TODAY);
    }

    @Test
    void noTogglesAddressIsOff() throws Exception {
        env.remove("QITS_TOGGLES_URL");
        env.put("XDG_CONFIG_HOME", home.resolve("nobody").toString());
        assertThat(choice(new ByteArrayOutputStream())).isEqualTo(GitHosts.Choice.TODAY);
    }

    @Test
    void theRewritesSendReadsAndPushesWhereTheTogglesSay() throws Exception {
        Path repo = Files.createDirectories(home.resolve("repo"));
        git(repo, "init", "-q");
        git(repo, "remote", "add", "origin", REMOTE);
        GitSetup.configure(GitSetup.commands(HOSTS.githost(), "qits"), env, System.err);

        assertThat(GitHostLines.sync(HOSTS, GitHosts.Choice.TODAY, env)).as("off: nothing to write").isEmpty();
        assertThat(urls(repo)).containsExactly(REMOTE, REMOTE);

        GitHostLines.sync(HOSTS, new GitHosts.Choice(true, false), env);
        assertThat(urls(repo)).containsExactly(GO_REMOTE, REMOTE);

        GitHostLines.sync(HOSTS, new GitHosts.Choice(false, true), env);
        assertThat(urls(repo)).containsExactly(REMOTE, GO_REMOTE);

        GitHostLines.sync(HOSTS, new GitHosts.Choice(true, true), env);
        assertThat(urls(repo)).containsExactly(GO_REMOTE, GO_REMOTE);
        assertThat(GitHostLines.sync(HOSTS, new GitHosts.Choice(true, true), env)).as("in step").isEmpty();

        GitHostLines.sync(HOSTS, GitHosts.Choice.TODAY, env);
        assertThat(urls(repo)).as("flipped back").containsExactly(REMOTE, REMOTE);
        assertThat(Files.readString(home.resolve("gitconfig"))).doesNotContain("insteadOf", "githost-go");
    }

    @Test
    void aGitNotSetUpForQitsIsLeftAlone() throws Exception {
        assertThat(GitHostLines.sync(HOSTS, new GitHosts.Choice(true, true), env)).isEmpty();
        assertThat(home.resolve("gitconfig")).doesNotExist();
    }

    /** The fetch and the push URL of {@code origin}. */
    private List<String> urls(Path repo) throws Exception {
        return List.of(git(repo, "remote", "get-url", "origin"), git(repo, "remote", "get-url", "--push", "origin"));
    }

    private String git(Path repo, String... args) throws Exception {
        List<String> command = new java.util.ArrayList<>(List.of("git", "-C", repo.toString()));
        command.addAll(List.of(args));
        ProcessBuilder builder = new ProcessBuilder(command).redirectErrorStream(true);
        builder.environment().putAll(env);
        Process process = builder.start();
        String output = new String(process.getInputStream().readAllBytes(), StandardCharsets.UTF_8).strip();
        assertThat(process.waitFor()).as(output).isZero();
        return output;
    }
}
