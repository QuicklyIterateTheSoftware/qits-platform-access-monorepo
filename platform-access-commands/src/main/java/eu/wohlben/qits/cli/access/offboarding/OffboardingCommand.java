package eu.wohlben.qits.cli.access.offboarding;

import eu.wohlben.qits.cli.access.git.GitCredentialFile;
import eu.wohlben.qits.cli.access.networkaccess.AccessState;
import eu.wohlben.qits.cli.access.networkaccess.NetworkAccessCommand;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.registry.RegistryLogout;
import eu.wohlben.qits.cli.access.session.ExclusiveLock;
import eu.wohlben.qits.cli.access.session.Session;
import eu.wohlben.qits.cli.access.session.SessionFile;
import eu.wohlben.qits.cli.session.Mode;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.Optional;
import java.util.function.Predicate;

/**
 * {@code qits offboarding} (epic qits-2749): a workstation leaves the platform in one command, the
 * counterpart of {@code qits onboarding}.
 * <p>
 * First this machine's network-access peer is revoked, through the companion and before it goes
 * (network-access is private), then the companion's container, its key's volume and {@code
 * access.json} go: exactly {@code network-access down --revoke}, through the same methods. A revoke
 * that is refused stops the command before anything is removed, unless {@code --force}.
 * <p>
 * Then the sign-in: the session daemon's user service is stopped, the registry blocks (which hold
 * the session's access token) come out of the files and {@code registries.json} goes ({@link
 * RegistryLogout}), and {@code git.json} and {@code t.json} are deleted, each under its own write lock
 * so a daemon refreshing at that moment finds nothing to write back. The idp has no door this CLI
 * revokes a refresh token at, so the session ends here by deletion: its tokens are never presented
 * again, and the refresh token runs out at the idp on its own.
 * <p>
 * Left as they are, because they hold nothing and are harmless without a session: Git's credential
 * helper line for the git host, the {@code docker-credential-qits} script, the session daemon's unit
 * file, {@code update.json}, and the binary.
 */
@TuiCommand(interaction = Interaction.LOCAL)
@CommandLine.Command(name = "offboarding", mixinStandardHelpOptions = true,
        description = {"Leave the platform from this workstation in one command, the counterpart of `qits onboarding`.",
                "First it revokes this machine's network-access device (the peer access.json names), through the "
                        + "companion and before the companion goes, then removes the companion's container, its key's "
                        + "volume and access.json, exactly as `qits network-access down --revoke` does.",
                "Then it signs this machine out: it stops and disables the qits-session-daemon user service, takes "
                        + "the qits blocks out of the npm, Maven and Go files `qits registry-login --configure` wrote "
                        + "and its entry out of the Docker config, and deletes registries.json, git.json (the Git "
                        + "sign-in) and t.json (the session of `qits login`) under $XDG_CONFIG_HOME/qits.",
                "To join again, mint a fresh onboarding token and run the one line: curl -fsSL "
                        + "https://public.qits.<domain>/onboarding | QITS_ONBOARDING_TOKEN=<token> sh"},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  qits offboarding",
                "  qits offboarding --dry-run",
                "  qits offboarding --yes",
                "  qits offboarding --yes --force",
                "",
                "- Without --yes it lists what it removes and asks for a yes on the terminal; with no terminal and "
                        + "no --yes it refuses.",
                "- When the revoke is refused (not signed in, a 401 or 403, network-access out of reach) it stops "
                        + "before removing anything and says why. --force removes this machine's side anyway and says "
                        + "that the device is still active: revoke it on the network-access page.",
                "- Revoking takes qits:admin, as `network-access down --revoke` does.",
                "- --dry-run lists what it would do and does nothing.",
                "- On a machine that has not joined and is not signed in it says so and exits 0.",
                "- A workstation command: with QITS_TOKEN or inside the platform it refuses.",
                "- Left as they are: Git's credential helper line for the git host, docker-credential-qits, the "
                        + "session daemon's unit file, and the qits binary."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {"0:Left (with --force, also when the device could not be revoked), or nothing to leave.",
                "1:The platform refused the revoke or cannot be reached, docker or a file failed, or the answer to "
                        + "the question was not yes.",
                "2:Used wrongly, not signed in while a device is to be revoked, no terminal to ask on and no --yes, "
                        + "or not on a workstation.",
                "3:Docker is missing or not running while a companion is to be removed."})
public class OffboardingCommand extends PlatformCommand {

    static final String NOT_HERE = "qits offboarding is for a workstation: with QITS_TOKEN or inside the platform "
            + "there is no sign-in or device of this machine to remove.";

