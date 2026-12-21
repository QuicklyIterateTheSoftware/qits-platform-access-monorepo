package eu.wohlben.qits.cli.access.networkaccess;

import java.nio.file.Path;
import java.util.Optional;

/**
 * The seams of {@code up}'s connect, for a test outside this package that drives it (qits-4233:
 * {@code qits onboarding}'s join): a canned host link MTU, no companion for the registry, a fixed
 * CLI version and a scratch directory for downloads, so the test depends neither on this machine's network nor on its selector.
 */
public final class NetworkAccessTestSeams {

    private NetworkAccessTestSeams() {
    }

    /** {@link #quiet()}, with downloads made into {@code scratch}, so a test sees they are deleted. */
    public static void quiet(Path scratch) {
        quiet();
        CompanionImage.SCRATCH = scratch;
    }

    public static void quiet() {
        NetworkAccessCommand.UpCommand.LINK_MTU = (host, port) -> new LinkMtu.Measurement.Measured("eth0", 1380);
        NetworkAccessCommand.UpCommand.REGISTRY = host -> Optional.empty();
        NetworkAccessCommand.CLI_VERSION = () -> Optional.of("2026.1220.100000");
        // Never `docker info` on the fake docker: its argv log is what the tests assert on.
        NetworkAccessCommand.DownCommand.DOCKER_INFO = (environment, format) -> Optional.empty();
    }

    public static void reset() {
        NetworkAccessCommand.UpCommand.LINK_MTU = LinkMtu.DEFAULT;
        NetworkAccessCommand.UpCommand.REGISTRY = CompanionImage.COMPANION;
        NetworkAccessCommand.CLI_VERSION = eu.wohlben.qits.cli.access.update.QitsVersion::current;
        CompanionImage.SCRATCH = null;
        NetworkAccessCommand.DownCommand.DOCKER_INFO = DockerDaemonProxy.Info.REAL;
    }
}
