package eu.wohlben.qits.cli.access.networkaccess;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.cli.access.git.GitOrigin;
import eu.wohlben.qits.cli.access.git.GitCompanionLine;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.CompanionProxy;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;
import eu.wohlben.qits.cli.access.registry.RegistryLogins;
import eu.wohlben.qits.cli.access.registry.RegistryState;
import eu.wohlben.qits.cli.access.update.QitsVersion;
import eu.wohlben.qits.cli.session.Mode;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import eu.wohlben.qits.containers.driver.docker.DockerArgv;
import eu.wohlben.qits.containers.driver.docker.HostRunArgv;
import eu.wohlben.qits.containers.driver.spec.HostRunSpec;
import picocli.CommandLine;

import java.io.IOException;
import java.net.InetAddress;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.time.Instant;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Optional;
import java.util.function.Supplier;
import java.util.regex.Pattern;

/**
 * {@code qits network-access}: this workstation onto the platform's private network, through the
 * WireGuard gateway that holds the tunnel (epic qits-1977).
 * {@code up} runs the companion — a userspace WireGuard tunnel with a CONNECT proxy in front, from
 * the image GET /companion names — registers it as a device peer of the signed-in person, and
 * records it in {@code access.json}, after which every platform call goes through it ({@link
 * CompanionProxy}). Local commands: they run docker on the caller's machine, so the MCP service
 * does not serve them, and only a workstation has a use for them.
 */
@TuiCommand(interaction = Interaction.LOCAL)
@CommandLine.Command(name = "network-access", mixinStandardHelpOptions = true,
        subcommands = {NetworkAccessCommand.UpCommand.class, NetworkAccessCommand.DownCommand.class,
                NetworkAccessCommand.StatusCommand.class, NetworkAccessReads.PeersCommand.class,
                NetworkAccessReads.NodesCommand.class, NetworkAccessReads.EdgeCommand.class,
                NetworkAccessReads.ConfigCommand.class, NetworkAccessReads.DeleteEdgeCommand.class},
        description = {"Reach the platform's private apps from this workstation: `up` runs the network-access "
                + "companion in Docker, a WireGuard tunnel to the platform's WireGuard gateway (qits-gateway) with "
                + "a proxy on 127.0.0.1:47813, "
                + "and from then on every qits command, and a browser too, dials the platform's hosts through it.",
                "The companion's state is the Docker volume qits-network-access-companion (its private key "
                        + "never leaves it) and $XDG_CONFIG_HOME/qits/access.json (the peer and the proxy).",
                "A browser reaches the same tunnel through the companion's proxy auto-config file: set its "
                        + "proxy auto-config URL to http://127.0.0.1:47813/proxy.pac.",
                "peers, nodes, edge and config read what the network-access page shows: the peers in three "
                        + "lists (platform managed, qits clients, managed by hand), the joined execution "
                        + "targets, the WireGuard gateway the tunnels end at, and a device's WireGuard config.",
                "delete-edge deletes one stale tunnel endpoint row."},
        footerHeading = "%nNotes:%n",
        footer = {"- up, down and status are workstation commands, signed in as a person: with QITS_TOKEN or "
                + "inside the platform they refuse, because host containers reach the platform's services over "
                + "the overlay. The exception is "
                + "`up --dry-run` and `down --dry-run`, which also run with QITS_TOKEN: they run nothing and only "
                + "print the docker commands, which is how a workspace live-checks this command.",
                "- Registering a device takes qits:admin.",
                "- QITS_NETWORK_ACCESS_PROXY=<url> names the companion's address instead of access.json's, and "
                        + "QITS_NETWORK_ACCESS_PROXY=off sends every call direct.",
                "- Only https and wss calls to hosts under the platform's domain go through the companion; "
                        + "loopback and every QITS_URL_* address go direct. When the companion does not answer, "
                        + "calls go direct with one warning.",
                "- Git follows too, for the git host only and with no command of its own: when `qits git-login "
                        + "--configure` set Git up for it, `up` sets that host's http.<origin>.proxy in your --global "
                        + "Git config to the companion and `down` unsets it, `qits session-daemon` keeps the line in "
                        + "step while it runs (reconnects included), and `qits git-credential` repairs it on the next "
                        + "fetch."})
public class NetworkAccessCommand implements Runnable {

    /** The container, and the volume that keeps its key across recreations. */
    static final String CONTAINER = "qits-network-access-companion";
    static final String VOLUME = "qits-network-access-companion";

    /**
     * The companion's proxy listens unauthenticated on every address of its container, so it is
     * published on host loopback only: never a bare {@code 47813:47813}, never {@code 0.0.0.0}.
     */
    static final String PUBLISH = "127.0.0.1:47813:47813";

    static final Duration HEALTHY_WITHIN = Duration.ofSeconds(20);
    static final Duration HEALTH_POLL = Duration.ofMillis(500);

    /**
     * How long one docker call may take before it is killed and the command fails: the pull, which
     * may move a whole image, and every other call. Not final so a test can shorten them.
     */
    static Duration PULL_WITHIN = Duration.ofMinutes(10);
    static Duration DOCKER_WITHIN = Duration.ofSeconds(60);

    /** What `down` without --revoke prints last: the next `up` has no companion to reach network-access through. */
    static final String LATER_UP = "a later `up` needs a running tunnel to reach network-access, or the by-hand "
            + "path: see qits-network-access-service's README, \"Joining by hand\"";

    static final String NOT_HERE = "qits network-access is for a workstation: host containers reach the "
            + "platform's services over the overlay.";

    private static final Pattern LABEL = Pattern.compile("[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?");
    private static final Pattern PUBLIC_KEY = Pattern.compile("[A-Za-z0-9+/]{43}=");
    private static final Pattern REGISTRY_REFUSED =
            Pattern.compile("(?i)unauthorized|denied|authentication required|credentials required|\\b401\\b"
                    + "|no basic auth credentials");
    private static final ObjectMapper JSON = new ObjectMapper();

    /**
     * The management of a peer a qits client keeps current (qits-3503): this CLI, which brings the companion
     * onto each new config, or the qits Android app. network-access answers it as CLIENT (qits-2749) and
     * still accepts the old name CLI for ever; {@link #management} reads both as this value. createPeer
     * keeps SENDING "CLI", which every network-access release accepts; switch to CLIENT once the release
     * that accepts it is the oldest one in use.
     */
    static final String CLI = "CLI";

    /** The name network-access answers the client management by since qits-2749. */
    static final String CLIENT = "CLIENT";

    /** This CLI's version, written to access.json by `up`; a test names its own. */
    static Supplier<Optional<String>> CLI_VERSION = QitsVersion::current;

