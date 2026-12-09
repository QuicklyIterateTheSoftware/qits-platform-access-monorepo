package eu.wohlben.qits.cli.access.registry;

import eu.wohlben.qits.cli.access.daemon.SessionListener;
import eu.wohlben.qits.cli.access.networkaccess.AccessState;
import eu.wohlben.qits.cli.access.session.ExclusiveLock;
import eu.wohlben.qits.cli.access.session.PrivateFiles;
import eu.wohlben.qits.cli.access.session.Session;

import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.channels.FileChannel;
import java.nio.charset.StandardCharsets;
import java.nio.file.AtomicMoveNotSupportedException;
import java.nio.file.Files;
import java.nio.file.NoSuchFileException;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.nio.file.StandardOpenOption;
import java.nio.file.attribute.PosixFilePermissions;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.Optional;
import java.util.function.UnaryOperator;

/**
 * Writes the registry blocks of {@link ManagedBlocks} into the files {@link RegistryState} names
 * (npm, Maven, and Go's env file and netrc),
 * and is the session daemon's hook for the same.
 * <p>
 * Each file is replaced atomically (temporary file beside it, fsync, rename) with mode 0600, since
 * it holds a bearer. A symbolic link is followed, so a dotfiles link stays a link. A file that
 * would not change is not written.
 * <p>
 * The blocks route npm and Maven through the network-access companion exactly while {@code
 * access.json} in the same directory names its proxy (qits-2810), read afresh on every write, so
 * whoever writes — {@code registry-login}, {@code network-access up} and {@code down}, the session
 * daemon on a token or on an {@code access.json} change — writes what that file says now. {@code
 * QITS_NETWORK_ACCESS_PROXY} is not read: it is one process's choice, and the files outlive it.
 */
public final class RegistryLogins implements SessionListener {

    /**
     * How long before expiry the daemon refreshes while registry logins are set up. npm and Maven
     * read the token once, when they start, so it has to outlive a build's start by a margin. The
     * idp gives 15-minute access tokens, so this means a refresh every 10 minutes.
     */
    public static final Duration MARGIN = Duration.ofMinutes(5);

    private final Path configDirectory;

    public RegistryLogins(Path configDirectory) {
        this.configDirectory = configDirectory;
    }

    /** One file's outcome. {@code diff} is redacted, and empty when nothing changes. */
    public record FileChange(Path path, boolean changed, String diff, List<String> warnings) {
    }

    public Optional<RegistryState> state() throws IOException {
        return RegistryState.read(configDirectory);
    }

    public void saveState(RegistryState state) throws IOException {
        try (ExclusiveLock ignored = lock()) {
            state.write(configDirectory);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            throw new IOException("interrupted");
        }
    }

    /**
     * The companion's proxy the blocks name now: {@code access.json}'s, when it names one that is an
     * address; empty after {@code down}, without the file, or with one that does not parse.
     */
    public Optional<String> proxy() {
        return AccessState.readQuietly(configDirectory).map(AccessState::proxy)
                .map(ManagedBlocks::proxyUrl);
    }

