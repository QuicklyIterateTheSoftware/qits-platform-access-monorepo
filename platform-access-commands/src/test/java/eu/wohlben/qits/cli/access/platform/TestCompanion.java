package eu.wohlben.qits.cli.access.platform;

import java.io.PrintStream;
import java.net.InetSocketAddress;
import java.util.Set;

/**
 * This process's {@link CompanionProxy} for a test outside this package: a companion on a loopback
 * port that the selector takes as answering, with no probe connection of its own, so the port sees
 * only the calls a command makes.
 */
public final class TestCompanion {

    private TestCompanion() {
    }

    /** Every https call to a host under {@code suffix} goes to the companion on {@code port}, until {@link #clear}. */
    public static void answeringAt(int port, String suffix) {
        CompanionProxy.replaceForTests(new CompanionProxy(InetSocketAddress.createUnresolved("127.0.0.1", port),
                suffix, Set.of(), new PrintStream(PrintStream.nullOutputStream()), companion -> true));
    }

    /** The process's own selector again. */
    public static void clear() {
        CompanionProxy.replaceForTests(null);
    }
}
