package eu.wohlben.qits.cli.access.publish;

import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.session.Credential;

import java.io.IOException;
import java.io.InputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.Map;
import java.util.Optional;
import java.util.concurrent.TimeUnit;

/**
 * The bearer a publish presents to qits-artifacts, and the only place that decides where it comes
 * from.
 *
 * <p>The store used to answer an anonymous publish; it does not any more. Only a CI run may write a
 * coordinate, so every request this program makes carries a token, and the three sources below are
 * tried in order — the first that answers wins.
 *
 * <ol>
 *   <li><b>{@code QITS_PUBLISH_TOKEN_COMMAND}</b> — an executable that prints a fresh token on
 *       stdout. Preferred, and <em>re-run for every request</em> rather than once per process: a
 *       long release step can publish an hour after it started, and a token minted at the top of the
 *       step would be expired by then. qits-ci writes {@code /tmp/qits-publish-token} and points
 *       this at it.
 *   <li><b>{@code QITS_PUBLISH_TOKEN}</b> — a token, verbatim. For a step that already holds one and
 *       for driving this client by hand.
 *   <li><b>Nothing</b> — no {@code Authorization} header at all, exactly as this client always
 *       behaved. <b>A publish with no credential is still attempted, never refused here.</b> The
 *       store is the authority on who may write; failing locally would turn its 401 — which names
 *       the real reason — into a client-side error that names a variable instead.
 * </ol>
 *
 * <p><b>Nothing here ever prints a token.</b> A refusal names the command and how it ended, and
 * never what came back on stdout, because what came back on stdout is the token.
 *
 * <p><b>Other CI-step commands use the same chain</b>, through {@link #forCiStep}, rather than a copy
 * of it: {@code qits ci report submit} runs in the same step container, beside the same variables,
 * and presents the same credential to qits-ci.
 */
public final class PublishCredential {

    /** An executable that prints a fresh token on stdout. */
    static final String TOKEN_COMMAND = "QITS_PUBLISH_TOKEN_COMMAND";

    /** A token, verbatim. */
    static final String TOKEN = "QITS_PUBLISH_TOKEN";

    /** How long a token command may take. Generous: it may be minting at the idp. */
    private static final Duration MINT_TIMEOUT = Duration.ofSeconds(30);

    private final Env env;
    private final Console console;

    /** The command's own credential instead of the chain, for a read that is not a publish; null otherwise. */
    private final Credential own;

    /** How long one minted token is presented again; zero, the default, asks for every request. */
    private final Duration reuse;

    private String held;
    private long heldUntil;

    PublishCredential(Env env, Console console) {
        this(env, console, null, Duration.ZERO);
    }

    private PublishCredential(Env env, Console console, Credential own, Duration reuse) {
        this.env = env;
        this.console = console;
        this.own = own;
        this.reuse = reuse;
    }

    /**
     * The command's own credential, the one every platform command calls with (the run's
     * {@code QITS_TOKEN} in a CI step, a workspace's token, the session on a workstation), instead of
     * the chain above. Only for a read the store grants to more than a CI run: {@code qits artifacts
     * baselines pull} (qits-3013), which an agent and a person run as well as a CI step. Never for a
     * write: only a CI run publishes, and its credential is the chain's.
     */
    static PublishCredential own(Credential credential, Env env, Console console) {
        return new PublishCredential(env, console, credential, Duration.ZERO);
    }

    /**
     * This credential, presenting one token for up to {@code window} rather than asking again for
     * every request. For a command that makes thousands of small requests in a few minutes ({@code
     * qits artifacts baselines push}, qits-3013): a token command run per request would be thousands
     * of processes, and a window far below a token's lifetime keeps the reason for asking again —
     * a step that runs for an hour — intact.
     */
    PublishCredential reusedFor(Duration window) {
        return new PublishCredential(env, console, own, window);
    }

    /**
     * This chain as the {@link Credential} the platform commands' client takes, for a CI-step command
     * that calls a platform service rather than the store. The sources and their order are the ones
     * above, asked again for every request.
     *
     * <p>Unlike a publish, a call with no credential at all is not sent: the platform client always
     * presents a bearer, so the absence is said here, as a usage error naming the variables, and
     * nothing goes out. A token command that fails is a failure of the call (exit 1); its message
     * never holds a token.
     *
     * @param err where the chain's warnings go (a token command that is not executable)
     */
    public static Credential forCiStep(Map<String, String> env, PrintStream err) {
        PublishCredential chain = new PublishCredential(new Env(env), new Console(err, err));
        return new Credential() {
            @Override
            public String bearer() throws CliFailure {
                Optional<String> token;
                try {
                    token = chain.bearer();
                } catch (CliException failed) {
                    throw failed.code() == ExitCode.TRANSPORT
                            ? CliFailure.retryable(failed.getMessage())
                            : new CliFailure(failed.getMessage(), CliFailure.FAILED);
                }
                if (token.isEmpty()) {
                    throw new CliFailure("No CI credential in this environment: set " + TOKEN_COMMAND + " or "
                            + TOKEN + ".", CliFailure.USAGE);
                }
                return token.get();
            }

            @Override
            public String explain(int status) {
                return status == 401
                        ? "401 - the CI step's credential was not accepted: it expired, or it is not a CI run's"
                        : null;
            }

            @Override
            public String toString() {
                return "PublishCredential.forCiStep";
            }
        };
    }

