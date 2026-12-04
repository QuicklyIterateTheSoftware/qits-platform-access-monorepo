package eu.wohlben.qits.cli.access.publish;

import eu.wohlben.qits.cli.access.report.Git;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.LinkOption;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.Set;
import java.util.TreeSet;
import java.util.stream.Stream;
import java.util.zip.Deflater;
import java.util.zip.ZipEntry;
import java.util.zip.ZipOutputStream;

/**
 * {@code qits artifacts publish go}: one Go module, zipped here in the layout the go command reads
 * ({@code <module>@<version>/<file>}) and PUT to qits-artifacts' hosted GOPROXY, its {@code .mod}
 * first and its {@code .zip} last. Nothing runs {@code go}.
 *
 * <p><b>Which files.</b> In a git work tree, the files git tracks under the module's directory (what
 * a proxy would serve for a tag). Outside one, every regular file but credential files, and only
 * with {@code --all-files}. When git is missing or fails, a refusal, never a fallback. Then the rules of
 * {@code golang.org/x/mod/zip.CreateFromDir}: no {@code .git}, {@code .hg}, {@code .svn} or
 * {@code .bzr} directory, no subdirectory holding its own {@code go.mod} (a nested module), no file
 * below a package inside a {@code vendor} directory, no symbolic link. The {@code --sbom} file is
 * never packed: it is regenerated each run and would make every release look changed.
 *
 * <p><b>Deterministic</b>: entries sorted, DEFLATE at a fixed level, the DOS-epoch time, no
 * directory entries and no extra fields, so a re-run uploads the same bytes, which the store
 * accepts, where other bytes at the same version are refused.
 *
 * <p>The {@code .info} is not uploaded: the store derives it from the version and the time the zip
 * landed, and an uploaded one would carry this run's clock and differ on a re-run.
 */
final class GoPublisher {

    private static final Set<String> VCS = Set.of(".bzr", ".git", ".hg", ".svn");

    /** How git is run in a module directory; a test swaps in a git that is missing. */
    static java.util.function.Function<Path, Git> GIT = Git::new;

    private final Http http;
    private final Store store;
    private final Console console;

    GoPublisher(Http http, Store store, Console console) {
        this.http = http;
        this.store = store;
        this.console = console;
    }

    /** A module ready to publish: its path, its Go version, its go.mod and its zip. */
    record Module(String path, String version, byte[] goMod, byte[] zip) {
    }

    // --- packing a directory -----------------------------------------------------------------------

    /**
     * The module in {@code dir}: its {@code go.mod} must declare {@code module} as its module path.
     *
     * @param exclude  a file never packed (the SBOM), or null
     * @param allFiles pack every non-credential file when git says {@code dir} is not in a work tree
     */
    static Module pack(Path dir, String module, String version, Path exclude, boolean allFiles,
                       Console console) {
        Path goModFile = dir.resolve("go.mod");
        if (!Files.isRegularFile(goModFile)) {
            throw CliException.policy("no go.mod in " + dir + " — set path: on the entry to the module's directory");
        }
        byte[] goMod = read(goModFile);
        String declared = moduleDirective(new String(goMod, StandardCharsets.UTF_8));
        if (!module.equals(declared)) {
            throw CliException.policy(goModFile + " declares module " + declared + ", not " + module
                    + " — the module path is qits.<QITS_DOMAIN>/ followed by --name");
        }
        String skip = exclude == null ? null : relative(dir, exclude);
        List<String> files = new ArrayList<>();
        for (String file : candidates(dir, allFiles, console)) {
            if (file.equals(skip) || omitted(dir, file)) {
                continue;
            }
            files.add(file);
        }
        String prefix = module + "@" + version + "/";
        List<Archives.Entry> entries = new ArrayList<>();
        for (String file : new TreeSet<>(files)) {
            entries.add(new Archives.Entry(prefix + file, read(dir.resolve(file))));
        }
        return new Module(module, version, goMod, zip(entries));
    }

    /** File names never packed by an {@code --all-files} walk: credentials and the CI's own outputs. */
    static final Set<String> SECRET_NAMES = Set.of(".netrc", "_netrc", ".npmrc", ".yarnrc", ".yarnrc.yml",
            ".pypirc", ".git-credentials", ".dockercfg", ".env", "settings.xml", "settings-security.xml",
            "credentials", "credentials.json", ".htpasswd", "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519");

    /** File extensions never packed by an {@code --all-files} walk: keys and key stores. */
    static final Set<String> SECRET_EXTENSIONS = Set.of(".pem", ".key", ".p12", ".pfx", ".jks", ".keystore",
            ".crt", ".der", ".tfvars");

