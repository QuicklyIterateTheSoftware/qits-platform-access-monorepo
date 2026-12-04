package eu.wohlben.qits.cli.access.networkaccess;

import eu.wohlben.qits.cli.access.daemon.SessionTick;
import eu.wohlben.qits.cli.access.git.GitCompanionLine;
import eu.wohlben.qits.cli.access.git.GitHosts;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.session.Session;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.NoSuchFileException;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;

/**
 * {@code qits session-daemon}'s eye on the network-access companion (qits-2743): it keeps the git
 * host's Git proxy line ({@link GitCompanionLine}) in step with the companion for as long as the
 * daemon runs, so no person has to.
 * <p>
 * It syncs the line at the daemon's start, whenever {@code access.json} changes ({@code up} wrote
 * a proxy, {@code down} dropped it, {@code --revoke} deleted the file), and each time the companion
 * answers healthy again after it did not: a reconnect, which also puts back a line somebody removed.
 * Between those it does nothing but read {@code access.json} and, while that names a proxy, ask the
 * companion's {@code /healthz} on loopback. The line follows {@code access.json}, not health: a
 * companion that is down for a moment keeps it, one taken down for good loses it.
 * <p>
 * The daemon runs as the person, so {@code --global} is the person's Git config. A missing git is
 * said once, not every look.
 * <p>
 * npm and Maven follow the same file (qits-2810): whenever {@code access.json} reads differently
 * from the last look, the start included, the {@link Follower} rewrites the registry blocks, which
 * name the companion exactly while the file names a proxy. They follow the file only, never health:
 * their proxy line is right or wrong by {@code access.json} alone.
 */
public final class CompanionGitWatch implements SessionTick {

    /** Whether the companion at {@code proxy} answers healthy. Replaced by tests. */
    interface Health {
        boolean healthy(String proxy) throws InterruptedException;
    }

    /**
     * What else follows {@code access.json}: the registry blocks of {@code qits registry-login}.
     * Returns a line for the daemon's log, or null for nothing to say.
     */
    public interface Follower {
        Follower NONE = session -> null;

        String accessChanged(Session session) throws Exception;
    }

    private final Path directory;
    private final Map<String, String> env;
    private final Follower follower;
    private final Health health;

    private boolean started;
    private String seenState;
    private boolean wasHealthy;
    private boolean warnedNoGit;
    private String followedState;

    public CompanionGitWatch(Path directory, Map<String, String> env, Follower follower) {
        this(directory, env, follower,
                proxy -> CompanionHealth.ask(proxy).map(CompanionHealth.Answer::healthy).orElse(false));
    }

    CompanionGitWatch(Path directory, Map<String, String> env, Follower follower, Health health) {
        this.directory = directory;
        this.env = env;
        this.follower = follower;
        this.health = health;
    }

    @Override
    public List<String> tick(Session session) throws InterruptedException {
        String state = raw();
        List<String> lines = new ArrayList<>();
        if (!state.equals(followedState)) {
            // Once per change, failed or not: the next token refresh writes the blocks again anyway.
            followedState = state;
            try {
                String said = follower.accessChanged(session);
                if (said != null) {
                    lines.add(said);
                }
            } catch (InterruptedException interrupted) {
                throw interrupted;
            } catch (Exception failed) {
                lines.add("warning: could not bring the registry logins in step with the companion: "
                        + SafeText.line(String.valueOf(failed.getMessage())));
            }
        }
        lines.addAll(git(session, state));
        return lines;
    }

    /** The git host's line: at the start, on an {@code access.json} change and on a reconnect. */
    private List<String> git(Session session, String state) throws InterruptedException {
        String proxy = AccessState.readQuietly(directory).map(AccessState::proxy)
                .filter(value -> !value.isBlank()).orElse(null);
        boolean healthy = proxy != null && health.healthy(proxy);
        boolean reconnected = healthy && !wasHealthy;
        boolean changed = !state.equals(seenState);
        wasHealthy = healthy;
        if (started && !changed && !reconnected) {
            return List.of();
        }
        List<String> origins;
        try {
            // Both git hosts while both run (qits-3152); each only where Git asks qits for it.
            origins = GitHosts.originsOf(env, session.idpUrl());
        } catch (CliFailure | IllegalArgumentException noGitHost) {
            // Looked again next time: the session or QITS_GIT_HOST_URL may name it then.
            return List.of();
        }
        started = true;
        seenState = state;
        List<String> lines = new ArrayList<>();
        for (String origin : origins) {
            GitCompanionLine.Result result = GitCompanionLine.sync(origin, proxy, env);
            if (result.change() == GitCompanionLine.Change.NO_GIT) {
                // No git is the same for every host: said once, and not again until git is back.
                if (!warnedNoGit) {
                    result.line(proxy).ifPresent(lines::add);
                    warnedNoGit = true;
                }
                return lines;
            }
            result.line(proxy).ifPresent(lines::add);
        }
        warnedNoGit = false;
        return lines;
    }

    /** access.json as it is on disk, or empty when there is none. */
    private String raw() {
        try {
            return Files.readString(directory.resolve(AccessState.FILE_NAME), StandardCharsets.UTF_8);
        } catch (NoSuchFileException absent) {
            return "";
        } catch (IOException | RuntimeException unreadable) {
            return "?";
        }
    }
}