    static final String REJOIN = "curl -fsSL https://public.qits.%s/onboarding | QITS_ONBOARDING_TOKEN=<token> sh";

    /** Whether the person can be asked; a test says yes and hands its answer on stdin. */
    static Predicate<CliContext> TERMINAL = CliContext::stdinIsTerminal;

    @CommandLine.Option(names = "--yes", description = "Do not ask for the confirmation.")
    boolean yes;

    @CommandLine.Option(names = "--force",
            description = "When the device cannot be revoked, remove this machine's side anyway.")
    boolean force;

    @CommandLine.Option(names = "--dry-run", description = "Remove nothing; list what offboarding would do.")
    boolean dryRun;

    /** What this machine has, read once before anything is removed. */
    record Joined(Optional<AccessState> access, boolean session, boolean git, boolean registries) {

        String peerId() {
            return access.map(AccessState::peerId).filter(id -> !id.isBlank()).orElse(null);
        }

        boolean nothing() {
            return access.isEmpty() && !session && !git && !registries;
        }
    }

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        if (context.mode() != Mode.WORKSTATION) {
            throw new CliFailure(NOT_HERE, CliFailure.USAGE);
        }
        SessionFile store = context.sessionFile();
        Path directory = store.directory();
        GitCredentialFile git = new GitCredentialFile(directory);
        Joined joined = new Joined(NetworkAccessCommand.state(context), Files.exists(store.path()),
                Files.exists(git.path()), RegistryLogout.configured(directory));
        if (joined.nothing()) {
            context.out().println("Nothing to leave: this workstation has not joined the platform and nobody is "
                    + "signed in here (" + directory + ").");
            return 0;
        }
        String domain = domain(context, store, joined);
        List<String> plan = plan(context, store, git, joined);
        if (dryRun) {
            context.out().println("dry run: nothing ran; offboarding would, in order:");
            plan.forEach(line -> context.out().println("- " + line));
            return 0;
        }
        confirm(context, plan);

        String peerStillActive = null;
        if (joined.access().isPresent()) {
            peerStillActive = leaveNetwork(context, joined);
        }

        RegistryLogout.stopDaemon(context.env(), store).ifPresent(line ->
                (line.startsWith("warning:") ? context.err() : context.out()).println(line));
        List<String> removed = new ArrayList<>();
        try {
            removed.addAll(RegistryLogout.remove(directory));
            if (joined.git()) {
                try (ExclusiveLock ignored = git.lock()) {
                    Files.deleteIfExists(git.path());
                }
                removed.add("deleted " + git.path() + " (the Git sign-in)");
            }
            if (joined.session()) {
                try (ExclusiveLock ignored = store.lockForWrite()) {
                    Files.deleteIfExists(store.path());
                }
                removed.add("deleted " + store.path() + " (the session of `qits login`)");
            }
        } catch (IOException e) {
            removed.forEach(line -> context.out().println(line));
            throw new CliFailure("Cannot finish signing this machine out: " + e.getMessage()
                    + System.lineSeparator() + "Run `qits offboarding` again once that is fixed.", CliFailure.FAILED);
        }
        removed.forEach(line -> context.out().println(line));

