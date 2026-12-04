package eu.wohlben.qits.cli.access.git;

import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;
import eu.wohlben.qits.cli.access.toggles.TogglesApi;

import java.io.PrintStream;
import java.time.Duration;
import java.util.List;
import java.util.Map;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;

/**
 * The two git hosts while both run (epic qits-3133): today's ({@code githost}) and the Go one
 * ({@code githost-go}), as Git origins. The sign-in of {@code qits git-login} is stored for today's
 * origin; the same token answers both, because both accept the same bearers.
 * <p>
 * TEMPORARY: the Go host, the toggles and this class go at the cutover, removal ticket qits-3168.
 */
public record GitHosts(String githost, String githostGo) {

    /** Workstation clones and fetches use the Go host while this is on for the caller. */
    public static final String AGENT_READS = "githost-go-agent-reads";
    /** Workstation pushes use the Go host while this is on for the caller. */
    public static final String WRITES = "githost-go-writes";
    /** A toggle read that takes longer counts as off. */
    static final Duration TOGGLE_TIMEOUT = Duration.ofSeconds(2);

    /** Both origins, derived as {@link PlatformUrls#gitHost} derives today's. */
    public static GitHosts of(Map<String, String> env, String idpUrl) throws CliFailure {
        return new GitHosts(GitOrigin.normalize(PlatformUrls.gitHost(null, env, idpUrl)),
                GitOrigin.normalize(PlatformUrls.gitHostGo(null, env, idpUrl)));
    }

    /**
     * Today's origin, and the Go one when it can be derived too (a {@code QITS_GIT_HOST_URL} with an
     * idp that names no Go host gives today's alone). Throws when today's cannot be.
     */
    public static List<String> originsOf(Map<String, String> env, String idpUrl) throws CliFailure {
        String githost = GitOrigin.normalize(PlatformUrls.gitHost(null, env, idpUrl));
        try {
            return List.of(githost, GitOrigin.normalize(PlatformUrls.gitHostGo(null, env, idpUrl)));
        } catch (CliFailure | IllegalArgumentException noGoHost) {
            return List.of(githost);
        }
    }

    /** Both origins, today's first. */
    public List<String> origins() {
        return List.of(githost, githostGo);
    }

    /** Where workstation Git reads and pushes, as the toggles answered when the command ran. */
    public record Choice(boolean readsGo, boolean pushesGo) {

        /** Both toggles off: today's host for everything. */
        public static final Choice TODAY = new Choice(false, false);
    }

    /**
     * Reads both toggles with the caller's own credential ({@code qits login}'s session), at once
     * and each within {@link #TOGGLE_TIMEOUT}. A toggle that cannot be read is off, and {@code
     * warn}, when given, says why.
     */
    public static Choice choice(CliContext context, PrintStream warn) throws InterruptedException {
        TogglesApi api;
        try {
            api = new TogglesApi(new PlatformClient(context.credential()),
                    PlatformUrls.toggles(null, context.env(), context.idpUrl()));
        } catch (CliFailure noToggles) {
            warn(warn, "the toggles", noToggles.getMessage());
            return Choice.TODAY;
        }
        CompletableFuture<Boolean> reads = ask(api, AGENT_READS);
        CompletableFuture<Boolean> writes = ask(api, WRITES);
        return new Choice(answer(reads, AGENT_READS, warn), answer(writes, WRITES, warn));
    }

    private static CompletableFuture<Boolean> ask(TogglesApi api, String slug) {
        return CompletableFuture.supplyAsync(() -> {
            try {
                return api.answer(slug);
            } catch (CliFailure failed) {
                throw new IllegalStateException(failed.getMessage(), failed);
            } catch (InterruptedException interrupted) {
                Thread.currentThread().interrupt();
                throw new IllegalStateException("interrupted", interrupted);
            }
        });
    }

    private static boolean answer(CompletableFuture<Boolean> asked, String slug, PrintStream warn)
            throws InterruptedException {
        try {
            return asked.get(TOGGLE_TIMEOUT.toMillis(), TimeUnit.MILLISECONDS);
        } catch (TimeoutException late) {
            asked.cancel(true);
            warn(warn, slug, "no answer within " + TOGGLE_TIMEOUT.toSeconds() + " s");
        } catch (ExecutionException failed) {
            warn(warn, slug, String.valueOf(failed.getCause().getMessage()));
        }
        return false;
    }

    private static void warn(PrintStream warn, String what, String why) {
        if (warn != null) {
            warn.println("warning: cannot read " + what + " (" + why + "); Git stays on today's git host.");
        }
    }
}
