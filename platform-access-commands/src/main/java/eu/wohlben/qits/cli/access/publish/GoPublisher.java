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
 * a proxy would serve for a tag); outside one, every regular file. Then the rules of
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
     * @param exclude a file never packed (the SBOM), or null
     */
    static Module pack(Path dir, String module, String version, Path exclude, Console console) {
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
        for (String file : candidates(dir, console)) {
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

    /**
     * The files to consider, relative to {@code dir} with {@code /}: git's tracked files when
     * {@code dir} is inside a work tree, else every regular file below it.
     */
    private static List<String> candidates(Path dir, Console console) {
        Optional<List<String>> tracked = tracked(dir, console);
        if (tracked.isPresent()) {
            return tracked.get();
        }
        List<String> files = new ArrayList<>();
        try (Stream<Path> walk = Files.walk(dir)) {
            for (Path file : (Iterable<Path>) walk::iterator) {
                if (Files.isRegularFile(file, LinkOption.NOFOLLOW_LINKS)) {
                    files.add(relative(dir, file));
                }
            }
        } catch (IOException e) {
            throw CliException.transport("cannot list " + dir + ": " + e.getMessage(), e);
        }
        return files;
    }

    private static Optional<List<String>> tracked(Path dir, Console console) {
        Git git = new Git(dir);
        try {
            Git.Result inside = git.run("rev-parse", "--is-inside-work-tree");
            if (!inside.ok() || !inside.text().strip().equals("true")) {
                console.info(dir + " is not in a git work tree; packing every file in it");
                return Optional.empty();
            }
            Git.Result listed = git.run("ls-files", "-z", "--cached", "--", ".");
            if (!listed.ok()) {
                throw CliException.transport("git ls-files in " + dir + " failed: " + Git.said(listed));
            }
            List<String> files = new ArrayList<>();
            for (String name : listed.text().split("\0")) {
                if (!name.isEmpty()) {
                    files.add(name);
                }
            }
            return Optional.of(files);
        } catch (Git.Failure e) {
            console.info("cannot ask git which files " + dir + " tracks (" + e.getMessage()
                    + "); packing every file in it");
            return Optional.empty();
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
