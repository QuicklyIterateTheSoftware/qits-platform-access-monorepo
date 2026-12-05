package eu.wohlben.qits.cli.access.git;

import eu.wohlben.qits.cli.access.platform.CliFailure;

import java.io.IOException;
import java.io.OutputStream;
import java.io.PrintStream;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;

/**
 * Removes the Git URL rewrites an earlier CLI wrote to send workstation Git to the Go git host
 * ({@link GitSetup#leftoverRewrites}, qits-3152). Workstation Git stays on today's git host now, so
 * {@code qits git-login --configure} and {@code qits git-credential get} take them out, and nothing
 * is left behind on a device that had them. A value other than the one the CLI wrote is a person's
 * own and stays.
 * <p>
 * Only where Git already asks {@code qits git-credential} for today's git host ({@link
 * GitSetup#helped}). Reads first and writes nothing when no such line is there. TEMPORARY: removal
 * ticket qits-3168.
 */
public final class GitHostLines {

    private GitHostLines() {
    }

    /** Removes the leftover rewrites; answers the commands it ran. */
    public static List<List<String>> removeLeftovers(GitHosts hosts, Map<String, String> env)
            throws InterruptedException {
        if (!GitSetup.helped(hosts.githost(), env)) {
            return List.of();
        }
        List<List<String>> commands = new ArrayList<>();
        try {
            for (Map.Entry<String, String> line : GitSetup.leftoverRewrites(hosts).entrySet()) {
                List<String> current = GitSetup.globalValues(line.getKey(), env);
                if (current.contains(line.getValue())) {
                    commands.add(List.of("git", "config", "--global", "--fixed-value", "--unset-all",
                            line.getKey(), line.getValue()));
                }
            }
            GitSetup.configure(commands, env, new PrintStream(OutputStream.nullOutputStream()));
        } catch (IOException | CliFailure noGit) {
            return List.of();
        }
        return commands;
    }
}
