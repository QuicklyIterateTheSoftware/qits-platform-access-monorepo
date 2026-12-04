package eu.wohlben.qits.cli.access.report;

import java.io.IOException;
import java.io.UncheckedIOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.FileVisitResult;
import java.nio.file.Files;
import java.nio.file.InvalidPathException;
import java.nio.file.Path;
import java.nio.file.SimpleFileVisitor;
import java.nio.file.attribute.BasicFileAttributes;
import java.util.Map;
import java.util.Optional;
import java.util.Set;
import java.util.TreeMap;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * The Go modules in a tree: each {@code go.mod}'s {@code module} path and its directory. Go tools name
 * a package by its import path ({@code <module>/<dir>}), never by its place on disk, so this turns one
 * into the other. The module path is read from {@code go.mod}, never assumed: it holds the platform's
 * domain.
 */
final class GoModules {

    private static final Set<String> NEVER = Set.of("vendor", "node_modules", "testdata", ".git", "target");
    private static final int MAX_DEPTH = 8;
    private static final Pattern MODULE = Pattern.compile("(?m)^\\s*module\\s+(\"[^\"]+\"|`[^`]+`|\\S+)");

    /** Module path to its directory, absolute and normalized. */
    private final Map<String, Path> modules;

    private GoModules(Map<String, Path> modules) {
        this.modules = modules;
    }

    /** Every {@code go.mod} under {@code root}, outside vendor, testdata and node_modules. */
    static GoModules under(Path root) {
        Map<String, Path> found = new TreeMap<>();
        Path base = root.toAbsolutePath().normalize();
        if (!Files.isDirectory(base)) {
            return new GoModules(found);
        }
        try {
            Files.walkFileTree(base, Set.of(), MAX_DEPTH, new SimpleFileVisitor<>() {
                @Override
                public FileVisitResult preVisitDirectory(Path dir, BasicFileAttributes attributes) {
                    Path name = dir.getFileName();
                    return !dir.equals(base) && name != null && NEVER.contains(name.toString())
                            ? FileVisitResult.SKIP_SUBTREE : FileVisitResult.CONTINUE;
                }

                @Override
                public FileVisitResult visitFile(Path file, BasicFileAttributes attributes) {
                    if (attributes.isRegularFile() && file.getFileName().toString().equals("go.mod")) {
                        module(file).ifPresent(path -> found.putIfAbsent(path, file.getParent()));
                    }
                    return FileVisitResult.CONTINUE;
                }

                @Override
                public FileVisitResult visitFileFailed(Path file, IOException unreadable) {
                    return FileVisitResult.CONTINUE;
                }
            });
        } catch (IOException | UncheckedIOException unreadable) {
            // What was found so far is what there is.
        }
        return new GoModules(found);
    }

    /** The {@code module} directive of a {@code go.mod}; empty when it has none or cannot be read. */
    static Optional<String> module(Path goMod) {
        try {
            if (Files.size(goMod) > 1024 * 1024) {
                return Optional.empty();
            }
            Matcher m = MODULE.matcher(Files.readString(goMod, StandardCharsets.UTF_8));
            if (!m.find()) {
                return Optional.empty();
            }
            String path = m.group(1);
            if (path.startsWith("\"") || path.startsWith("`")) {
                path = path.substring(1, path.length() - 1);
            }
            return path.isBlank() ? Optional.empty() : Optional.of(path);
        } catch (IOException | UncheckedIOException unreadable) {
            return Optional.empty();
        }
    }

    /**
     * Where {@code importPath} (a package, or a package and a file name) sits on disk: under the module
     * with the longest path that prefixes it. Empty when no module in the tree holds it.
     */
    Optional<Path> resolve(String importPath) {
        if (importPath == null || importPath.isBlank()) {
            return Optional.empty();
        }
        String best = null;
        for (String module : modules.keySet()) {
            if ((importPath.equals(module) || importPath.startsWith(module + "/"))
                    && (best == null || module.length() > best.length())) {
                best = module;
            }
        }
        if (best == null) {
            return Optional.empty();
        }
        String rest = importPath.substring(best.length());
        Path dir = modules.get(best);
        try {
            Path resolved = (rest.isEmpty() ? dir : dir.resolve(rest.substring(1))).normalize();
            return resolved.startsWith(dir) ? Optional.of(resolved) : Optional.empty();
        } catch (InvalidPathException notAPath) {
            return Optional.empty();
        }
    }
}
