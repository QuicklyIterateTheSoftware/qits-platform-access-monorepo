package eu.wohlben.qits.cli.access.registry;

import eu.wohlben.qits.cli.access.daemon.DaemonProbe;
import eu.wohlben.qits.cli.access.git.GitSetup;
import eu.wohlben.qits.cli.access.networkaccess.DockerDaemonProxy;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;
import eu.wohlben.qits.cli.access.session.Session;
import eu.wohlben.qits.cli.access.session.SessionFile;
import eu.wohlben.qits.cli.access.session.SessionRefresh;
import eu.wohlben.qits.cli.access.session.Times;
import eu.wohlben.qits.cli.access.update.AutoUpdate;
import eu.wohlben.qits.cli.session.Mode;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.function.Function;
import java.util.function.Predicate;
import java.util.function.Supplier;

@TuiCommand(interaction = Interaction.LOCAL)
@CommandLine.Command(name = "registry-login", mixinStandardHelpOptions = true,
        description = {
                "Give npm, Maven, Go and Docker on this workstation a login for the platform's registries: the "
                        + "access token of `qits login`, in a block of ~/.npmrc, two of ~/.m2/settings.xml and one of "
                        + "~/.netrc that the CLI owns, and for Docker a credential helper that hands it the same token.",
                "--configure sets it up: it asks the platform which npm registries there are, writes the blocks, "
                        + "and records the setup in $XDG_CONFIG_HOME/qits/registries.json. From then on "
                        + "`qits session-daemon` writes each new token into the blocks, and refreshes at least "
                        + "5 minutes before expiry. Without --configure it writes the current token once into the "
                        + "recorded files.",
                "A one-off login: --npmrc, --maven-settings, --go-env, --netrc and --docker-config without "
                        + "--configure write the current token once into the files they name, and only those, and "
                        + "record nothing, so `qits session-daemon` never renews them. Use this form for scratch "
                        + "files, such as a private login for one build. --configure refuses a path inside a "
                        + "temporary directory ($TMPDIR, /tmp, /var/tmp, the JVM's java.io.tmpdir): it would make "
                        + "the daemon renew the scratch files instead of the real ones. When --configure records "
                        + "other files than the recorded setup, it names each one it replaces.",
                "For Go, --configure writes a block of the go env file ($GOENV, else $XDG_CONFIG_HOME/go/env, the "
                        + "file `go env -w` writes): GOPROXY=https://registry.qits.<domain>/artifacts/go/go,"
                        + "https://registry.qits.<domain>/artifacts/go/golang,off (the platform's own modules, then the "
                        + "pull-through cache of proxy.golang.org), GONOSUMDB=qits.<domain> (the platform's module prefix, "
                        + "which the public checksum database does not know) and GOAUTH=netrc. The token goes to "
                        + "$NETRC, else ~/.netrc, as `machine <host> login oauth2 password <token>` for both hosts. "
                        + "The module prefix comes from the platform's own address (https://qits.<domain>, or "
                        + "QITS_URL_LANDING); when that cannot be told, Go is left out, with a warning.",
                "Only the blocks change; the rest of each file stays as it is. Each file is replaced atomically "
                        + "with mode 0600. The Maven blocks are the mirror `qits-maven-host` for the repository "
                        + "`qits-maven`, and servers for both ids with an `Authorization: Bearer` header.",
                "While $XDG_CONFIG_HOME/qits/access.json names the network-access companion's proxy, the blocks "
                        + "also send npm and Maven through it: https-proxy and noproxy (loopback) in the npm block, "
                        + "and a third Maven block in <proxies>, the proxy `qits-network-access`. Without one they "
                        + "hold no proxy. The blocks are written again whenever the companion is started or "
                        + "stopped, so they follow it. A proxy setting of your own outside the blocks stays, with "
                        + "a warning saying which one wins. Go reads its proxy only from HTTPS_PROXY, so while a "
                        + "companion is configured the command prints that setting for Go and writes none.",
                "For Docker, --configure sets credHelpers[\"registry.qits.<domain>\"] to \"qits\" in "
                        + "~/.docker/config.json (or $DOCKER_CONFIG/config.json), keeping every other entry, and "
                        + "writes docker-credential-qits beside the qits binary: a two-line script that runs "
                        + "`qits docker-credential`. Docker runs it for each pull and push, so no token is stored "
                        + "for Docker and nothing needs renewing.",
                "Docker's daemon makes its pulls itself and never goes through the companion: while one is "
                        + "configured, --configure prints the daemon setting that sends pulls through it (a "
                        + "systemd drop-in for dockerd, or Docker Desktop's proxy setting) and writes none of it.",
                "--install-daemon also installs `qits session-daemon` as a systemd user service, so the npm, "
                        + "Maven and Go token keeps being renewed. Without a running daemon the command warns when "
                        + "that token stops working, and says how to start one."},
        footerHeading = HelpText.EXAMPLES,
        footer = {
                "  qits registry-login --configure --remove-stale --dry-run",
                "  qits registry-login --configure --remove-stale",
                "  qits registry-login",
                "  qits registry-login --configure --install-daemon --dry-run",
                "  qits registry-login --maven-settings /tmp/build/settings.xml --npmrc /tmp/build/npmrc",
                "",
                "- --dry-run writes nothing. It prints a unified diff per file, or \"No changes\". Every secret "
                        + "shows as <token>, and lines outside the blocks show only when they change.",
                "- --remove-stale also drops lines for the old *.dev.localhost registries, and entries outside the "
                        + "blocks that use the same registries or ids. In the Docker config, read only with "
                        + "--configure, it drops the auths logins for those registries and for the platform's. "
                        + "Without it they stay, with a warning.",
                "- --install-daemon writes $XDG_CONFIG_HOME/systemd/user/qits-session-daemon.service (else under "
                        + "~/.config) with the qits binary's path, then runs `systemctl --user daemon-reload` and "
                        + "`systemctl --user enable --now qits-session-daemon`. An existing unit file is left as it "
                        + "is. Without a systemd user manager it writes nothing and says how to start the daemon "
                        + "by hand.",
                "- A workstation command: inside the platform, or with QITS_TOKEN, the container has its own "
                        + "registry setup.",
                "- To stop: delete $XDG_CONFIG_HOME/qits/registries.json and the blocks, and the qits entry of the "
                        + "Docker config's credHelpers."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {"0:Done, or nothing to change.",
                "1:A file cannot be read or written, the session cannot be refreshed, or systemctl failed.",
                "2:Used wrongly, not signed in, not set up, or not on a workstation."})
public class RegistryLoginCommand extends PlatformCommand {

    @CommandLine.Option(names = "--configure",
            description = "Set up the blocks (again), with the registries the platform lists now.")
    boolean configure;

    @CommandLine.Option(names = "--remove-stale",
            description = "Also drop *.dev.localhost registries and duplicates of the blocks' entries, and with "
                    + "--configure the Docker config's auths logins for those and the platform's registry.")
    boolean removeStale;

    @CommandLine.Option(names = "--dry-run",
            description = "Write nothing; print the changes as a redacted unified diff.")
    boolean dryRun;

    @CommandLine.Option(names = "--npmrc", paramLabel = "<file>",
            description = "The npm user config. Default with --configure: NPM_CONFIG_USERCONFIG, else ~/.npmrc. "
                    + "Without --configure: a one-off login into this file.")
    Path npmrc;

    @CommandLine.Option(names = "--maven-settings", paramLabel = "<file>",
            description = "The Maven user settings. Default with --configure: ~/.m2/settings.xml. Without "
                    + "--configure: a one-off login into this file.")
    Path mavenSettings;

    @CommandLine.Option(names = "--go-env", paramLabel = "<file>",
            description = "The go env file. Default with --configure: GOENV, else $XDG_CONFIG_HOME/go/env, else "
                    + "~/.config/go/env. Without --configure: a one-off login into this file.")
    Path goEnv;

    @CommandLine.Option(names = "--netrc", paramLabel = "<file>",
            description = "The netrc go reads the token from. Default with --configure: NETRC, else ~/.netrc. "
                    + "Without --configure: a one-off login into this file.")
    Path netrc;

    @CommandLine.Option(names = "--docker-config", paramLabel = "<file>",
            description = "The Docker client config. Default with --configure: $DOCKER_CONFIG/config.json, "
                    + "else ~/.docker/config.json. Without --configure: a one-off login into this file.")
    Path dockerConfig;

    @CommandLine.Option(names = "--artifacts-url", paramLabel = "<url>",
            description = "With --configure or a one-off login: qits-artifacts. Default: QITS_ARTIFACTS_URL, else "
                    + "https://registry.qits.<domain of the session's idp>.")
    String artifactsUrl;

    @CommandLine.Option(names = "--mirror-url", paramLabel = "<url>",
            description = "With --configure or a one-off login: pull-through cache base. Default: QITS_MIRROR_URL, else "
                    + "https://registry.qits.<domain of the session's idp>.")
    String mirrorUrl;

    @CommandLine.Option(names = "--install-daemon",
            description = "With --configure: install and start `qits session-daemon` as a systemd user service, "
                    + "unless its unit file exists.")
    boolean installDaemon;

    /** The running qits binary, beside which the Docker helper goes; a test hands its own. */
    Supplier<Optional<Path>> binary = AutoUpdate::installedBinary;

    /** Whether a qits session-daemon runs for this session; a test says yes or no. */
    Predicate<SessionFile> daemonRunning = DaemonProbe::running;

    /** Runs systemctl; a test hands its own. */
    SessionDaemonUnit.Runner systemctl = SessionDaemonUnit.REAL;

    /** Asks the Docker daemon what it is, for the proxy advice; a test hands its own. */
    DockerDaemonProxy.Info dockerInfo = DockerDaemonProxy.Info.REAL;

    /** The temporary directories --configure refuses to record a file in; a test hands its own. */
    Function<Map<String, String>, List<Path>> temporaryDirectories = RegistryLoginCommand::temporaryDirectories;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        if (context.mode() != Mode.WORKSTATION) {
            throw new CliFailure("qits registry-login is for a workstation. Inside the platform the container "
                    + "has its own registry setup.", CliFailure.USAGE);
        }
        Map<String, Path> named = namedPaths();
        boolean oneOff = !configure && !named.isEmpty();
        if (!configure && !oneOff && (artifactsUrl != null || mirrorUrl != null)) {
            throw new CliFailure("--artifacts-url and --mirror-url need --configure, or a file to log in once "
                    + "(--npmrc, --maven-settings, --go-env, --netrc, --docker-config).", CliFailure.USAGE);
        }
        if (!configure && installDaemon) {
            throw new CliFailure("--install-daemon needs --configure.", CliFailure.USAGE);
        }
        if (configure) {
            refuseTemporary(named, temporaryDirectories.apply(context.env()));
        }
        RegistryLogins logins = new RegistryLogins(context.sessionFile().directory());

        Optional<RegistryState> saved;
        try {
            saved = oneOff ? Optional.empty() : logins.state();
        } catch (IOException e) {
            if (!configure) {
                throw new CliFailure(e.getMessage(), CliFailure.FAILED);
            }
            // --configure writes a new one; there is nothing in the old one to replace.
            saved = Optional.empty();
        }
        if (!configure && !oneOff && saved.isEmpty()) {
            throw new CliFailure("Registry logins are not set up — run `qits registry-login --configure`.",
                    CliFailure.USAGE);
        }

        // A one-off write should leave npm and Maven a token with time to run, as the daemon does.
        SessionRefresh.refreshIfDue(context.sessionFile(), RegistryLogins.MARGIN, context.clock(), context.idpFor());
        Session session = context.tokens().session();

        RegistryState state;
        String dockerHost = null;
        Optional<Path> self = Optional.empty();
        boolean running = daemonRunning.test(context.sessionFile());
        Path unit = SessionDaemonUnit.path(context.env());
        boolean unitExists = SessionDaemonUnit.exists(unit);
        // Asked only without a unit file, where the answer decides what to install or what to advise.
        boolean systemd = !oneOff && !unitExists && (installDaemon || !running)
                && SessionDaemonUnit.systemd(systemctl);
        try {
            DockerConfig.Plan docker = null;
            Optional<DockerShim.Plan> shim = Optional.empty();
            if (configure || oneOff) {
                Map<String, String> env = context.env();
                String idp = session.idpUrl();
                String artifacts = PlatformUrls.artifacts(artifactsUrl, env, idp);
                String mirror = PlatformUrls.mirror(mirrorUrl, env, idp);
                RegistryDiscovery.Found found = RegistryDiscovery.find(new PlatformClient(context.credential()),
                        artifacts, mirror, context.err());
                Path dockerFile = oneOff && dockerConfig == null ? null
                        : path(dockerConfig, DockerConfig.defaultPath(env));
                GoSetup go = oneOff && goEnv == null && netrc == null ? null
                        : goSetup(context, env, idp, artifacts, mirror);
                if (oneOff) {
                    // Only the files named: the rest stay as the recorded setup has them.
                    state = new RegistryState(npmrc == null ? null : path(npmrc, null).toString(),
                            mavenSettings == null ? null : path(mavenSettings, null).toString(),
                            found.npm(), found.mavenUrl(), dockerFile == null ? null : dockerFile.toString(),
                            go == null || goEnv == null ? null : go.goEnv().toString(),
                            go == null || netrc == null ? null : go.netrc().toString(),
                            go == null ? null : go.goProxy(), go == null ? null : go.noSumDb());
                } else {
                    state = new RegistryState(path(npmrc, defaultNpmrc(env)).toString(),
                            path(mavenSettings, home(env).resolve(".m2").resolve("settings.xml")).toString(),
                            found.npm(), found.mavenUrl(), dockerFile.toString(),
                            go == null ? null : go.goEnv().toString(), go == null ? null : go.netrc().toString(),
                            go == null ? null : go.goProxy(), go == null ? null : go.noSumDb());
                }
                // A one-off login without --docker-config leaves Docker and its helper alone.
                if (dockerFile != null) {
                    // Read before any file is written, so a Docker config that cannot be read changes nothing.
                    dockerHost = DockerConfig.host(artifacts);
                    docker = DockerConfig.plan(dockerFile, dockerHost, removeStale);
                    self = binary.get();
                }
                if (dockerFile != null && self.isPresent()) {
                    shim = Optional.of(DockerShim.plan(self.get()));
                } else if (dockerFile != null) {
                    context.err().println("Warning: this is not the qits binary, so " + DockerShim.NAME
                            + " was not written. Docker needs it on PATH: run `qits registry-login --configure` "
                            + "with the installed qits binary, or run install.sh again.");
                }
            } else {
                state = saved.orElseThrow();
            }

            List<RegistryLogins.FileChange> changes = logins.apply(state, session.accessToken(), removeStale, dryRun);
            changes.stream().flatMap(c -> c.warnings().stream()).distinct().forEach(context.err()::println);
            if (docker != null) {
                docker.warnings().forEach(context.err()::println);
            }
            if (dryRun) {
                StringBuilder diffs = new StringBuilder(String.join("",
                        changes.stream().map(RegistryLogins.FileChange::diff).toList()));
                if (docker != null) {
                    diffs.append(DockerConfig.diff(docker));
                }
                shim.ifPresent(plan -> diffs.append(DockerShim.diff(plan)));
                if (installDaemon) {
                    Optional<String> content = unitToInstall(context, unit, unitExists, systemd, self);
                    if (content.isPresent()) {
                        diffs.append(SessionDaemonUnit.diff(unit, content.get()));
                        for (List<String> argv : SessionDaemonUnit.commands(running)) {
                            diffs.append("Would run: ").append(GitSetup.shellLine(argv)).append('\n');
                        }
                    }
                }
                context.out().print(diffs.isEmpty() ? "No changes\n" : diffs.toString());
                if (configure) {
                    replaced(saved, state).forEach(line -> context.out().println("Would replace " + line));
                }
                if (oneOff) {
                    oneOffNote(context, state, session);
                } else {
                    warnWithoutDaemon(context, running, state, session, unitExists, systemd);
                }
                return 0;
            }
            if (docker != null) {
                DockerConfig.apply(docker);
            }
            boolean shimWritten = false;
            if (shim.isPresent()) {
                shimWritten = DockerShim.apply(shim.get());
            }
            if (configure) {
                logins.saveState(state);
                replaced(saved, state).forEach(line -> context.out().println("Replaced " + line));
            }
            for (RegistryLogins.FileChange change : changes) {
                context.out().println((change.changed() ? "Updated " : "Up to date: ") + change.path());
            }
            if (docker != null) {
                context.out().println((docker.changed() ? "Updated " : "Up to date: ") + docker.path());
                for (String key : docker.removed()) {
                    context.out().println("Removed the stored login for " + key + " from " + docker.path() + ".");
                }
            }
            if (shim.isPresent()) {
                context.out().println((shimWritten ? "Updated " : "Up to date: ") + shim.get().path());
            }
            // After the registry files: a unit that fails to start leaves them written all the same.
            if (installDaemon) {
                Optional<String> content = unitToInstall(context, unit, unitExists, systemd, self);
                if (content.isPresent()) {
                    SessionDaemonUnit.install(unit, content.get(), running, systemctl);
                    context.out().println("Installed " + unit);
                    context.out().println("Enabled " + SessionDaemonUnit.NAME + (running
                            ? "; it starts at the next login, since a qits session-daemon is running now" : ""));
                    running = true;
                }
            }
        } catch (IllegalArgumentException noHost) {
            throw new CliFailure("Cannot tell the registry's host: " + noHost.getMessage(), CliFailure.USAGE);
        } catch (IOException e) {
            throw new CliFailure("Cannot update the registry logins: " + e.getMessage(), CliFailure.FAILED);
        }
        if (state.npmrc() != null) {
            context.out().println("npm registries: " + String.join(", ", state.npmRegistries()));
        }
        if (state.mavenSettings() != null) {
            context.out().println("Maven: " + state.mavenUrl());
        }
        boolean go = state.goProxy() != null && (state.goEnv() != null || state.netrc() != null);
        if (go) {
            context.out().println("Go: GOPROXY=" + state.goProxy() + ", GONOSUMDB=" + state.goNoSumDb()
                    + (state.netrc() == null ? "" : "; the token for go in " + state.netrc()));
        }
        Optional<String> proxy = logins.proxy();
        context.out().println(proxy.map(p -> "Proxy: " + p + " (the network-access companion)")
                .orElse("Proxy: none (no network-access companion)"));
        if (go && proxy.isPresent()) {
            context.out().println("Go reads no proxy from a file. While the companion runs, run go with "
                    + "HTTPS_PROXY=" + proxy.get() + " and NO_PROXY=" + ManagedBlocks.NPM_NO_PROXY + ".");
        }
        if (dockerHost != null) {
            context.out().println("Docker: " + dockerHost + " via " + DockerShim.NAME);
            if (proxy.isPresent()) {
                DockerDaemonProxy.advice(proxy.get(), DockerDaemonProxy.operatingSystem(dockerInfo, context.env()))
                        .forEach(context.out()::println);
            }
        }
        if (oneOff) {
            oneOffNote(context, state, session);
            return 0;
        }
        warnWithoutDaemon(context, running, state, session, unitExists, systemd);
        context.out().println("The token is good until " + Times.local(session.accessExpiresAt()) + "."
                + (running ? " `qits session-daemon` is running and renews it." : ""));
        return 0;
    }

    /** The path options given, by option name, in the order the help lists them. */
    private Map<String, Path> namedPaths() {
        Map<String, Path> named = new LinkedHashMap<>();
        if (npmrc != null) {
            named.put("--npmrc", npmrc);
        }
        if (mavenSettings != null) {
            named.put("--maven-settings", mavenSettings);
        }
        if (goEnv != null) {
            named.put("--go-env", goEnv);
        }
        if (netrc != null) {
            named.put("--netrc", netrc);
        }
        if (dockerConfig != null) {
            named.put("--docker-config", dockerConfig);
        }
        return named;
    }

    /**
     * --configure records its files for the daemon to renew for good, so a scratch file there leaves the
     * real ones stale once the token rotates (qits-3660). A scratch file wants the one-off form.
     */
    static void refuseTemporary(Map<String, Path> named, List<Path> temporary) throws CliFailure {
        for (Map.Entry<String, Path> option : named.entrySet()) {
            Optional<Path> root = temporaryRoot(option.getValue(), temporary);
            if (root.isPresent()) {
                throw new CliFailure("--configure records " + option.getKey() + " " + option.getValue()
                        + " for `qits session-daemon` to renew, and it is inside the temporary directory "
                        + root.get() + ". For a one-off login into scratch files, drop --configure: the path "
                        + "options then write the token once and record nothing.", CliFailure.USAGE);
            }
        }
    }

    /** $TMPDIR, /tmp, /var/tmp and the JVM's java.io.tmpdir, each once. */
    static List<Path> temporaryDirectories(Map<String, String> env) {
        LinkedHashSet<Path> directories = new LinkedHashSet<>();
        for (String candidate : new String[]{env.get("TMPDIR"), "/tmp", "/var/tmp",
                System.getProperty("java.io.tmpdir")}) {
            if (candidate != null && !candidate.isBlank() && Path.of(candidate.strip()).isAbsolute()) {
                directories.add(Path.of(candidate.strip()).normalize());
            }
        }
        return List.copyOf(directories);
    }

    /** The temporary directory the file is inside, with symbolic links on either side followed. */
    static Optional<Path> temporaryRoot(Path file, List<Path> temporary) {
        Path absolute = file.toAbsolutePath().normalize();
        Path real = real(absolute);
        for (Path directory : temporary) {
            Path realDirectory = real(directory);
            if (absolute.startsWith(directory) || real.startsWith(realDirectory) || absolute.startsWith(realDirectory)
                    || real.startsWith(directory)) {
                return Optional.of(directory);
            }
        }
        return Optional.empty();
    }

    /** The path with the links of its longest existing part resolved; the path itself when none can be. */
    private static Path real(Path path) {
        Path existing = path;
        while (existing != null && !Files.exists(existing)) {
            existing = existing.getParent();
        }
        if (existing == null) {
            return path;
        }
        try {
            return existing.toRealPath().resolve(existing.relativize(path));
        } catch (IOException unreadable) {
            return path;
        }
    }

    /** One line per recorded file the new setup names differently: "the npm user config a with b". */
    static List<String> replaced(Optional<RegistryState> saved, RegistryState now) {
        if (saved.isEmpty()) {
            return List.of();
        }
        RegistryState before = saved.get();
        List<String> lines = new ArrayList<>();
        replaced(lines, "npm user config", before.npmrc(), now.npmrc());
        replaced(lines, "Maven settings", before.mavenSettings(), now.mavenSettings());
        replaced(lines, "go env file", before.goEnv(), now.goEnv());
        replaced(lines, "netrc", before.netrc(), now.netrc());
        replaced(lines, "Docker config", before.dockerConfig(), now.dockerConfig());
        return lines;
    }

    private static void replaced(List<String> lines, String what, String before, String now) {
        if (before != null && now != null && !before.equals(now)) {
            lines.add("the recorded " + what + " " + before + " with " + now + ".");
        }
    }

    /** A one-off login is never renewed: say when it stops working, and that nothing was recorded. */
    private static void oneOffNote(CliContext context, RegistryState state, Session session) {
        List<String> files = new ArrayList<>();
        for (String file : new String[]{state.npmrc(), state.mavenSettings(), state.netrc()}) {
            if (file != null) {
                files.add(file);
            }
        }
        context.out().println("One-off login: nothing recorded, and `qits session-daemon` does not renew it."
                + (files.isEmpty() ? "" : " The token in " + String.join(" and ", files) + " stops working at "
                + Times.local(session.accessExpiresAt()) + "; run this again for a new one."));
    }

    /**
     * The unit --install-daemon would write, or empty with the reason printed: a unit file that is
     * there already, no systemd user manager, or no binary to name in ExecStart.
     */
    private static Optional<String> unitToInstall(CliContext context, Path unit, boolean unitExists, boolean systemd,
                                                  Optional<Path> self) {
        if (unitExists) {
            context.out().println(unit + " exists; left as it is");
            return Optional.empty();
        }
        if (!systemd) {
            context.err().println("Warning: no systemd user manager answers `"
                    + GitSetup.shellLine(SessionDaemonUnit.PROBE) + "`, so " + unit + " was not written.");
            return Optional.empty();
        }
        if (self.isEmpty()) {
            context.err().print("Warning: this is not the qits binary, so " + unit + " was not written. To "
                    + "install it yourself, write this there, with ExecStart naming the installed qits binary, "
                    + "then run `" + GitSetup.shellLine(SessionDaemonUnit.RELOAD) + "` and `"
                    + GitSetup.shellLine(SessionDaemonUnit.ENABLE) + "`:\n\n"
                    + SessionDaemonUnit.sample(context.env()) + "\n");
            return Optional.empty();
        }
        return Optional.of(SessionDaemonUnit.content(self.get(), context.env()));
    }

    /** Only the daemon renews the token in the npm and Maven files; without one they stop working. */
    private static void warnWithoutDaemon(CliContext context, boolean running, RegistryState state, Session session,
                                          boolean unitExists, boolean systemd) {
        if (running) {
            return;
        }
        context.err().println("Warning: no qits session-daemon is running, so the npm and Maven token in "
                + state.npmrc() + " and " + state.mavenSettings()
                + (state.go() ? " and the Go token in " + state.netrc() : "") + " stops working at "
                + Times.local(session.accessExpiresAt()) + ". " + SessionDaemonUnit.fix(unitExists, systemd));
    }

    /** Where Go's settings go, and what they say. */
    record GoSetup(Path goEnv, Path netrc, String goProxy, String noSumDb) {
    }

    /**
     * Go's part of the setup, or null with a warning when it cannot be made: GOENV=off, or no way to
     * tell the platform's module prefix, {@code qits.<domain>}, which is the landing app's host.
     */
    private GoSetup goSetup(CliContext context, Map<String, String> env, String idp, String artifacts,
                            String mirror) {
        String goEnvVariable = env.get("GOENV");
        if (goEnv == null && goEnvVariable != null && goEnvVariable.strip().equals("off")) {
            context.err().println("Warning: GOENV=off, so go reads no env file and Go was not set up. Pass "
                    + "--go-env to name one.");
            return null;
        }
        String prefix;
        try {
            prefix = java.net.URI.create(PlatformUrls.landing(null, env, idp)).getHost();
        } catch (CliFailure | IllegalArgumentException unknown) {
            prefix = null;
        }
        if (prefix == null || prefix.isBlank()) {
            context.err().println("Warning: the platform's Go module prefix (qits.<domain>) cannot be told from "
                    + "the idp address " + idp + ", so Go was not set up. Set QITS_URL_LANDING to "
                    + "https://qits.<domain>.");
            return null;
        }
        Path goEnvFile = path(goEnv, defaultGoEnv(env));
        Path netrcFile = path(netrc, defaultNetrc(env));
        String goProxy = artifacts + "/artifacts/go/go," + mirror + "/artifacts/go/golang,off";
        return new GoSetup(goEnvFile, netrcFile, goProxy, prefix);
    }

    /** As go finds it: GOENV, else os.UserConfigDir()/go/env. */
    static Path defaultGoEnv(Map<String, String> env) {
        String goenv = env.get("GOENV");
        if (goenv != null && !goenv.isBlank()) {
            return Path.of(goenv.strip());
        }
        String config = env.get("XDG_CONFIG_HOME");
        Path base = config != null && !config.isBlank() && Path.of(config.strip()).isAbsolute()
                ? Path.of(config.strip()) : home(env).resolve(".config");
        return base.resolve("go").resolve("env");
    }

    /** As go finds it: NETRC, else ~/.netrc. */
    static Path defaultNetrc(Map<String, String> env) {
        String value = env.get("NETRC");
        if (value != null && !value.isBlank()) {
            return Path.of(value.strip());
        }
        return home(env).resolve(".netrc");
    }

    private static Path path(Path flag, Path fallback) {
        return (flag != null ? flag : fallback).toAbsolutePath().normalize();
    }

    static Path defaultNpmrc(Map<String, String> env) {
        for (String name : List.of("NPM_CONFIG_USERCONFIG", "npm_config_userconfig")) {
            String value = env.get(name);
            if (value != null && !value.isBlank()) {
                return Path.of(value.strip());
            }
        }
        return home(env).resolve(".npmrc");
    }

    static Path home(Map<String, String> env) {
        String home = env.get("HOME");
        return Path.of(home != null && !home.isBlank() ? home : System.getProperty("user.home"));
    }
}
