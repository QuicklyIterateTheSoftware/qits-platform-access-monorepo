package eu.wohlben.qits.cli.access.git;

import eu.wohlben.qits.cli.access.platform.CliFailure;

import java.io.IOException;
import java.io.OutputStream;
import java.io.PrintStream;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;

/**
 * Keeps the workstation's Git URL rewrites ({@link GitSetup#rewrites}) in step with the githost
 * toggles (qits-3152, epic qits-3133): {@code qits git-login --configure} writes them, and {@code
 * qits git-credential get} repairs them each time Git asks it for a git host, so a flip, either way,
 * reaches the next Git command. Git picks the URL before it asks the helper, so the command that
 * notices a flip still runs on the host it chose.
 * <p>
 * Only where Git already asks {@code qits git-credential} for today's git host ({@link
 * GitSetup#helped}). Reads first and writes nothing when the lines are already right, so with both
 * toggles off a Git config without the lines is never touched. TEMPORARY: removal ticket qits-3168.
 */
public final class GitHostLines {

    private GitHostLines() {
    }

    /** Brings the rewrites in step with {@code choice}; answers the commands it ran. */
    public static List<List<String>> sync(GitHosts hosts, GitHosts.Choice choice, Map<String, String> env)
            throws InterruptedException {
        if (!GitSetup.helped(hosts.githost(), env)) {
            return List.of();
        }
        List<List<String>> commands = new ArrayList<>();
        try {
            for (Map.Entry<String, String> line : GitSetup.rewrites(hosts, choice).entrySet()) {
                List<String> current = GitSetup.globalValues(line.getKey(), env);
                boolean right = line.getValue() == null ? current.isEmpty() : current.equals(List.of(line.getValue()));
                if (!right) {
                    commands.add(GitSetup.setCommand(line.getKey(), line.getValue()));
                }
            }
            GitSetup.configure(commands, env, new PrintStream(OutputStream.nullOutputStream()));
        } catch (IOException | CliFailure noGit) {
            return List.of();
        }
        return commands;
    }
}