    @CommandLine.Option(names = "--network-access-url", paramLabel = "<url>", scope = CommandLine.ScopeType.INHERIT,
            description = "The network-access service's base URL, without /network-access. Default: "
                    + "QITS_NETWORK_ACCESS_URL, else the session's idp address with `idp` swapped for "
                    + "`network-access`.")
    String networkAccessUrl;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    static void workstationOnly(CliContext context) throws CliFailure {
        workstationOnly(context, false);
    }

    /**
     * A dry run also runs with QITS_TOKEN: it runs no docker and changes nothing, it only reads GET
     * /companion, which an agent's token may, so it is the one way a workspace checks the verb live.
     * Inside the platform it still refuses: there is no caller's machine to print commands for.
     */
    static void workstationOnly(CliContext context, boolean dryRun) throws CliFailure {
        Mode mode = context.mode();
        if (mode != Mode.WORKSTATION && !(dryRun && mode == Mode.EDGE_TOKEN)) {
            throw new CliFailure(NOT_HERE, CliFailure.USAGE);
        }
    }

    /** What a dry run prints: its first line, then every argv as a person would paste it, in run order. */
    static void printDryRun(CliContext context, String heading, List<List<String>> argvs) {
        context.out().println(heading);
        argvs.forEach(argv -> context.out().println(Docker.line(argv)));
    }

    NetworkAccessApi api(CliContext context) throws CliFailure, InterruptedException {
        return api(context, networkAccessUrl);
    }

    /** {@link #api(CliContext)} for {@code networkAccessUrl}, the --network-access-url of whoever asks. */
    static NetworkAccessApi api(CliContext context, String networkAccessUrl) throws CliFailure, InterruptedException {
        // Through the companion, as every platform call is: qits-network-access is a private app
        // (qits-2740), so on a workstation it answers only through a companion that is up. With none
        // answering, CompanionProxy goes direct (and never proxies in the token or in-platform home),
        // which is why `up` makes every call before it replaces the old companion, and `down`
        // before it removes it.
        return new NetworkAccessApi(new PlatformClient(context.credential()),
                PlatformUrls.networkAccess(networkAccessUrl, context.env(), context.idpUrl()));
    }

    /**
     * The page a person manages their devices on: qits-network-access-service serves
     * qits-network-access-frontend at {@code /} of its own host (qits-2361). Not a door of {@link
     * NetworkAccessApi}, so no contract row has to reach it.
     */
    String page(CliContext context) throws CliFailure, InterruptedException {
        return PlatformUrls.networkAccess(networkAccessUrl, context.env(), context.idpUrl()) + "/";
    }

    static Path directory(CliContext context) {
        return context.sessionFile().directory();
    }

    /** Where the companion answers on this machine: QITS_NETWORK_ACCESS_PROXY when it names one. */
    static String address(CliContext context) {
        String told = context.env().get(CompanionProxy.VARIABLE);
        return told == null || told.isBlank() || told.strip().equalsIgnoreCase("off")
                ? CompanionProxy.DEFAULT_ADDRESS : told.strip();
    }

    /** {@code <address>/proxy.pac}: the companion's GET /proxy.pac, trimmed of a trailing slash first. */
    static String pacUrl(String address) {
        String trimmed = address.strip();
        while (trimmed.endsWith("/")) {
            trimmed = trimmed.substring(0, trimmed.length() - 1);
        }
        return trimmed + "/proxy.pac";
    }

    /** The one sentence every command prints once it knows the companion's address. */
    static String browsersLine(String address) {
        return "browsers: set the proxy auto-config URL to " + pacUrl(address);
    }

    /**
     * Git onto the companion, or off it (qits-2743): {@code proxy} set for {@code up}, null for
     * {@code down}, through {@link GitCompanionLine}, which keeps the git host's {@code
     * http.<origin>.proxy} in the person's {@code --global} Git config, only where {@code qits
     * git-login --configure} set Git up for that host. Never fails the command: the companion is up
     * or down either way, and a Git that cannot be configured is one warning.
     */
    public static void gitFollows(CliContext context, String proxy) {
        try {
            String origin = GitOrigin.normalize(PlatformUrls.gitHost(null, context.env(), context.idpUrl()));
            GitCompanionLine.Result result = GitCompanionLine.sync(origin, proxy, context.env());
            result.line(proxy).ifPresent(line -> (result.change() == GitCompanionLine.Change.NO_GIT
                    ? context.err() : context.out()).println(line));
        } catch (CliFailure | IllegalArgumentException failed) {
            context.err().println("warning: could not tell the git host to keep Git's proxy in step with the "
                    + "companion: " + SafeText.line(String.valueOf(failed.getMessage())));
        } catch (InterruptedException interrupted) {
            Thread.currentThread().interrupt();
        }
    }

    /**
     * npm and Maven onto the companion, or off it (qits-2810): once {@code qits registry-login
     * --configure} set them up ({@code registries.json} exists), the registry blocks are written again
     * with the current session token, and they name the companion exactly while {@code access.json}
     * names its proxy — so this runs after {@code up} wrote it and after {@code down} dropped it.
     * Without {@code registries.json} it does nothing and says nothing. Never fails the command, as
     * {@link #gitFollows} does not.
     */
    static void registryFollows(CliContext context) {
        RegistryLogins logins = new RegistryLogins(directory(context));
        try {
            Optional<RegistryState> state = logins.state();
            if (state.isEmpty()) {
                return;
            }
            List<RegistryLogins.FileChange> changes = logins.apply(state.get(),
                    context.tokens().session().accessToken(), false, false);
            changes.stream().flatMap(c -> c.warnings().stream()).distinct().forEach(context.err()::println);
            for (RegistryLogins.FileChange change : changes) {
                context.out().println((change.changed() ? "Updated " : "Up to date: ") + change.path());
            }
        } catch (IOException | CliFailure failed) {
            context.err().println("warning: could not bring npm and Maven in step with the companion: "
                    + SafeText.line(String.valueOf(failed.getMessage())) + "; `qits registry-login` writes them again");
        } catch (InterruptedException interrupted) {
            Thread.currentThread().interrupt();
        }
    }

    public static Optional<AccessState> state(CliContext context) throws CliFailure {
        try {
            return AccessState.read(directory(context));
        } catch (IOException e) {
            throw new CliFailure(e.getMessage(), CliFailure.FAILED);
        }
    }

    /**
     * A companion run as the driver renders it: {@code head}'s mode and options, then what every
     * companion run takes before its image (its user, its entrypoint, its volume), then {@code mode}.
     * The driver's belts refuse a served user, entrypoint or image that could be read as a flag.
     */
    static List<String> companionRun(String bin, HostRunSpec.Builder head, Companion companion, String mode)
            throws CliFailure {
        try {
            return HostRunArgv.render(bin, head.user(companion.user()).entrypoint(companion.entrypoint())
                    .volume(VOLUME + ":/state").args(mode).build());
        } catch (IllegalArgumentException refused) {
            throw new CliFailure("GET /network-access/api/companion answered a companion this command will not "
                    + "run: " + SafeText.line(refused.getMessage()) + ".", CliFailure.FAILED);
        }
    }

