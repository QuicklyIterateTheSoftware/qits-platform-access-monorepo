package eu.wohlben.qits.cli.access.git;

/** The platform's own hosts, which the git credential helper answers (qits-3220). */
public final class GitHosts {

    private GitHosts() {
    }

    /**
     * Whether {@code origin} is one of the platform's own hosts, judged against {@code known}, a host
     * of the platform such as the git host (qits-3220): both https, {@code known}'s host is
     * {@code <label>.qits.<domain>}, and {@code origin}'s is exactly one label of lowercase letters,
     * digits or dashes in front of that same {@code qits.<domain>}, with no port. So the git host and any
     * later rename answer, and a repository-controlled remote never does.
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