    /** Directories an {@code --all-files} walk never enters. */
    static final Set<String> SECRET_DIRECTORIES = Set.of(".qits-reports", ".ssh", ".gnupg", ".docker", ".aws",
            ".kube", ".m2", ".config");

    /**
     * The files to consider, relative to {@code dir} with {@code /}. <b>Fails closed</b>: git's
     * tracked files when git says {@code dir} is in a work tree. When git says it is not, every
     * regular file below it, but only with {@code allFiles}, and never a {@link #secret} one. When
     * git is missing or a git call fails, a refusal: a fallback would publish whatever lies in the
     * directory, credentials included.
     */
    private static List<String> candidates(Path dir, boolean allFiles, Console console) {
        Optional<List<String>> tracked = tracked(dir);
        if (tracked.isPresent()) {
            return tracked.get();
        }
        if (!allFiles) {
            throw CliException.policy(dir + " is not in a git work tree, so there is no list of the module's "
                    + "files to pack. Publish from a checkout, or pass --all-files to pack every file in it "
                    + "(credential files are still left out)");
        }
        List<String> files = new ArrayList<>();
        try (Stream<Path> walk = Files.walk(dir)) {
            for (Path file : (Iterable<Path>) walk::iterator) {
                if (Files.isRegularFile(file, LinkOption.NOFOLLOW_LINKS)) {
                    String name = relative(dir, file);
                    if (secret(name)) {
                        console.info("not packing " + name + ": a credential file, or below a directory that "
                                + "holds them");
                    } else {
                        files.add(name);
                    }
                }
            }
        } catch (IOException e) {
            throw CliException.transport("cannot list " + dir + ": " + e.getMessage(), e);
        }
        console.info(dir + " is not in a git work tree; packing every file in it (--all-files)");
        return files;
    }

    /**
     * Whether an {@code --all-files} walk leaves this file out as a credential. Every part of the
     * path is compared in lower case, since a case-insensitive file system makes {@code .SSH} the
     * same directory as {@code .ssh}.
     */
    static boolean secret(String file) {
        String[] parts = file.split("/");
        for (int i = 0; i < parts.length - 1; i++) {
            if (SECRET_DIRECTORIES.contains(parts[i].toLowerCase(java.util.Locale.ROOT))) {
                return true;
            }
        }
        String name = parts[parts.length - 1].toLowerCase(java.util.Locale.ROOT);
        if (SECRET_NAMES.contains(name) || name.startsWith(".env.") || name.startsWith("id_rsa")
                || name.startsWith("id_ed25519") || name.startsWith("id_ecdsa")) {
            return true;
        }
        return SECRET_EXTENSIONS.stream().anyMatch(name::endsWith);
    }

    /**
     * Git's tracked files under {@code dir}, or empty only when git positively says {@code dir} is
     * not in a work tree. Anything else that goes wrong is a refusal.
     */
    private static Optional<List<String>> tracked(Path dir) {
        Git git = GIT.apply(dir);
        try {
            Git.Result inside = git.run("rev-parse", "--is-inside-work-tree");
            if (inside.ok() && inside.text().strip().equals("true")) {
                Git.Result listed = git.run("ls-files", "-z", "--cached", "--", ".");
                if (!listed.ok()) {
                    throw CliException.policy("git ls-files in " + dir + " failed (" + Git.said(listed)
                            + "), so the module's files are not known; nothing is packed");
                }
                List<String> files = new ArrayList<>();
                for (String name : listed.text().split("\0")) {
                    if (!name.isEmpty()) {
                        files.add(name);
                    }
                }
                return Optional.of(files);
            }
            if (inside.ok() && inside.text().strip().equals("false")
                    || !inside.ok() && inside.err().contains("not a git repository")) {
                return Optional.empty();
            }
            throw CliException.policy("git cannot tell whether " + dir + " is in a work tree ("
                    + Git.said(inside) + "), so the module's files are not known; nothing is packed");
        } catch (Git.Failure e) {
            throw CliException.policy("cannot ask git which files " + dir + " tracks (" + e.getMessage()
                    + "); nothing is packed. Publish needs git in the step");
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            throw CliException.transport("interrupted while asking git which files " + dir + " tracks");
        }
    }

    /** {@code CreateFromDir}'s omissions, for one file relative to the module root. */
    static boolean omitted(Path dir, String file) {
        if (vendored(file)) {
            return true;
        }
        Path path = dir.resolve(file);
        if (!Files.isRegularFile(path, LinkOption.NOFOLLOW_LINKS)) {
            // A symbolic link, or a tracked file the tree no longer has.
            return true;
        }
        String[] parts = file.split("/");
        StringBuilder at = new StringBuilder();
        for (int i = 0; i < parts.length - 1; i++) {
            at.append(i == 0 ? "" : "/").append(parts[i]);
            if (VCS.contains(parts[i])) {
                return true;
            }
            if (Files.isRegularFile(dir.resolve(at.toString()).resolve("go.mod"), LinkOption.NOFOLLOW_LINKS)) {
                return true;
            }
        }
        return false;
    }