    /** The docker runs of one companion, rendered through the driver's belts before any of them runs. */
    record Runs(List<String> volumeCreate, List<String> keygen, List<String> configure, List<String> rm,
            List<String> start) {
        static Runs of(String bin, Companion companion) throws CliFailure {
            String ref = companion.reference();
            return new Runs(DockerArgv.volumeCreate(bin, VOLUME),
                    companionRun(bin, HostRunSpec.removed(ref), companion, "keygen"),
                    companionRun(bin, HostRunSpec.removed(ref).interactive(), companion, "configure"),
                    DockerArgv.rm(bin, CONTAINER),
                    companionRun(bin, HostRunSpec.detached(CONTAINER, ref).restart("unless-stopped")
                            .publish(PUBLISH), companion, "run"));
        }
    }

    /**
     * Who keeps {@code peer}'s config current: its {@code management}, or for a service older than
     * qits-3503, PLATFORM for a NODE and MANUAL for anything else. CLI and CLIENT are one management
     * (a qits client keeps the config current) and both read as {@link #CLI}.
     */
    static String management(JsonNode peer) {
        String management = peer.path("management").asText("");
        if (CLIENT.equals(management)) {
            return CLI;
        }
        if (!management.isBlank()) {
            return management;
        }
        return "NODE".equals(peer.path("kind").asText()) ? "PLATFORM" : "MANUAL";
    }

    /**
     * {@code peer}, claimed as a client connection when it is not one yet (qits-3503): a device this CLI
     * registered before peers carried their management. A peer managed as CLI or as CLIENT is already
     * kept by a qits client and is not claimed. A refusal is one warning: the tunnel works
     * either way, and the next run tries again.
     */
    static JsonNode claimed(CliContext context, NetworkAccessApi api, JsonNode peer) throws InterruptedException {
        if (CLI.equals(management(peer))) {
            return peer;
        }
        String peerId = peer.path("id").asText("");
        try {
            JsonNode claimed = api.claimPeer(peerId);
            context.out().println("peer " + SafeText.line(peerId) + " is now a CLI connection: this CLI keeps "
                    + "its config current");
            return claimed;
        } catch (CliFailure refused) {
            context.err().println("warning: could not mark peer " + SafeText.line(peerId) + " as a CLI connection: "
                    + SafeText.line(String.valueOf(refused.getMessage())) + "; the next run tries again");
            return peer;
        }
    }

    /** What GET /companion answers. */
    record Companion(String image, String version, String entrypoint, String user) {
        String reference() {
            return image + ":" + version;
        }

        /**
         * {@code <image>:<version>}, loaded into Docker by hand, as a companion run with the entrypoint
         * and user every companion image has (qits-network-access-service's README, "The companion"):
         * what {@code qits onboarding --companion-image} runs, since before the join nothing answers
         * GET /companion (qits-4233).
         */
        static Companion byHand(String reference) throws CliFailure {
            String ref = reference == null ? "" : reference.strip();
            int colon = ref.lastIndexOf(':');
            if (colon <= ref.lastIndexOf('/') || colon == ref.length() - 1
                    || !ref.matches("[A-Za-z0-9._:/@+-]+")) {
                throw new CliFailure("--companion-image must be <image>:<version>, e.g. "
                        + "registry.qits.<domain>/qits/qits-network-access:<version>.", CliFailure.USAGE);
            }
            return new Companion(ref.substring(0, colon), ref.substring(colon + 1), COMPANION_ENTRYPOINT,
                    COMPANION_USER);
        }

        static Companion of(JsonNode answer) throws CliFailure {
            List<String> values = new ArrayList<>();
            for (String field : List.of("image", "version", "entrypoint", "user")) {
                String value = answer.path(field).asText("").strip();
                if (value.isEmpty() || !value.matches("[A-Za-z0-9._:/@+-]+")) {
                    throw new CliFailure("GET /network-access/api/companion answered no usable " + field + ".",
                            CliFailure.FAILED);
                }
                values.add(value);
            }
            return new Companion(values.get(0), values.get(1), values.get(2), values.get(3));
        }
    }

    /** Every companion image's entrypoint and user, as GET /companion answers them. */
    static final String COMPANION_ENTRYPOINT = "/work/companion/qits-access-companion";
    static final String COMPANION_USER = "65532:65532";

    /**
     * The peer a companion's key is registered as, and the tunnel its {@code configure} takes ({@code
     * {peerId, tunnelIp, edge}}): what {@link Enrollment} answers.
     */
    public record Enrolled(String peerId, String name, String tunnelIp, JsonNode tunnel) {
    }

    /**
     * How a companion's key becomes a peer (qits-4233): {@code up} and {@code status} register it, or
     * keep the saved one, with the signed-in person's bearer; {@code qits onboarding} redeems a
     * one-time token for it with none. Everything before (the image, the key) and after (configure,
     * start, access.json) is {@link UpCommand#connect}'s, the same for both.
     */
    @FunctionalInterface
    public interface Enrollment {
        Enrolled enroll(String publicKey) throws CliFailure, InterruptedException;
    }

    /** What every failure before the redeem ends with: the single-use token is still good. */
    static final String UNUSED = "Nothing was redeemed: the token is still unused.";

