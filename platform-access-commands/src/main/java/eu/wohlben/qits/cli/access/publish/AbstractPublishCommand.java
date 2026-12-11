package eu.wohlben.qits.cli.access.publish;

import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;

/**
 * What every {@code qits artifacts publish} command shares: an environment, a console, the credential
 * its requests carry, and the translation from the ported publish policy's own refusal to the exit
 * code and message qits-publish always gave.
 * <p>
 * <b>This command must never touch the person's session.</b> It runs inside a CI step container
 * with no person signed in, so it reads only {@link CliContext#env()}, {@link CliContext#out()} and
 * {@link CliContext#err()} — never {@link CliContext#sessionFile()} or {@link CliContext#tokens()}.
 * {@code qits login} and {@code qits git-login} do not apply here.
 * <p>
 * <b>It does present a machine credential, and that is not the same thing.</b> Only a CI run may
 * publish to qits-artifacts now, so every request goes out with a bearer — from a token command
 * or from a token the step container carries. Both are environment and memory only; neither is a
 * person's session, and nothing here reads or writes a file under the person's config folder.
 * {@link PublishCredential} is where that is decided, once.
 */
abstract class AbstractPublishCommand extends PlatformCommand {

    private PublishCredential credential;

    /** The caller's own credential, made only when a command asks for it ({@link #httpAsCaller}). */
    private java.util.function.Supplier<PublishCredential> caller;

    /**
     * Where the store and the mirror are, when the suite says so; null, as in every real run, means
     * composed from {@code QITS_DOMAIN}. Package-private and set only by the test harness's factory:
     * the seam is a field rather than a variable on purpose, so nothing a step container carries can
     * point a publish anywhere but the platform's public names.
     */
    Store.Hosts hosts;

    @Override
    protected final int execute(CliContext context) throws CliFailure {
        Env env = new Env(context.env());
        Console console = new Console(context.out(), context.err());
        credential = new PublishCredential(env, console);
        caller = () -> PublishCredential.own(context.credential(), env, console);
        try {
            return run(env, console);
        } catch (CliException e) {
            // The client's own prefix, kept so a step's log reads the same whether it called
            // `qits-publish` or `qits artifacts publish`.
            throw new CliFailure("qits-publish: " + e.getMessage(), e.code());
        }
    }

    /**
     * The wire, credentialled. Every command that talks to the store builds its client from here
     * rather than with {@code new Http(...)}, so there is one answer to "what does a publish
     * present" and no way to get an anonymous client by forgetting an argument.
     */
    protected final Http http() {
        return new Http(credential);
    }

    /**
     * The same credentialled wire, presenting one minted token for up to {@code window}: for a
     * command that makes thousands of requests in one run, where a token command per request would
     * be thousands of processes ({@link PublishCredential#reusedFor}).
     */
    protected final Http http(java.time.Duration window) {
        return new Http(credential.reusedFor(window));
    }

    /**
     * The wire with the CALLER's credential, the one every platform command uses, rather than the
     * publish chain. Only {@code qits artifacts baselines pull} asks for it (qits-3013): a read the
     * store grants an agent, a person and a CI run alike, which runs on a workstation and in a
     * workspace as well as in a step. It is the one way a command in this package may reach the
     * session, and only by way of {@link CliContext#credential()}; a publish never does.
     */
    protected final Http httpAsCaller() {
        return new Http(caller.get());
    }

    /** The store this command talks to: the platform's public hosts, from {@code QITS_DOMAIN}. */
    protected final Store store(Env env) {
        if (hosts != null) {
            return new Store(hosts);
        }
        return composed(() -> Store.from(env));
    }

    /** What a public address is composed into, or the refusal naming {@code QITS_DOMAIN} as its exit 2. */
    protected static <T> T composed(Composed<T> address) {
        try {
            return address.get();
        } catch (CliFailure refused) {
            throw new CliException(refused.exitCode(), refused.getMessage());
        }
    }

    /** An address composed from {@code QITS_DOMAIN}, which refuses without one. */
    @FunctionalInterface
    protected interface Composed<T> {
        T get() throws CliFailure;
    }

    /**
     * The repository this run releases: {@code QITS_CI_REPO_NAME}, which qits-ci sets in every step;
     * null outside one. A package publish skips onto a version of the same content only when this
     * repository released it ({@link Decision}, qits-3746).
     */
    protected static String releasingRepository(Env env) {
        String named = env.get(BaselinesPushCommand.REPOSITORY_VARIABLE);
        return named == null || named.isBlank() ? null : named.strip();
    }

    protected abstract int run(Env env, Console console);
}
