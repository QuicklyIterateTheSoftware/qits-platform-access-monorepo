package eu.wohlben.qits.cli.access.git;

import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * qits-3142: workstation Git does not follow the githost toggles, and stays on today's git host. A
 * device that an earlier CLI set up to follow them loses those URL rewrites, so nothing is left
 * behind; a rewrite with a value the CLI did not write is a person's own and stays.
 */
class GitHostsTest {

    private static final GitHosts HOSTS = new GitHosts("https://githost.qits.wohlben.eu",
            "https://githost-go.qits.wohlben.eu");
    private static final String FROM = HOSTS.githost() + "/";
    private static final String REMOTE = "https://githost.qits.wohlben.eu/git/qits/qits-ci";

    @TempDir
    Path home;

    private final Map<String, String> env = new HashMap<>();

    @BeforeEach
    void start() {
        env.put("GIT_CONFIG_GLOBAL", home.resolve("gitconfig").toString());
        env.put("GIT_CONFIG_NOSYSTEM", "1");
    }

    @Test
    void theRewritesAnEarlierCliWroteAreRemoved() throws Exception {
        Path repo = Files.createDirectories(home.resolve("repo"));
        git(repo, "init", "-q");
        git(repo, "remote", "add", "origin", REMOTE);
        GitSetup.configure(GitSetup.commands(HOSTS.githost(), "qits"), env, System.err);
        // What the CLI of qits-3152 wrote with both toggles on, and reads on while writes were off.
        git(repo, "config", "--global", "url." + HOSTS.githostGo() + "/.insteadOf", FROM);
        git(repo, "config", "--global", "url." + HOSTS.githostGo() + "/.pushInsteadOf", FROM);
        git(repo, "config", "--global", "url." + FROM + ".pushInsteadOf", FROM);
        // A person's own rewrite for the same key, with another value.
        git(repo, "config", "--global", "--add", "url." + HOSTS.githostGo() + "/.insteadOf", "https://example.org/");

        assertThat(GitHostLines.removeLeftovers(HOSTS, env)).hasSize(3);

        assertThat(git(repo, "remote", "get-url", "origin")).isEqualTo(REMOTE);
        assertThat(git(repo, "remote", "get-url", "--push", "origin")).isEqualTo(REMOTE);
        String config = Files.readString(home.resolve("gitconfig"));
        assertThat(config).doesNotContain("pushInsteadOf", "insteadOf = " + FROM).contains("https://example.org/");
        assertThat(GitHostLines.removeLeftovers(HOSTS, env)).as("nothing left to remove").isEmpty();
    }

    @Test
    void aCleanConfigIsNotTouched() throws Exception {
        GitSetup.configure(GitSetup.commands(HOSTS.githost(), "qits"), env, System.err);
        String before = Files.readString(home.resolve("gitconfig"));
        assertThat(GitHostLines.removeLeftovers(HOSTS, env)).isEmpty();
        assertThat(Files.readString(home.resolve("gitconfig"))).isEqualTo(before);
    }

    @Test
    void aGitNotSetUpForQitsIsLeftAlone() throws Exception {
        assertThat(GitHostLines.removeLeftovers(HOSTS, env)).isEmpty();
        assertThat(home.resolve("gitconfig")).doesNotExist();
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