    /**
     * {@code isVendoredPackage} of {@code golang.org/x/mod/zip}, its offset bug kept (golang.org/issue/31562):
     * a file below a package directory inside {@code vendor/}. {@code vendor/modules.txt} stays.
     */
    static boolean vendored(String name) {
        int i;
        if (name.startsWith("vendor/")) {
            i = "vendor/".length();
        } else if (name.contains("/vendor/")) {
            i = "/vendor/".length();
        } else {
            return false;
        }
        return name.substring(i).contains("/");
    }

    /** The {@code module} directive of a go.mod: its path, unquoted; null when there is none. */
    static String moduleDirective(String goMod) {
        for (String raw : goMod.split("\\R")) {
            String line = raw;
            int comment = line.indexOf("//");
            if (comment >= 0) {
                line = line.substring(0, comment);
            }
            line = line.strip();
            if (!line.startsWith("module")) {
                continue;
            }
            String rest = line.substring("module".length());
            if (!rest.isEmpty() && !Character.isWhitespace(rest.charAt(0)) && rest.charAt(0) != '"'
                    && rest.charAt(0) != '`') {
                continue;
            }
            rest = rest.strip();
            if (rest.length() >= 2 && (rest.startsWith("\"") && rest.endsWith("\"")
                    || rest.startsWith("`") && rest.endsWith("`"))) {
                rest = rest.substring(1, rest.length() - 1);
            }
            return rest;
        }
        return null;
    }

    /** A module zip of these entries, in order: DEFLATE, DOS-epoch times, no directories. */
    static byte[] zip(List<Archives.Entry> entries) {
        ByteArrayOutputStream buffer = new ByteArrayOutputStream();
        try (ZipOutputStream out = new ZipOutputStream(buffer, StandardCharsets.UTF_8)) {
            out.setLevel(Deflater.DEFAULT_COMPRESSION);
            for (Archives.Entry entry : entries) {
                ZipEntry zip = new ZipEntry(entry.name());
                zip.setTimeLocal(Archives.JAR_TIME);
                zip.setMethod(ZipEntry.DEFLATED);
                out.putNextEntry(zip);
                out.write(entry.bytes());
                out.closeEntry();
            }
        } catch (IOException e) {
            throw new IllegalStateException("writing a module zip in memory failed", e);
        }
        return buffer.toByteArray();
    }

    // --- publishing --------------------------------------------------------------------------------

    Decision.Outcome publish(Module module, Optional<Path> sbom, List<String> include, boolean ifChanged,
                             boolean dryRun) {
        String hash = ContentHash.forType("go").of(BuiltPackage.go(module.zip()), sbom, include, Reactor.NONE);
        return new Decision(new ContentHashes(http, store), console)
                .decide("go", module.path(), module.version(), hash, ifChanged, dryRun, () -> upload(module, hash));
    }

    private void upload(Module module, String hash) {
        put(module, "mod", module.goMod(), "text/plain; charset=utf-8", Map.of());
        put(module, "zip", module.zip(), "application/zip", Map.of("X-Artifacts-Content-Hash", hash));
        console.info("published " + module.path() + "@" + module.version());
    }

    private void put(Module module, String kind, byte[] body, String contentType, Map<String, String> headers) {
        String url = store.goFile(module.path(), module.version(), kind);
        Http.Response response = http.putBytes(url, body, contentType, headers);
        if (response.status() != 200 && response.status() != 201) {
            String message = "the ." + kind + " of " + module.path() + "@" + module.version() + " answered HTTP "
                    + response.status() + " (" + url + ")"
                    + (response.excerpt().isEmpty() ? "" : ": " + response.excerpt());
            throw response.status() >= 500 ? CliException.transport(message) : CliException.policy(message);
        }
    }

    // --- helpers -----------------------------------------------------------------------------------

    private static String relative(Path dir, Path file) {
        return dir.toAbsolutePath().normalize().relativize(file.toAbsolutePath().normalize()).toString()
                .replace(java.io.File.separatorChar, '/');
    }

    private static byte[] read(Path file) {
        try {
            return Files.readAllBytes(file);
        } catch (IOException e) {
            throw CliException.transport("cannot read " + file + ": " + e.getMessage(), e);
        }
    }
}
