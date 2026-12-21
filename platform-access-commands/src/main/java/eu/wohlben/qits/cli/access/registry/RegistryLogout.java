package eu.wohlben.qits.cli.access.registry;

import eu.wohlben.qits.cli.access.daemon.DaemonProbe;
import eu.wohlben.qits.cli.access.git.GitSetup;
import eu.wohlben.qits.cli.access.session.ExclusiveLock;
import eu.wohlben.qits.cli.access.session.PrivateFiles;
import eu.wohlben.qits.cli.access.session.SessionFile;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.NoSuchFileException;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.function.UnaryOperator;

/**
 * What {@code qits offboarding} undoes of {@code qits registry-login --configure} and {@code
 * --install-daemon} (epic qits-2749): the blocks, which hold the session's access token, come out of
 * the files {@code registries.json} names, the Docker config's {@code qits} credential helper entry
 * goes, {@code registries.json} itself goes, and the session daemon's user service is stopped.
 * <p>
 * Left alone: everything outside the blocks, the {@code docker-credential-qits} script beside the
 * binary (it holds nothing, and answers nothing without a session), and the unit file, which is the
 * person's once written ({@link SessionDaemonUnit}).
 */
public final class RegistryLogout {

    /** {@code systemctl --user disable --now qits-session-daemon}: stopped now and at every later login. */
    static final List<String> DISABLE = List.of("systemctl", "--user", "disable", "--now", SessionDaemonUnit.NAME);

    /** How systemctl is run; a test hands its own, so no test reaches the real one. */
    static SessionDaemonUnit.Runner SYSTEMCTL = SessionDaemonUnit.REAL;

    private RegistryLogout() {
    }

    /** Whether {@code registry-login --configure} set this machine up: {@code registries.json} is there. */
    public static boolean configured(Path configDirectory) {
        return Files.exists(configDirectory.resolve(RegistryState.FILE_NAME));
    }

    /** The lines a dry run prints for the registry logins; empty when none is set up. */
    public static List<String> plan(Path configDirectory) {
        if (!configured(configDirectory)) {
            return List.of();
        }
        List<String> lines = new ArrayList<>();
        try {
            Optional<RegistryState> state = RegistryState.read(configDirectory);
            state.ifPresent(s -> files(s).forEach(f -> lines.add("take the qits block out of " + f)));
            state.map(RegistryState::dockerConfig).ifPresent(d -> lines.add("take the qits credential helper out of " + d));
        } catch (IOException unreadable) {
            // Delete it all the same: what it names cannot be read, so no block is taken out.
        }
        lines.add("delete " + configDirectory.resolve(RegistryState.FILE_NAME));
        return lines;
    }

    /**
     * Takes the blocks and the helper entry out and deletes {@code registries.json}, under its lock so a
     * session daemon writing a new token waits; answers one line per file it changed. A file named but
     * absent is skipped. A {@code registries.json} that does not parse is deleted all the same.
     */
    public static List<String> remove(Path configDirectory) throws IOException, InterruptedException {
        if (!configured(configDirectory)) {
            return List.of();
        }
        List<String> done = new ArrayList<>();
        PrivateFiles.ensureDirectory(configDirectory);
        try (ExclusiveLock ignored = ExclusiveLock.acquire(configDirectory.resolve(RegistryState.FILE_NAME + ".lock"))) {
            Optional<RegistryState> state;
            try {
                state = RegistryState.read(configDirectory);
            } catch (IOException unreadable) {
                state = Optional.empty();
            }
            if (state.isPresent()) {
                RegistryState s = state.get();
                strip(s.npmrc(), ManagedBlocks::withoutLineBlock, done);
                strip(s.mavenSettings(), ManagedBlocks::withoutMavenBlocks, done);
                strip(s.goEnv(), ManagedBlocks::withoutLineBlock, done);
                strip(s.netrc(), ManagedBlocks::withoutLineBlock, done);
                if (s.dockerConfig() != null) {
                    DockerConfig.Plan docker = DockerConfig.withoutHelper(Path.of(s.dockerConfig()));
                    if (docker.changed()) {
                        DockerConfig.apply(docker);
                        done.add("took the qits credential helper out of " + docker.path());
                    }
                }
            }
            Files.deleteIfExists(configDirectory.resolve(RegistryState.FILE_NAME));
            done.add("deleted " + configDirectory.resolve(RegistryState.FILE_NAME));
        }
        return done;
    }

    private static List<String> files(RegistryState state) {
        List<String> files = new ArrayList<>();
        for (String file : new String[]{state.npmrc(), state.mavenSettings(), state.goEnv(), state.netrc()}) {
            if (file != null) {
                files.add(file);
            }
        }
        return files;
    }

    private static void strip(String file, UnaryOperator<String> without, List<String> done) throws IOException {
        if (file == null) {
            return;
        }
        Path path = Path.of(file);
        String before;
        try {
            before = Files.readString(path, StandardCharsets.UTF_8);
        } catch (NoSuchFileException absent) {
            return;
        }
        String after = without.apply(before);
        if (!after.equals(before)) {
            RegistryLogins.write(path, after);
            done.add("took the qits block out of " + path);
        }
    }

    /** What a dry run says about the session daemon; empty when there is none to stop. */
    public static Optional<String> daemonPlan(Map<String, String> env, SessionFile store) {
        Path unit = SessionDaemonUnit.path(env);
        if (SessionDaemonUnit.exists(unit)) {
            return Optional.of("stop and disable the " + SessionDaemonUnit.NAME + " user service (`"
                    + GitSetup.shellLine(DISABLE) + "`)");
        }
        return DaemonProbe.running(store)
                ? Optional.of("say that the qits session-daemon started by hand still runs")
                : Optional.empty();
    }

    /**
     * Stops the session daemon where this CLI can: the user service {@code --install-daemon} wrote is
     * disabled and stopped (its unit file stays, as the person's). A daemon started by hand is only
     * named: with no session it waits and changes nothing. Never fails; answers the line to print.
     */
    public static Optional<String> stopDaemon(Map<String, String> env, SessionFile store) throws InterruptedException {
        Path unit = SessionDaemonUnit.path(env);
        if (SessionDaemonUnit.exists(unit)) {
            String line = GitSetup.shellLine(DISABLE);
            try {
                SessionDaemonUnit.Ran ran = SYSTEMCTL.run(DISABLE);
                if (ran.exit() == 0) {
                    return Optional.of("stopped and disabled the " + SessionDaemonUnit.NAME + " user service ("
                            + unit + " stays; delete it if you like)");
                }
                return Optional.of("warning: `" + line + "` failed (exit code " + ran.exit() + ")"
                        + (ran.output().isBlank() ? "" : ": " + ran.output().strip()) + "; run it yourself");
            } catch (IOException e) {
                return Optional.of("warning: cannot run `" + line + "`: " + e.getMessage() + "; run it yourself");
            }
        }
        return DaemonProbe.running(store)
                ? Optional.of("a qits session-daemon started by hand still runs: stop it (with no session it "
                        + "only waits)")
                : Optional.empty();
    }
}
