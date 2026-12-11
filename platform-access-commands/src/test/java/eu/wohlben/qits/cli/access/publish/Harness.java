package eu.wohlben.qits.cli.access.publish;

import eu.wohlben.qits.cli.access.daemon.Sleeper;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import picocli.CommandLine;

import java.io.ByteArrayOutputStream;
import java.io.PrintStream;
import java.io.PrintWriter;
import java.nio.charset.StandardCharsets;
import java.time.Clock;
import java.util.LinkedHashMap;
import java.util.Map;

/**
 * Running {@code qits artifacts publish ...} the way a step does: an environment, an argv (without
 * the leading {@code artifacts publish} — this harness starts at the {@link PublishCommand} tree
 * itself), and three things to assert on — the exit code, what went to stdout, and what went to
 * stderr.
 */
final class Harness {

    private final Map<String, String> env = new LinkedHashMap<>();

    /**
     * Where the store and the mirror are for this run. Production composes both from {@code
     * QITS_DOMAIN}, which would dial the live estate from a unit test, so the harness always sets the
     * command's test seam ({@link AbstractPublishCommand#hosts}) — to a port nothing listens on until
     * {@link #store} names a stub.
     */
    private Store.Hosts hosts = new Store.Hosts("http://127.0.0.1:1", "http://127.0.0.1:1");

    /** qits-projects' and qits-ci's origin for {@code changelog}; null composes them, as a real run does. */
    private String platform = "http://127.0.0.1:1";

    /** What one invocation produced. */
    record Run(int code, String out, String err) {

        boolean errContains(String fragment) {
            return err.contains(fragment);
        }
    }

    Harness with(String name, String value) {
        env.put(name, value);
        return this;
    }

    /** The store and the mirror both, pointed at one stub: the paths under each do not collide. */
    Harness store(StubStore store) {
        hosts = new Store.Hosts(store.url(), store.url());
        return this;
    }

    /** qits-projects and qits-ci both, pointed at one stub: their paths do not collide with the store's. */
    Harness platform(StubStore stub) {
        platform = stub.url();
        return this;
    }

    Run run(String... argv) {
        return runFrom(new PublishCommand(), argv);
    }

    /** {@code qits artifacts baselines ...}, a sibling of the publish tree: argv without {@code artifacts baselines}. */
    Run baselines(String... argv) {
        return runFrom(new BaselinesCommand(), argv);
    }

    private Run runFrom(Object root, String... argv) {
        ByteArrayOutputStream outBuf = new ByteArrayOutputStream();
        ByteArrayOutputStream errBuf = new ByteArrayOutputStream();
        int code;
        try (PrintStream out = new PrintStream(outBuf, true, StandardCharsets.UTF_8);
             PrintStream err = new PrintStream(errBuf, true, StandardCharsets.UTF_8)) {
            CliContext context = new CliContext(Map.copyOf(env), java.io.InputStream.nullInputStream(), out,
                    err, Clock.systemUTC(), Sleeper.real(), name -> null, runnable -> {
            });
            CommandLine cli = new CommandLine(root, new CommandLine.IFactory() {
                @Override
                public <K> K create(Class<K> type) throws Exception {
                    K made = CommandLine.defaultFactory().create(type);
                    if (made instanceof PlatformCommand command) {
                        command.useContext(context);
                    }
                    if (made instanceof AbstractPublishCommand command) {
                        command.hosts = hosts;
                    }
                    if (made instanceof ChangelogCommand command) {
                        command.projectsOrigin = platform;
                        command.releaseOrigin = platform;
                        command.ciOrigin = platform;
                    }
                    return made;
                }
            });
            // picocli's own output (--help, "Name a command.", a parse refusal) goes to whatever
            // streams the CommandLine itself holds — System.out/err by default — not to the
            // CliContext streams Console writes through. Both must point at the same buffers.
            cli.setOut(new PrintWriter(out, true, StandardCharsets.UTF_8));
            cli.setErr(new PrintWriter(err, true, StandardCharsets.UTF_8));
            code = cli.execute(argv);
        }
        return new Run(code, outBuf.toString(StandardCharsets.UTF_8), errBuf.toString(StandardCharsets.UTF_8));
    }
}
