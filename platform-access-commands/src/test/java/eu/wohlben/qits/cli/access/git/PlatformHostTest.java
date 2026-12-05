package eu.wohlben.qits.cli.access.git;

import org.junit.jupiter.api.Test;

import static org.assertj.core.api.Assertions.assertThat;

/** qits-3220: which origins count as the platform's own hosts, judged against the git host. */
class PlatformHostTest {

    private static final String GITHOST = "https://githost.qits.wohlben.eu";

    @Test
    void oneLabelInFrontOfTheSameQitsDomainIsThePlatform() {
        assertThat(GitHosts.platformHost(GITHOST, "https://githost.qits.wohlben.eu")).isTrue();
        assertThat(GitHosts.platformHost(GITHOST, "https://githost-go.qits.wohlben.eu")).isTrue();
        assertThat(GitHosts.platformHost(GITHOST, "https://g1.qits.wohlben.eu")).isTrue();
    }

    @Test
    void anythingElseIsNot() {
        assertThat(GitHosts.platformHost(GITHOST, "https://a.b.qits.wohlben.eu")).isFalse();
        assertThat(GitHosts.platformHost(GITHOST, "https://qits.wohlben.eu")).isFalse();
        assertThat(GitHosts.platformHost(GITHOST, "https://githost.qits.wohlben.eu.evil.com")).isFalse();
        assertThat(GitHosts.platformHost(GITHOST, "https://githost.qits.example.org")).isFalse();
        assertThat(GitHosts.platformHost(GITHOST, "https://githost-go.qits.wohlben.eu:8443")).isFalse();
        assertThat(GitHosts.platformHost(GITHOST, "http://githost-go.qits.wohlben.eu")).isFalse();
        assertThat(GitHosts.platformHost(GITHOST, "https://GITHOST.qits.wohlben.eu")).isFalse();
        assertThat(GitHosts.platformHost(GITHOST, "https://evilqits.wohlben.eu")).isFalse();
        assertThat(GitHosts.platformHost("https://githost.dev.internal:8080", "https://x.dev.internal:8080")).isFalse();
        assertThat(GitHosts.platformHost("https://localhost", "https://x.localhost")).isFalse();
    }
}