    /**
     * {@code qits onboarding}'s join (qits-4233): {@code up}'s companion on a peer {@code enrollment}
     * makes, on a workstation that is not joined yet. Docker, the companion and its image are made sure
     * of before {@code enrollment} runs, because the one-time token it spends cannot be spent twice:
     * a failure up to there leaves the token unused and nothing behind but the image. The companion is
     * {@code companionImage} when given (an image in Docker already); else the one GET /companion names
     * when a session can ask network-access; else the newest one qits-artifacts serves on the public
     * host {@code publicOrigin} ({@link PublicCompanion}), downloaded and loaded unless Docker has it.
     * A null {@code device} is this machine's short host name.
     */
    public static int join(CliContext context, String device, String companionImage, String publicOrigin,
            Enrollment enrollment) throws CliFailure, InterruptedException {
        workstationOnly(context);
        device = device == null ? defaultName() : device.strip();
        if (!LABEL.matcher(device).matches()) {
            throw new CliFailure("--name must be a DNS label: lower-case letters, digits and inner dashes, "
                    + "at most 63.", CliFailure.USAGE);
        }
        Optional<String> joined = state(context).map(AccessState::peerId).filter(id -> !id.isBlank());
        if (joined.isPresent()) {
            throw new CliFailure("This workstation has joined already, as peer " + SafeText.line(joined.get())
                    + " (" + directory(context).resolve(AccessState.FILE_NAME) + "): `qits network-access status` "
                    + "keeps it current. To join it anew, run `qits network-access down --revoke` (or `qits "
                    + "offboarding`, which also signs this machine out) first. "
                    + "The token was not used.", CliFailure.USAGE);
        }
        Docker docker = UpCommand.dockerReady(context);
        Companion companion;
        try {
            companion = companionImage != null && !companionImage.isBlank() ? Companion.byHand(companionImage)
                    : served(context).orElse(null);
            if (companion == null) {
                companion = PublicCompanion.ensure(docker, publicOrigin, context.err());
            }
        } catch (CliFailure failed) {
            throw new CliFailure(failed.getMessage() + " " + UNUSED, failed.exitCode());
        }
        String[] peerId = new String[1];
        try {
            return UpCommand.connect(context, docker, companion, device, publicKey -> {
                Enrolled enrolled = enrollment.enroll(publicKey);
                peerId[0] = enrolled.peerId();
                return enrolled;
            });
        } catch (CliFailure failed) {
            if (peerId[0] == null) {
                // Nothing joined: the key this run made goes with its volume. Absent or in use is fine.
                docker.run(DockerArgv.volumeRm(docker.bin(), VOLUME), null, DOCKER_WITHIN);
                throw failed;
            }
            throw new CliFailure(failed.getMessage() + System.lineSeparator() + "The token is spent: peer "
                    + SafeText.line(peerId[0]) + " is enrolled. Once the cause above is fixed, `qits network-access "
                    + "up` brings the companion up on it if the companion answers; otherwise ask whoever minted the "
                    + "token to revoke that peer on the network-access page and mint a fresh one.", failed.exitCode());
        }
    }

    /**
     * The companion GET /companion names, when a session can ask network-access; empty without a
     * session, or when it does not answer (before a join it is out of reach: a private app).
     */
    private static Optional<Companion> served(CliContext context) throws InterruptedException {
        if (!UpCommand.signedIn(context)) {
            return Optional.empty();
        }
        try {
            NetworkAccessApi api = new NetworkAccessApi(new PlatformClient(context.credential()),
                    PlatformUrls.networkAccess(null, context.env(), context.idpUrl()));
            return Optional.of(Companion.of(api.companion()));
        } catch (CliFailure unanswered) {
            context.err().println("network-access does not say which companion to run ("
                    + SafeText.line(String.valueOf(unanswered.getMessage()).lines().findFirst().orElse(""))
                    + "); taking the public one");
            return Optional.empty();
        }
    }

    /** {@link #defaultName}, for {@code qits onboarding}, which names the device before the join. */
    public static String machineName() {
        return defaultName();
    }

    /** {@code hostname -s}, lowercased and made a DNS label. */
    static String defaultName() {
        String host = "";
        try {
            host = Files.readString(Path.of("/proc/sys/kernel/hostname"), StandardCharsets.UTF_8).strip();
        } catch (IOException | RuntimeException noProc) {
            // Not Linux, or no /proc: ask the JDK.
        }
        if (host.isEmpty()) {
            try {
                host = InetAddress.getLocalHost().getHostName();
            } catch (IOException | RuntimeException unknown) {
                host = "";
            }
        }
        return label(host);
    }

    /** The short host name as a DNS label: lower case, [a-z0-9-], no outer dash, at most 63; else workstation. */
    static String label(String host) {
        String shortName = host == null ? "" : host.strip();
        int dot = shortName.indexOf('.');
        if (dot >= 0) {
            shortName = shortName.substring(0, dot);
        }
        String label = shortName.toLowerCase(Locale.ROOT).replaceAll("[^a-z0-9-]+", "-").replaceAll("-{2,}", "-");
        if (label.length() > 63) {
            label = label.substring(0, 63);
        }
        label = label.replaceAll("^-+", "").replaceAll("-+$", "");
        return label.isEmpty() ? "workstation" : label;
    }

    @CommandLine.Command(name = "up", mixinStandardHelpOptions = true,
            description = {"Run the network-access companion and send this workstation's platform calls, and a "
                    + "browser's, through it. Gets the image the platform names, makes the companion's key, "
                    + "registers it as a CLI connection of yours (once: a later `up` reuses it), hands it its tunnel "
                    + "and starts it, published on 127.0.0.1:47813 only.",
                    "Running it again, or `status`, brings the companion onto the current config and the image "
                            + "the platform names now. A device this CLI registered before peers carried how they "
                            + "are managed is marked a CLI connection on the way.",
                    "The image comes the first way that works: an image already in Docker is used as it is; else, "
                            + "while a companion is running, this command fetches the image through it and hands "
                            + "it to `docker load`, since the Docker daemon itself never goes through the "
                            + "companion; else `docker pull`.",
                    "qits commands dial the companion's CONNECT proxy directly; a browser instead needs its "
                            + "proxy auto-config URL set to http://127.0.0.1:47813/proxy.pac, which this command "
                            + "prints once the companion is up.",
                    "Git follows for the git host alone, once `qits git-login --configure` set it up: `up` sets "
                            + "http.<git host>.proxy to the companion.",
                    "npm and Maven follow the same way, once `qits registry-login --configure` set them up: `up` "
                            + "writes their blocks again, now with the companion as their https proxy."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits network-access up",
                    "  qits network-access up --name laptop",
                    "  qits network-access up --dry-run",
                    "",
                    "- --dry-run runs no docker, registers no device and writes no file: it reads the companion "
                            + "the platform names and prints, in order, the docker commands `up` would run, the "
                            + "image's download as one # line first. It needs no Docker, and runs with QITS_TOKEN "
                            + "too.",
                    "- Needs Docker. The image is fetched through a running companion with your session's token. "
                            + "With none running, `docker pull` needs a daemon that reaches the registry, with its "
                            + "login from `qits registry-login --configure`. Otherwise start the old companion "
                            + "(docker start qits-network-access-companion), or load the image by hand as "
                            + "qits-network-access-service's README, \"Joining by hand\", says (ssh <server> docker "
                            + "save <image> | docker load), and run `up` again.",
                    "- Registering the device takes qits:admin.",
                    "- network-access is a private app: `up` reaches it through the companion already running, "
                            + "and makes all its calls before it replaces that companion. With none running, see "
                            + "qits-network-access-service's README, \"Joining by hand\"."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The companion is up and healthy.",
                    "1:The platform refused, docker failed, or the companion did not become healthy in 20 s.",
                    "2:Used wrongly, not signed in, or not on a workstation (with --dry-run: inside the platform).",
                    "3:Docker is missing or not running, or the registry refused the image: run `qits registry-login --configure`."})
    public static class UpCommand extends PlatformCommand {

        /**
         * What {@code up} asks for the host link's MTU toward the gateway, replaced by a test that
         * wants a canned {@link LinkMtu.Measurement} instead of a real probe.
         */
        static LinkMtu LINK_MTU = LinkMtu.DEFAULT;