        context.out().println();
        context.out().println(peerStillActive == null
                ? "This workstation has left the platform."
                : "This workstation's side is removed, but its device " + SafeText.line(peerStillActive)
                        + " is STILL ACTIVE: revoke it on the network-access page.");
        context.out().println("To join again, mint a fresh onboarding token and run:");
        context.out().println("  " + REJOIN.formatted(domain));
        return 0;
    }

    /**
     * The device and the companion: {@code down --revoke}'s two halves. Docker is checked first, so a
     * machine that cannot remove its companion keeps its peer; the revoke runs before the companion
     * goes. Answers the peer id when it could not be revoked and {@code --force} went on regardless.
     */
    private String leaveNetwork(CliContext context, Joined joined) throws CliFailure, InterruptedException {
        boolean docker = true;
        try {
            NetworkAccessCommand.dockerOnPath(context);
        } catch (CliFailure missing) {
            if (!force) {
                throw stopped(missing, "the companion cannot be removed without Docker");
            }
            docker = false;
            context.err().println("warning: " + missing.getMessage() + " The companion's container and volume stay; "
                    + "remove them with `docker rm -f qits-network-access-companion` and `docker volume rm "
                    + "qits-network-access-companion` later.");
        }
        String peerStillActive = null;
        String peerId = joined.peerId();
        if (peerId != null) {
            try {
                NetworkAccessCommand.revokePeer(context, null, peerId);
            } catch (CliFailure refused) {
                if (!force) {
                    throw stopped(refused, "the device " + SafeText.line(peerId) + " could not be revoked");
                }
                peerStillActive = peerId;
                context.err().println("warning: the device " + SafeText.line(peerId) + " could not be revoked ("
                        + SafeText.line(String.valueOf(refused.getMessage()).lines().findFirst().orElse(""))
                        + "); --force removes this machine's side anyway, and the device stays active until it is "
                        + "revoked on the network-access page.");
            }
        }
        if (joined.session()) {
            // While the session is still there: the git host's address comes from its idp.
            NetworkAccessCommand.gitFollows(context, null);
        }
        if (docker) {
            NetworkAccessCommand.removeCompanion(context, joined.access(), true);
            context.out().println("the companion is removed; platform calls go direct");
        } else {
            try {
                AccessState.delete(context.sessionFile().directory());
            } catch (IOException e) {
                throw new CliFailure("Cannot delete " + context.sessionFile().directory().resolve(AccessState.FILE_NAME)
                        + ": " + e.getMessage(), CliFailure.FAILED);
            }
        }
        NetworkAccessCommand.daemonProxyReminder(context, joined.access());
        return peerStillActive;
    }

    /** A refusal before anything was removed: its own message, then that nothing was, and what --force does. */
    private static CliFailure stopped(CliFailure cause, String what) {
        return new CliFailure(cause.getMessage() + System.lineSeparator() + "Nothing was removed: " + what
                + ". Fix that and run `qits offboarding` again, or pass --force to remove this machine's side "
                + "anyway (the device then stays active until it is revoked on the network-access page).",
                cause.exitCode());
    }

    private List<String> plan(CliContext context, SessionFile store, GitCredentialFile git, Joined joined) {
        List<String> plan = new ArrayList<>();
        if (joined.access().isPresent()) {
            String peerId = joined.peerId();
            if (peerId != null) {
                plan.add("revoke the device " + SafeText.line(peerId) + " at network-access, through the companion");
            }
            NetworkAccessCommand.revokeDryRunLines(context).forEach(line -> plan.add("run " + line));
            plan.add("delete " + store.directory().resolve(AccessState.FILE_NAME));
        }
        RegistryLogout.daemonPlan(context.env(), store).ifPresent(plan::add);
        plan.addAll(RegistryLogout.plan(store.directory()));
        if (joined.git()) {
            plan.add("delete " + git.path() + " (the Git sign-in)");
        }
        if (joined.session()) {
            plan.add("delete " + store.path() + " (the session of `qits login`)");
        }
        return plan;
    }

    /** --yes, else a yes typed on the terminal; with no terminal, a refusal. */
    private void confirm(CliContext context, List<String> plan) throws CliFailure {
        if (yes) {
            return;
        }
        if (!TERMINAL.test(context)) {
            throw new CliFailure("qits offboarding asks before it removes anything, and there is no terminal to ask "
                    + "on: pass --yes (or --dry-run to see what it would do).", CliFailure.USAGE);
        }
        context.out().println("This workstation leaves the platform:");
        plan.forEach(line -> context.out().println("- " + line));
        context.out().print("Type yes to leave: ");
        context.out().flush();
        String answer;
        try {
            answer = new BufferedReader(new InputStreamReader(context.in(), StandardCharsets.UTF_8)).readLine();
        } catch (IOException e) {
            throw new CliFailure("Cannot read your answer: " + e.getMessage(), CliFailure.FAILED);
        }
        if (answer == null || !answer.strip().equalsIgnoreCase("yes")) {
            throw new CliFailure("Nothing was removed.", CliFailure.FAILED);
        }
    }

    /**
     * The platform's domain, for the line that joins again: access.json's edge domain, else the session's
     * idp host ({@code idp.qits.<domain>}), else QITS_DOMAIN, else a placeholder.
     */
    static String domain(CliContext context, SessionFile store, Joined joined) {
        Optional<String> edge = joined.access().map(AccessState::domain).filter(d -> !d.isBlank());
        if (edge.isPresent()) {
            return SafeText.line(edge.get());
        }
        try {
            Optional<Session> session = store.read();
            if (session.isPresent()) {
                String host = URI.create(session.get().idpUrl()).getHost();
                if (host != null && host.startsWith("idp.qits.")) {
                    return SafeText.line(host.substring("idp.qits.".length()));
                }
            }
        } catch (IOException | RuntimeException unreadable) {
            // The next source.
        }
        String told = context.env().get("QITS_DOMAIN");
        return told == null || told.isBlank() ? "<domain>" : SafeText.line(told.strip());
    }
}
