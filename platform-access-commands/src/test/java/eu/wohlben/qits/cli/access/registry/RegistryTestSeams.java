package eu.wohlben.qits.cli.access.registry;

import java.util.List;

/**
 * The seam of {@link RegistryLogout}'s systemctl, for a test outside this package that drives it
 * ({@code qits offboarding}): every argv recorded, each answered with exit 0, so no test reaches the
 * real systemctl.
 */
public final class RegistryTestSeams {

    private RegistryTestSeams() {
    }

    /** Records each systemctl argv into {@code ran} and answers it with exit 0. */
    public static void recordSystemctl(List<List<String>> ran) {
        RegistryLogout.SYSTEMCTL = argv -> {
            ran.add(List.copyOf(argv));
            return new SessionDaemonUnit.Ran(0, "");
        };
    }

    public static void reset() {
        RegistryLogout.SYSTEMCTL = SessionDaemonUnit.REAL;
    }

    /** {@code $XDG_CONFIG_HOME/systemd/user/qits-session-daemon.service}, as --install-daemon writes it. */
    public static java.nio.file.Path unitPath(java.util.Map<String, String> env) {
        return SessionDaemonUnit.path(env);
    }

}