        /** Where {@code up} reaches the registry through a companion; a test hands its own fake registry. */
        static CompanionImage.Route REGISTRY = CompanionImage.COMPANION;

        @CommandLine.ParentCommand
        NetworkAccessCommand parent;

        @CommandLine.Option(names = "--name", paramLabel = "<label>",
                description = "The device's name, a DNS label. Default: this machine's short host name.")
        String name;

        @CommandLine.Option(names = "--dry-run",
                description = "Run nothing and register nothing; print the docker commands `up` would run.")
        boolean dryRun;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            workstationOnly(context, dryRun);
            String device = name == null ? defaultName() : name.strip();
            if (!LABEL.matcher(device).matches()) {
                throw new CliFailure("--name must be a DNS label: lower-case letters, digits and inner dashes, "
                        + "at most 63.", CliFailure.USAGE);
            }
            if (dryRun) {
                String bin = Docker.binOrName(context.env());
                Companion companion = Companion.of(parent.api(context).companion());
                // Rendered as `up` renders them, so a companion the belts refuse is refused here too.
                Runs runs = Runs.of(bin, companion);
                String ref = companion.reference();
                context.out().println("dry run: nothing ran; up would run these docker commands, in order, and "
                        + "register the device " + device + " between keygen and configure:");
                context.out().println("# if " + ref + " is absent: fetch it through the companion at "
                        + dryRunCompanion(context) + " and docker load it, else docker pull " + ref);
                List.of(runs.volumeCreate(), runs.keygen(), runs.configure(), runs.rm(), runs.start())
                        .forEach(argv -> context.out().println(Docker.line(argv)));
                context.out().println("up also passes -e QITS_COMPANION_LINK_MTU=<MTU of the host interface "
                        + "toward the gateway> to the run container");
                return 0;
            }
            Docker docker = dockerReady(context);
            NetworkAccessApi api = parent.api(context);
            return connect(context, parent, docker, api, Companion.of(api.companion()), device);
        }

        /** Docker on PATH and answering, or a failure that says to install or start it. */
        static Docker dockerReady(CliContext context) throws CliFailure, InterruptedException {
            Docker docker = Docker.of(context.env());
            Docker.Result version = docker.run(DockerArgv.version(docker.bin(), null), null, DOCKER_WITHIN);
            if (!version.ok()) {
                throw new CliFailure("Docker does not answer (`docker version`: " + version.said()
                        + "): install or start Docker.", Docker.NOT_READY);
            }
            return docker;
        }

        /**
         * What {@code up} does after its checks, and what {@code status} does to bring a companion
         * current (qits-3503): gets the image, keeps the saved peer (claiming it as a CLI connection
         * when it is not one yet) or registers a new one as a CLI connection, hands the companion the
         * current tunnel and starts it again.
         */
        static int connect(CliContext context, NetworkAccessCommand parent, Docker docker, NetworkAccessApi api,
                Companion companion, String device) throws CliFailure, InterruptedException {
            return connect(context, docker, companion, device, publicKey -> {
                Optional<AccessState> saved = state(context);
                JsonNode peer = saved.map(AccessState::peerId).isPresent()
                        ? kept(api, saved.get().peerId(), publicKey) : null;
                if (peer != null) {
                    peer = claimed(context, api, peer);
                } else {
                    try {
                        peer = api.createPeer(device, publicKey, CLI);
                    } catch (CliFailure refused) {
                        if (refused.status() == 409) {
                            throw new CliFailure(refused.getMessage() + System.lineSeparator()
                                    + "This companion's key, or the name " + device + ", is already an active "
                                    + "device. Revoke that device at " + parent.page(context) + ", or pass another "
                                    + "--name.", CliFailure.FAILED);
                        }
                        throw refused;
                    }
                }
                String peerId = peer.path("id").asText("");
                if (peerId.isBlank()) {
                    throw new CliFailure("The network-access service answered a peer with no id.", CliFailure.FAILED);
                }
                JsonNode tunnel = api.peerTunnel(peerId);
                return new Enrolled(peerId, peer.path("name").asText(device),
                        tunnel.path("tunnelIp").asText(peer.path("tunnelIp").asText("")), tunnel);
            });
        }

        /**
         * {@link #connect(CliContext, NetworkAccessCommand, Docker, NetworkAccessApi, Companion, String)}
         * with the peer coming from {@code enrollment}: the image, the key, the peer, then configure and
         * start, and access.json. Shared by {@code up}, {@code status} and {@code qits onboarding}.
         */
        static int connect(CliContext context, Docker docker, Companion companion, String device,
                Enrollment enrollment) throws CliFailure, InterruptedException {
            // Rendered before anything runs, so a companion the belts refuse is refused before a pull.
            Runs runs = Runs.of(docker.bin(), companion);
            String ref = companion.reference();
            // Before any call that may replace the companion: the image may come through it.
            obtain(context, docker, companion);
            must(docker, runs.volumeCreate());
            Docker.Result key = must(docker, runs.keygen());
            String publicKey = lastLine(key.out());
            if (!PUBLIC_KEY.matcher(publicKey).matches()) {
                throw new CliFailure("`" + Docker.line(runs.keygen()) + "` printed no public key.", CliFailure.FAILED);
            }

            Path directory = directory(context);
            Enrolled enrolled = enrollment.enroll(publicKey);
            String peerId = enrolled.peerId();
            JsonNode tunnel = enrolled.tunnel();
            Optional<Integer> linkMtu = linkMtu(context, tunnel);
            String tunnelJson;
            try {
                tunnelJson = JSON.writeValueAsString(tunnel);
            } catch (IOException impossible) {
                throw new CliFailure("cannot write the tunnel answer", CliFailure.FAILED);
            }
            Docker.Result configured = docker.run(runs.configure(), tunnelJson, DOCKER_WITHIN);
            if (!configured.ok()) {
                throw failed(runs.configure(), configured);
            }

            // Every network-access call is made by now: they may have gone through the very
            // companion this removes. Absent is fine: the first `up` has nothing to remove.
            docker.run(runs.rm(), null, DOCKER_WITHIN);
            // Rebuilt rather than reused: the MTU is only known now, after the tunnel answered, and
            // only the detached run takes it — never keygen or configure.
            List<String> toStart = linkMtu.isEmpty() ? runs.start()
                    : companionRun(docker.bin(), HostRunSpec.detached(CONTAINER, ref).restart("unless-stopped")
                            .publish(PUBLISH).env("QITS_COMPANION_LINK_MTU", Integer.toString(linkMtu.get())),
                            companion, "run");
            must(docker, toStart);

            String address = address(context);
            boolean healthy = awaitHealthy(context, address);
            try {
                new AccessState(peerId, healthy ? address : null, companion.image(), companion.version(),
                        CLI_VERSION.get().orElse(null), domain(tunnel)).write(directory);
            } catch (IOException e) {
                throw new CliFailure("Cannot write " + directory.resolve(AccessState.FILE_NAME) + ": "
                        + e.getMessage(), CliFailure.FAILED);
            }
            context.out().println("peer " + SafeText.line(peerId) + " (" + SafeText.line(enrolled.name())
                    + "), tunnel IP " + SafeText.line(enrolled.tunnelIp()));
            context.out().println("companion " + companion.reference() + " on " + address);
            context.out().println(browsersLine(address));
            if (!healthy) {
                throw new CliFailure("The companion did not answer healthy within " + HEALTHY_WITHIN.toSeconds()
                        + " s; platform calls stay direct. `docker logs " + CONTAINER + "` says why.",
                        CliFailure.FAILED);
            }
            context.out().println("platform calls now go through the companion");
            if (signedIn(context)) {
                // Right after `qits onboarding` nobody has signed in yet: no Git or registry login to follow.
                gitFollows(context, address);
                registryFollows(context);
            }
            return 0;
        }