    /**
     * Writes the npm and Maven files, and the go env file and netrc when Go is set up, or with
     * {@code dryRun} only says what would change. A file the state does not name (null) is left out:
     * a one-off login names only the files it was given.
     */
    public List<FileChange> apply(RegistryState state, String token, boolean removeStale, boolean dryRun)
            throws IOException, InterruptedException {
        try (ExclusiveLock ignored = lock()) {
            String proxy = proxy().orElse(null);
            List<FileChange> changes = new ArrayList<>();
            if (state.npmrc() != null) {
                Path npmrc = Path.of(state.npmrc());
                String npmBefore = read(npmrc);
                changes.add(change(npmrc, npmBefore, ManagedBlocks.npmrc(npmBefore, state.npmRegistries(), token,
                        proxy, removeStale), ManagedBlocks::maskNpmrc, dryRun));
            }
            if (state.mavenSettings() != null) {
                Path settings = Path.of(state.mavenSettings());
                String mavenBefore = read(settings);
                ManagedBlocks.Result maven;
                try {
                    maven = ManagedBlocks.mavenSettings(mavenBefore, state.mavenUrl(), token, proxy, removeStale);
                } catch (IllegalArgumentException notSettings) {
                    throw new IOException(settings + " is not a Maven settings file: " + notSettings.getMessage());
                }
                changes.add(change(settings, mavenBefore, maven, ManagedBlocks::maskSettings, dryRun));
            }
            if (state.goProxy() != null && state.goNoSumDb() != null) {
                if (state.goEnv() != null) {
                    Path goEnv = Path.of(state.goEnv());
                    String goBefore = read(goEnv);
                    changes.add(change(goEnv, goBefore,
                            ManagedBlocks.goEnv(goBefore, state.goProxy(), state.goNoSumDb(), removeStale),
                            UnaryOperator.identity(), dryRun));
                }
                if (state.netrc() != null) {
                    Path netrc = Path.of(state.netrc());
                    String netrcBefore = read(netrc);
                    changes.add(change(netrc, netrcBefore,
                            ManagedBlocks.netrc(netrcBefore, state.goHosts(), token, removeStale),
                            ManagedBlocks::maskNetrc, dryRun));
                }
            }
            return changes;
        }
    }

    private static FileChange change(Path path, String before, ManagedBlocks.Result after,
                                     UnaryOperator<String> mask, boolean dryRun)
            throws IOException {
        boolean changed = !before.equals(after.text());
        String diff = UnifiedDiff.of(path.toString(), before, after.text(), mask.apply(before),
                mask.apply(after.text()), ManagedBlocks.ownLines(after.text()));
        if (changed && !dryRun) {
            write(path, after.text());
        }
        return new FileChange(path, changed, diff, after.warnings());
    }

    // ---------------------------------------------------------------- the daemon's hook

    @Override
    public String accessTokenChanged(Session session) throws IOException, InterruptedException {
        Optional<RegistryState> state = state();
        if (state.isEmpty()) {
            return null;
        }
        List<String> written = apply(state.get(), session.accessToken(), false, false).stream()
                .filter(FileChange::changed).map(c -> c.path().toString()).toList();
        return written.isEmpty() ? null : "registry logins updated in " + String.join(" and ", written);
    }

    @Override
    public Duration minimumMargin() {
        return Files.exists(configDirectory.resolve(RegistryState.FILE_NAME)) ? MARGIN : Duration.ZERO;
    }

    // ---------------------------------------------------------------- files

    private ExclusiveLock lock() throws IOException, InterruptedException {
        PrivateFiles.ensureDirectory(configDirectory);
        return ExclusiveLock.acquire(configDirectory.resolve(RegistryState.FILE_NAME + ".lock"));
    }

    private static String read(Path path) throws IOException {
        try {
            return Files.readString(path, StandardCharsets.UTF_8);
        } catch (NoSuchFileException absent) {
            return "";
        }
    }

    static void write(Path path, String text) throws IOException {
        Path target = Files.isSymbolicLink(path) ? path.toRealPath() : path.toAbsolutePath();
        Path directory = target.getParent();
        if (!Files.isDirectory(directory)) {
            Files.createDirectories(directory,
                    PosixFilePermissions.asFileAttribute(PosixFilePermissions.fromString("rwx------")));
        }
        Path temporary = Files.createTempFile(directory, target.getFileName() + ".", ".tmp",
                PosixFilePermissions.asFileAttribute(PosixFilePermissions.fromString("rw-------")));
        try {
            try (FileChannel channel = FileChannel.open(temporary, StandardOpenOption.WRITE,
                    StandardOpenOption.TRUNCATE_EXISTING)) {
                ByteBuffer buffer = ByteBuffer.wrap(text.getBytes(StandardCharsets.UTF_8));
                while (buffer.hasRemaining()) {
                    channel.write(buffer);
                }
                channel.force(true);
            }
            try {
                Files.move(temporary, target, StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING);
            } catch (AtomicMoveNotSupportedException e) {
                throw new IOException("cannot replace " + target + " atomically", e);
            }
        } finally {
            Files.deleteIfExists(temporary);
        }
    }
}
