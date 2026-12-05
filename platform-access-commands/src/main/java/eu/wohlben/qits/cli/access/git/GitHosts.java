package eu.wohlben.qits.cli.access.git;

import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;

import java.util.List;
import java.util.Map;

/**
 * The two git hosts while both run (epic qits-3133): today's ({@code githost}) and the Go one
 * ({@code githost-go}), as Git origins. The sign-in of {@code qits git-login} is stored for today's
 * origin; the same token answers both, because both accept the same bearers. Workstation Git does
 * not follow the githost toggles: it stays on today's host, which the Go service takes over at the
 * cutover (qits-3154); the sync keeps both hosts equal until then. {@code qits git-login} sets the
 * credential helper for both origins so either answers without a prompt.
 * <p>
 * TEMPORARY: the Go host and this class go at the cutover, removal ticket qits-3168.
 */
public record GitHosts(String githost, String githostGo) {

    /** Both origins, derived as {@link PlatformUrls#gitHost} derives today's. */
    public static GitHosts of(Map<String, String> env, String idpUrl) throws CliFailure {
        return new GitHosts(GitOrigin.normalize(PlatformUrls.gitHost(null, env, idpUrl)),
                GitOrigin.normalize(PlatformUrls.gitHostGo(null, env, idpUrl)));
    }

    /**
     * Today's origin, and the Go one when it can be derived too (a {@code QITS_GIT_HOST_URL} with an
     * idp that names no Go host gives today's alone). Throws when today's cannot be.
     */
    public static List<String> originsOf(Map<String, String> env, String idpUrl) throws CliFailure {
        String githost = GitOrigin.normalize(PlatformUrls.gitHost(null, env, idpUrl));
        try {
            return List.of(githost, GitOrigin.normalize(PlatformUrls.gitHostGo(null, env, idpUrl)));
        } catch (CliFailure | IllegalArgumentException noGoHost) {
            return List.of(githost);
        }
    }

    /** Both origins, today's first. */
    public List<String> origins() {
        return List.of(githost, githostGo);
    }

    /**
     * Whether {@code origin} is one of the platform's own hosts, judged against {@code known}, a host
     * of the platform such as the git host (qits-3220): both https, {@code known}'s host is
     * {@code <label>.qits.<domain>}, and {@code origin}'s is exactly one label of lowercase letters,
     * digits or dashes in front of that same {@code qits.<domain>}, with no port. So the git hosts of
     * the move (githost, githost-go) and any later rename answer, and a repository-controlled remote
     * never does.
     */
    public static boolean platformHost(String known, String origin) {
        String prefix = "https://";
        if (known == null || origin == null || !known.startsWith(prefix) || !origin.startsWith(prefix)) {
            return false;
        }
        String knownHost = known.substring(prefix.length());
        String host = origin.substring(prefix.length());
        int dot = knownHost.indexOf('.');
        if (dot <= 0) {
            return false;
        }
        String suffix = knownHost.substring(dot + 1);
        if (!suffix.startsWith("qits.") || suffix.length() <= "qits.".length() || suffix.contains(":")
                || !host.endsWith("." + suffix)) {
            return false;
        }
        String label = host.substring(0, host.length() - suffix.length() - 1);
        return label.matches("[a-z0-9-]+");
    }
}