        /** The edge's domain ({@code wohlben.eu}) from a tunnel answer; null when it names none. */
        private static String domain(JsonNode tunnel) {
            String domain = tunnel.path("edge").path("domain").asText("").strip();
            return domain.isEmpty() ? null : domain;
        }

        static boolean signedIn(CliContext context) {
            try {
                return context.sessionFile().read().isPresent();
            } catch (IOException | RuntimeException unreadable) {
                return false;
            }
        }

        /**
         * The companion's image on this Docker (qits-2810), in the first of three ways that applies:
         * it is there already ({@code docker image inspect}), so nothing is downloaded; a companion
         * answers for the registry's host, so this CLI fetches the image through it and {@code docker
         * load}s it ({@link CompanionImage}), because the daemon never goes through the companion;
         * else the daemon pulls it, which works when it reaches the registry some other way.
         */
        private static void obtain(CliContext context, Docker docker, Companion companion)
                throws CliFailure, InterruptedException {
            String ref = companion.reference();
            if (docker.run(DockerArgv.imageInspect(docker.bin(), ref), null, DOCKER_WITHIN).ok()) {
                return;
            }
            Optional<CompanionImage.Registry> registry = REGISTRY.to(CompanionImage.host(companion.image()));
            if (registry.isPresent()) {
                List<String> versionArgv = DockerArgv.version(docker.bin(), "{{.Server.Os}}/{{.Server.Arch}}");
                Docker.Result platform = must(docker, versionArgv);
                new CompanionImage(registry.get(), context.tokens().session().accessToken(), context.err())
                        .load(docker, companion.image(), companion.version(), platform.out().strip(), PULL_WITHIN);
                return;
            }
            List<String> pullArgv = DockerArgv.pull(docker.bin(), ref);
            Docker.Result pull = docker.run(pullArgv, null, PULL_WITHIN);
            if (pull.ok()) {
                return;
            }
            if (REGISTRY_REFUSED.matcher(pull.said()).find()) {
                throw new CliFailure("The registry refused to pull " + ref
                        + ": run `qits registry-login --configure` so Docker gets its login from your qits "
                        + "session, then run `qits network-access up` again.", Docker.NOT_READY);
            }
            throw new CliFailure(failed(pullArgv, pull).getMessage() + System.lineSeparator()
                    + "No network-access companion is running to fetch the image through. Either start the old "
                    + "one (`docker start " + CONTAINER + "`) and run `qits network-access up` again, or load "
                    + "the image by hand as qits-network-access-service's README, \"Joining by hand\", says, e.g. "
                    + "`ssh <server> docker save " + ref + " | docker load`, then run `qits network-access up` again.",
                    CliFailure.FAILED);
        }

        /**
         * The companion a dry run names for the fetch: access.json's proxy on a workstation, else
         * where {@code up} would publish it. Never fails: with QITS_TOKEN there is no session
         * directory to read access.json from.
         */
        private static String dryRunCompanion(CliContext context) {
            if (context.mode() == Mode.WORKSTATION) {
                try {
                    Optional<String> proxy = AccessState.readQuietly(directory(context)).map(AccessState::proxy)
                            .filter(p -> !p.isBlank());
                    if (proxy.isPresent()) {
                        return SafeText.line(proxy.get());
                    }
                } catch (RuntimeException noSession) {
                    // The default address below.
                }
            }
            return address(context);
        }

        /** The saved peer when it is still ACTIVE with this key; null when a new one is needed. */
        private static JsonNode kept(NetworkAccessApi api, String peerId, String publicKey)
                throws CliFailure, InterruptedException {
            try {
                JsonNode peer = api.peer(peerId);
                return "ACTIVE".equals(peer.path("status").asText()) && publicKey.equals(peer.path("publicKey").asText())
                        ? peer : null;
            } catch (CliFailure refused) {
                if (refused.status() == 404) {
                    return null;
                }
                throw refused;
            }
        }

        private static boolean awaitHealthy(CliContext context, String address) throws InterruptedException {
            Instant deadline = context.clock().instant().plus(HEALTHY_WITHIN);
            while (true) {
                Optional<CompanionHealth.Answer> answer = CompanionHealth.ask(address);
                if (answer.isPresent() && answer.get().healthy()) {
                    return true;
                }
                if (!context.clock().instant().isBefore(deadline)) {
                    return false;
                }
                context.sleeper().sleep(HEALTH_POLL);
            }
        }

        private static String lastLine(String out) {
            String[] lines = out.strip().split("\\R");
            return lines.length == 0 ? "" : lines[lines.length - 1].strip();
        }