    /** The token to present, or empty when this environment holds no credential at all. */
    Optional<String> bearer() {
        if (reuse.isZero()) {
            return fresh();
        }
        synchronized (this) {
            long now = System.nanoTime();
            if (held != null && now - heldUntil < 0) {
                return Optional.of(held);
            }
            Optional<String> token = fresh();
            held = token.orElse(null);
            heldUntil = now + reuse.toNanos();
            return token;
        }
    }

    private Optional<String> fresh() {
        if (own != null) {
            try {
                return Optional.of(own.bearer());
            } catch (CliFailure refused) {
                throw new CliException(refused.retryable() ? ExitCode.TRANSPORT : ExitCode.POLICY,
                        refused.getMessage());
            } catch (InterruptedException interrupted) {
                Thread.currentThread().interrupt();
                throw CliException.transport("interrupted while asking for a credential", interrupted);
            }
        }
        return fromChain();
    }

    private Optional<String> fromChain() {
        String command = env.get(TOKEN_COMMAND);
        if (command != null) {
            String minted = fromCommand(command);
            if (minted != null) {
                return Optional.of(minted);
            }
        }
        String told = env.get(TOKEN);
        if (told != null) {
            return Optional.of(told.strip());
        }
        return Optional.empty();
    }

    /**
     * Run the token command and read its stdout.
     *
     * <p>No shell: the value is the executable itself, one argument, so a name carrying a space is a
     * path with a space in it rather than two words, and nothing in it can become a second command.
     *
     * <p>A value that names a path nothing can execute returns {@code null} — a WARN and the next
     * source — because a variable pointing at a script a step never wrote is a misconfiguration
     * {@code QITS_PUBLISH_TOKEN} may well cover. A command that <em>does</em> run and then fails is the
     * opposite case: something was meant to mint and could not, and going on quietly without a
     * credential would report that as a store refusal much later.
     */
    private String fromCommand(String command) {
        if (command.contains("/") && !Files.isExecutable(Path.of(command))) {
            console.warn(
                    TOKEN_COMMAND
                            + " names "
                            + command
                            + ", which is not an executable file — looking for a credential elsewhere.");
            return null;
        }
        Process process;
        try {
            process =
                    new ProcessBuilder(command)
                            // stderr passes through so a minter that cannot reach the idp says so in the
                            // step's log. stdout is captured and never printed: stdout is the token.
                            .redirectError(ProcessBuilder.Redirect.INHERIT)
                            .start();
        } catch (IOException cannotStart) {
            console.warn(
                    TOKEN_COMMAND
                            + " ("
                            + command
                            + ") could not be started: "
                            + cannotStart.getMessage()
                            + " — looking for a credential elsewhere.");
            return null;
        }
        // Read on a thread of its own so the timeout below is a real one. Reading to the end on this
        // thread would wait for the pipe to close, which a wedged minter never does, and the timeout
        // would then never be reached.
        StringBuilder printed = new StringBuilder();
        Thread reader = new Thread(() -> {
            try (InputStream out = process.getInputStream()) {
                printed.append(new String(out.readAllBytes(), StandardCharsets.UTF_8));
            } catch (IOException closed) {
                // The process was killed, or its pipe went. The exit status below says what happened.
            }
        }, "qits-publish-token");
        reader.setDaemon(true);
        reader.start();
        int status;
        try {
            if (!process.waitFor(MINT_TIMEOUT.toSeconds(), TimeUnit.SECONDS)) {
                process.destroyForcibly();
                throw CliException.transport(
                        TOKEN_COMMAND + " (" + command + ") did not finish within " + MINT_TIMEOUT.toSeconds()
                                + " seconds");
            }
            status = process.exitValue();
            reader.join(MINT_TIMEOUT.toMillis());
        } catch (InterruptedException interrupted) {
            process.destroyForcibly();
            Thread.currentThread().interrupt();
            throw CliException.transport(TOKEN_COMMAND + " (" + command + ") was interrupted", interrupted);
        }
        String token = printed.toString().strip();
        if (status != 0) {
            // The status and the command, and nothing of what it wrote: what it wrote is a token.
            throw CliException.transport(
                    TOKEN_COMMAND + " (" + command + ") exited " + status + " without minting a token");
        }
        if (token.isEmpty()) {
            throw CliException.transport(
                    TOKEN_COMMAND + " (" + command + ") exited 0 but printed nothing on stdout");
        }
        return token;
    }
}