        /**
         * The host link's MTU toward the WireGuard gateway, printed once measured; empty, with a
         * warning on {@link CliContext#err()}, when nothing could be measured — the companion
         * still starts, it just applies the rule to its own idea of the gateway's MTU instead.
         */
        private static Optional<Integer> linkMtu(CliContext context, JsonNode tunnel) {
            String address = SafeText.line(tunnel.path("edge").path("publicAddress").asText(""));
            int port = tunnel.path("edge").path("listenPort").asInt(0);
            if (address.isBlank() || port <= 0) {
                context.err().println("warning: could not measure the host link toward " + address
                        + ": the tunnel named no gateway address; the companion uses the gateway's MTU");
                return Optional.empty();
            }
            LinkMtu.Measurement measured = LINK_MTU.measure(address, port);
            if (measured instanceof LinkMtu.Measurement.Measured found) {
                context.out().println("companion mtu: host link " + SafeText.line(found.interfaceName())
                        + " " + found.mtu());
                return Optional.of(found.mtu());
            }
            String reason = measured instanceof LinkMtu.Measurement.Unmeasurable unmeasurable
                    ? unmeasurable.reason() : "no measurement";
            context.err().println("warning: could not measure the host link toward " + address + ": "
                    + SafeText.line(reason) + "; the companion uses the gateway's MTU");
            return Optional.empty();
        }
    }

    /**
     * Revokes {@code peerId} at network-access, the first half of {@code down --revoke} and of {@code qits
     * offboarding}. Before the companion goes: network-access is private (qits-2740), so the call goes
     * through the very companion the caller is about to remove. A peer network-access does not know
     * (404) is gone already, which is what was wanted; any other refusal is thrown, before anything is
     * removed.
     */
    public static void revokePeer(CliContext context, String networkAccessUrl, String peerId)
            throws CliFailure, InterruptedException {
        try {
            api(context, networkAccessUrl).revokePeer(peerId);
            context.out().println("peer " + SafeText.line(peerId) + " revoked");
        } catch (CliFailure refused) {
            if (refused.status() != 404) {
                throw refused;
            }
            context.out().println("peer " + SafeText.line(peerId) + " is gone already");
        }
    }

    /**
     * Fails with exit 3, as {@code down} does, when there is no docker on PATH: checked before the
     * revoke, so a machine that cannot remove its companion does not lose its peer first.
     */
    public static void dockerOnPath(CliContext context) throws CliFailure {
        Docker.of(context.env());
    }

    /**
     * The second half of {@code down}, shared with {@code qits offboarding}: the companion's container
     * goes (absent is fine), and with {@code revoke} its key's volume and access.json too (absent is
     * fine); without it access.json stays, without its proxy, so the next {@code up} reuses the peer.
     */
    public static void removeCompanion(CliContext context, Optional<AccessState> saved, boolean revoke)
            throws CliFailure, InterruptedException {
        Docker docker = Docker.of(context.env());
        List<String> rm = DockerArgv.rm(docker.bin(), CONTAINER);
        Docker.Result removed = docker.run(rm, null, DOCKER_WITHIN);
        if (!removed.ok() && !removed.said().toLowerCase(Locale.ROOT).contains("no such container")) {
            throw failed(rm, removed);
        }
        Path directory = directory(context);
        try {
            if (revoke) {
                List<String> volumeRm = DockerArgv.volumeRm(docker.bin(), VOLUME);
                Docker.Result volume = docker.run(volumeRm, null, DOCKER_WITHIN);
                if (!volume.ok() && !volume.said().toLowerCase(Locale.ROOT).contains("no such volume")) {
                    throw failed(volumeRm, volume);
                }
                AccessState.delete(directory);
            } else if (saved.isPresent()) {
                AccessState s = saved.get();
                new AccessState(s.peerId(), null, s.image(), s.version(), s.cli(), s.domain()).write(directory);
            }
        } catch (IOException e) {
            throw new CliFailure("Cannot update " + directory.resolve(AccessState.FILE_NAME) + ": "
                    + e.getMessage(), CliFailure.FAILED);
        }
    }

    /** With the companion gone: when the Docker daemon's HTTPS proxy is still the companion, how to take it out. */
    public static void daemonProxyReminder(CliContext context, Optional<AccessState> saved)
            throws InterruptedException {
        String companion = saved.map(AccessState::proxy).filter(p -> !p.isBlank()).orElse(address(context));
        DockerDaemonProxy.reminder(DownCommand.DOCKER_INFO, context.env(), companion).ifPresent(context.out()::println);
    }

    /** The docker commands {@code down --revoke} runs, as a dry run prints them. */
    public static List<String> revokeDryRunLines(CliContext context) {
        String bin = Docker.binOrName(context.env());
        return List.of(Docker.line(DockerArgv.rm(bin, CONTAINER)), Docker.line(DockerArgv.volumeRm(bin, VOLUME)));
    }

    @CommandLine.Command(name = "down", mixinStandardHelpOptions = true,
            description = {"Stop the network-access companion: platform calls go direct again, and so does Git for "
                    + "the git host (its http.<git host>.proxy is unset), and so do npm and Maven (their blocks "
                    + "are written again without the proxy). The device and the "
                    + "companion's key stay, so the next `up` reuses them.",
                    "--revoke also revokes the device at the platform and deletes the key's volume and access.json.",
                    "To leave the platform altogether, the device and this machine's sign-in alike, run `qits "
                            + "offboarding` instead: it does what --revoke does, then signs this machine out."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits network-access down",
                    "  qits network-access down --revoke",
                    "  qits network-access down --revoke --dry-run",
                    "",
                    "- --dry-run revokes nothing, runs no docker and deletes no file: it prints the docker commands "
                            + "`down` would run. It needs no Docker, and runs with QITS_TOKEN too.",
                    "- Revoking takes qits:admin. It goes through the companion, so it runs before the "
                            + "companion is removed.",
                    "- network-access is a private app: once the companion is down, a later `up` needs a running "
                            + "tunnel, or see qits-network-access-service's README, \"Joining by hand\".",
                    "- When the Docker daemon's HTTPS proxy is still the companion, `down` says how to take it out: "
                            + "with the companion stopped, every pull would fail."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE,
                    "1:The platform refused the revoke, or docker or a file failed.",
                    "2:Used wrongly, not signed in, or not on a workstation (with --dry-run: inside the platform).",
                    "3:Docker is missing or not running."})
    public static class DownCommand extends PlatformCommand {

        /** How {@code down} asks the Docker daemon for its HTTPS proxy; replaced by tests. */
        static DockerDaemonProxy.Info DOCKER_INFO = DockerDaemonProxy.Info.REAL;

        @CommandLine.ParentCommand
        NetworkAccessCommand parent;

        @CommandLine.Option(names = "--revoke", description = "Also revoke the device and delete its key.")
        boolean revoke;

        @CommandLine.Option(names = "--dry-run",
                description = "Revoke nothing and run nothing; print the docker commands `down` would run.")
        boolean dryRun;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            workstationOnly(context, dryRun);
            if (dryRun) {
                // Never access.json: with QITS_TOKEN there is no session directory to read it from.
                String bin = Docker.binOrName(context.env());
                printDryRun(context, revoke
                                ? "dry run: nothing ran; down --revoke would revoke the device access.json names, "
                                        + "run these docker commands, in order, and delete access.json:"
                                : "dry run: nothing ran; down would run this docker command:",
                        revoke ? List.of(DockerArgv.rm(bin, CONTAINER), DockerArgv.volumeRm(bin, VOLUME))
                                : List.of(DockerArgv.rm(bin, CONTAINER)));
                return 0;
            }
            Optional<AccessState> saved = state(context);
            dockerOnPath(context);
            String peerId = saved.map(AccessState::peerId).orElse(null);
            if (revoke && peerId != null) {
                revokePeer(context, parent.networkAccessUrl, peerId);
            }
            removeCompanion(context, saved, revoke);
            context.out().println("the companion is stopped; platform calls go direct");
            gitFollows(context, null);
            registryFollows(context);
            daemonProxyReminder(context, saved);
            if (!revoke) {
                context.out().println(LATER_UP);
            }
            return 0;
        }
    }

    @CommandLine.Command(name = "status", mixinStandardHelpOptions = true,
            description = {"Show the device from access.json, the companion container's state and its health check.",
                    "While the companion is healthy, it also asks network-access whether the companion is current: "
                            + "its config (the networks the WireGuard gateway routes), its image, and the CLI that set "
                            + "it up. When one is not, it brings the companion current as `up` does, and says so "
                            + "first: the tunnel restarts for a few seconds. --no-refresh only reports.",
                    "It also marks the device as a CLI connection when it is not one yet, so the network-access "
                            + "page never asks you to download its config."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits network-access status", "  qits network-access status --no-refresh"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The companion is up, healthy and current (or was brought current).",
                    "1:It is down, not set up, not healthy, or (with --no-refresh) not current.",
                    "2:Used wrongly, or not on a workstation.",
                    "3:It had to be brought current, and Docker is missing or not running."})
    public static class StatusCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        NetworkAccessCommand parent;

        @CommandLine.Option(names = "--no-refresh",
                description = "Only report whether the companion is current; never restart it.")
        boolean noRefresh;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            workstationOnly(context);
            Optional<AccessState> saved = state(context);
            if (saved.isEmpty()) {
                context.out().println("not set up: run `qits network-access up`");
                return CliFailure.FAILED;
            }
            AccessState state = saved.get();
            context.out().println("peer       " + SafeText.line(String.valueOf(state.peerId())));
            context.out().println("companion  " + SafeText.line(state.image() + ":" + state.version()));
            String container = "unknown (no docker on PATH)";
            if (Docker.find(context.env()).isPresent()) {
                Docker docker = Docker.of(context.env());
                Docker.Result inspect = docker.run(DockerArgv.inspect(docker.bin(), CONTAINER, "{{.State.Status}}"),
                        null, DOCKER_WITHIN);
                container = inspect.ok() ? SafeText.line(inspect.out().strip()) : "absent";
            }
            context.out().println("container  " + container);
            if (state.proxy() == null) {
                context.out().println("proxy      none: platform calls go direct (run `qits network-access up`)");
                context.out().println(browsersLine(address(context)));
                return CliFailure.FAILED;
            }
            context.out().println("proxy      " + SafeText.line(state.proxy()));
            context.out().println(browsersLine(SafeText.line(state.proxy())));
            Optional<CompanionHealth.Answer> health = CompanionHealth.ask(state.proxy());
            context.out().println("health     " + health.map(a -> "HTTP " + a.status() + " "
                    + SafeText.line(a.body().strip())).orElse("no answer"));
            if (health.isEmpty() || !health.get().healthy()) {
                return CliFailure.FAILED;
            }
            return current(context, state);
        }

        /**
         * Whether the healthy companion is current (qits-3503), and when it is not, brings it current
         * as {@code up} does — unless {@code --no-refresh}. A network-access that does not answer is a
         * warning: the tunnel itself is healthy.
         */
        private int current(CliContext context, AccessState state) throws CliFailure, InterruptedException {
            NetworkAccessApi api = parent.api(context);
            Companion served;
            JsonNode peer;
            try {
                served = Companion.of(api.companion());
                peer = peerOrNull(api, state.peerId());
            } catch (CliFailure unanswered) {
                context.err().println("warning: could not ask network-access whether the companion is current: "
                        + SafeText.line(String.valueOf(unanswered.getMessage())));
                return 0;
            }
            List<String> stale = new ArrayList<>();
            if (peer == null || !"ACTIVE".equals(peer.path("status").asText())) {
                stale.add("the peer is revoked or gone: a new one is registered");
            } else {
                peer = claimed(context, api, peer);
                context.out().println("managed    " + managementLabel(management(peer)));
                boolean configCurrent = !peer.has("configCurrent") || peer.path("configCurrent").asBoolean(true);
                context.out().println("config     " + (configCurrent ? "current" : "not current"));
                if (!configCurrent) {
                    stale.add("the private network changed since the companion got its config");
                }
            }
            if (!served.image().equals(state.image()) || !served.version().equals(state.version())) {
                stale.add("the platform names the companion " + SafeText.line(served.reference()));
            }
            Optional<String> cli = CLI_VERSION.get();
            if (cli.isPresent() && !cli.get().equals(state.cli())) {
                stale.add("the companion was set up by " + (state.cli() == null ? "an older qits"
                        : "qits " + SafeText.line(state.cli())) + ", this is qits " + cli.get());
            }
            if (stale.isEmpty()) {
                context.out().println("the companion is current");
                return 0;
            }
            stale.forEach(reason -> context.out().println("not current: " + reason));
            if (noRefresh) {
                context.out().println("run `qits network-access status` or `qits network-access up` to bring it current");
                return CliFailure.FAILED;
            }
            context.out().println("bringing the companion current, as `up` does: the tunnel restarts for a few "
                    + "seconds");
            Docker docker = UpCommand.dockerReady(context);
            String device = peer == null ? defaultName() : SafeText.line(peer.path("name").asText(defaultName()));
            if (!LABEL.matcher(device).matches()) {
                device = defaultName();
            }
            return UpCommand.connect(context, parent, docker, api, served, device);
        }
    }

    /** The peer, or null when network-access has no such peer (404). */
    private static JsonNode peerOrNull(NetworkAccessApi api, String peerId) throws CliFailure, InterruptedException {
        if (peerId == null || peerId.isBlank()) {
            return null;
        }
        try {
            return api.peer(peerId);
        } catch (CliFailure refused) {
            if (refused.status() == 404) {
                return null;
            }
            throw refused;
        }
    }

    /** A management as people read it. */
    static String managementLabel(String management) {
        return switch (management) {
            case "PLATFORM" -> "platform managed";
            case CLI, CLIENT -> "a qits client (this CLI or the qits app)";
            case "MANUAL" -> "managed by hand";
            default -> SafeText.line(management);
        };
    }

    /** The whole {@code argv}, under {@link #DOCKER_WITHIN}; a non-zero exit fails the command. */
    private static Docker.Result must(Docker docker, List<String> argv) throws CliFailure, InterruptedException {
        Docker.Result result = docker.run(argv, null, DOCKER_WITHIN);
        if (!result.ok()) {
            throw failed(argv, result);
        }
        return result;
    }

    private static CliFailure failed(List<String> argv, Docker.Result result) {
        String said = result.said();
        return new CliFailure("`" + Docker.line(argv) + "` failed (exit code " + result.exit() + ")"
                + (said.isEmpty() ? "" : ": " + SafeText.line(said)), CliFailure.FAILED);
    }
}
