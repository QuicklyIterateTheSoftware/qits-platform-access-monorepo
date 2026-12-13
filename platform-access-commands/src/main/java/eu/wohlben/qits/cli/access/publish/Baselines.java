package eu.wohlben.qits.cli.access.publish;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.FileSystems;
import java.nio.file.FileVisitResult;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.PathMatcher;
import java.nio.file.SimpleFileVisitor;
import java.nio.file.StandardCopyOption;
import java.nio.file.attribute.BasicFileAttributes;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Optional;
import java.util.Set;
import java.util.TreeMap;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * What {@code qits artifacts baselines push} and {@code pull} share (qits-3013): the tree of test
 * baselines under a root, the mirrored tree of references under {@code <refs>}, the one reference
 * format, and the bounded parallelism both run their requests with.
 *
 * <p><b>The references live in a mirrored tree, never beside the files.</b> A baseline {@code
 * <root>/<p>} has its reference at {@code <refs>/<p>.ref}: the test tooling scans the real
 * directories, and a {@code .ref} beside a screenshot would read to it as an orphan.
 *
 * <p><b>A reference is one line</b>, {@code sha256:<64 lowercase hex> <size in bytes>} and a line
 * feed, nothing else; it is read back strictly, so a hand-edited or merge-mangled one is a refusal
 * naming the file rather than a download of something else.
 *
 * <p>Public for the {@code screenshots} report kind, which reads the same references out of git
 * ({@link #DEFAULT_REFS}, {@link #SUFFIX}, {@link Reference#read}); everything else stays here.
 */
public final class Baselines {

  /** How many requests run at once. A first push is thousands of files; one at a time takes an hour. */
  static final int PARALLELISM = 8;

  /** The references' directory, relative to the root, unless {@code --refs} names another. */
  public static final String DEFAULT_REFS = ".baselines";

  /** A reference file's suffix. */
  public static final String SUFFIX = ".ref";

  /** Directories never walked, wherever they are: they hold no baseline anybody commits. */
  private static final Set<String> NEVER_WALKED = Set.of(".git", "node_modules");

  /** The media types the {@code ci-baselines} repository accepts, by file extension. */
  private static final Map<String, String> MEDIA_TYPES = Map.of(
      "gif", "image/gif",
      "png", "image/png",
      "html", "text/html",
      "json", "application/json",
      "woff2", "font/woff2");

  private static final Pattern REFERENCE = Pattern.compile("sha256:([0-9a-f]{64}) (0|[1-9][0-9]{0,18})\n");

  private Baselines() {}

  /** One reference: the content id and the size of the file it stands for. */
  public record Reference(String sha256, long size) {

    /** The file's whole text. */
    String text() {
      return sha256 + " " + size + "\n";
    }

    /** {@code text} read strictly, or a refusal naming {@code what}. */
    static Reference parse(String text, String what) {
      Matcher matcher = REFERENCE.matcher(text);
      if (!matcher.matches()) {
        throw CliException.policy(what + " is not a baseline reference: it must be exactly one line, "
            + "'sha256:<64 lowercase hex> <size in bytes>'");
      }
      long size;
      try {
        size = Long.parseLong(matcher.group(2));
      } catch (NumberFormatException tooLarge) {
        throw CliException.policy(what + " names a size no file has");
      }
      return new Reference("sha256:" + matcher.group(1), size);
    }

    /** {@code text} read as strictly as {@link #parse}; empty where that refuses it. */
    public static Optional<Reference> read(String text) {
      try {
        return Optional.of(parse(text, "a reference"));
      } catch (CliException malformed) {
        return Optional.empty();
      }
    }

    /** The reference of the file as it is on disk now. */
    static Reference of(Path file) {
      try {
        return new Reference(Sha256.ofFile(file), Files.size(file));
      } catch (IOException e) {
        throw CliException.transport("cannot read " + file + ": " + e.getMessage(), e);
      }
    }
  }

  /** The {@code --include} globs, each a {@code glob:} {@link PathMatcher} over a root-relative path. */
  record Includes(List<String> globs, List<PathMatcher> matchers) {

    static Includes of(List<String> globs) {
      List<PathMatcher> matchers = new ArrayList<>();
      for (String glob : globs) {
        if (glob == null || glob.isBlank()) {
          throw CliException.policy("--include is empty");
        }
        if (glob.startsWith("/") || glob.contains("\\")) {
          throw CliException.policy("--include '" + glob + "' must be relative to --root, with / between "
              + "directories");
        }
        try {
          matchers.add(FileSystems.getDefault().getPathMatcher("glob:" + glob));
        } catch (IllegalArgumentException e) {
          throw CliException.policy("--include '" + glob + "' is not a glob: " + e.getMessage());
        }
      }
      return new Includes(List.copyOf(globs), List.copyOf(matchers));
    }

    /** Whether any glob matches {@code relative}, a root-relative path with {@code /} separators. */
    boolean matches(String relative) {
      Path path = Path.of(relative);
      for (PathMatcher matcher : matchers) {
        if (matcher.matches(path)) {
          return true;
        }
      }
      return false;
    }
  }

  /** The media type a baseline is uploaded as, or null for an extension the store refuses. */
  static String mediaType(String relative) {
    String name = relative.substring(relative.lastIndexOf('/') + 1);
    int dot = name.lastIndexOf('.');
    return dot < 0 ? null : MEDIA_TYPES.get(name.substring(dot + 1).toLowerCase(Locale.ROOT));
  }

  /** The extensions {@link #mediaType} knows, for a refusal to list. */
  static String knownExtensions() {
    return String.join(", ", new java.util.TreeSet<>(MEDIA_TYPES.keySet()).stream().map(e -> "." + e).toList());
  }

  /**
   * Every regular file under {@code root}, root-relative with {@code /} separators and sorted, never
   * descending into {@code .git}, {@code node_modules} or {@code refs}. Symbolic links are neither
   * followed nor listed.
   */
  static List<String> files(Path root, Path refs) {
    Path stop = refs.toAbsolutePath().normalize();
    List<String> found = new ArrayList<>();
    walk(root, new SimpleFileVisitor<>() {
      @Override
      public FileVisitResult preVisitDirectory(Path dir, BasicFileAttributes attrs) {
        if (!dir.equals(root) && (NEVER_WALKED.contains(dir.getFileName().toString())
            || dir.toAbsolutePath().normalize().equals(stop))) {
          return FileVisitResult.SKIP_SUBTREE;
        }
        return FileVisitResult.CONTINUE;
      }

      @Override
      public FileVisitResult visitFile(Path file, BasicFileAttributes attrs) {
        if (attrs.isRegularFile()) {
          found.add(relative(root, file));
        }
        return FileVisitResult.CONTINUE;
      }
    });
    Collections.sort(found);
    return found;
  }

  /**
   * Every reference under {@code refs}: the baseline's root-relative path (the reference's own path
   * without {@code .ref}) mapped to the reference file, sorted. Nothing when {@code refs} does not
   * exist.
   */
  static Map<String, Path> references(Path refs) {
    Map<String, Path> found = new TreeMap<>();
    if (!Files.isDirectory(refs)) {
      return found;
    }
    walk(refs, new SimpleFileVisitor<>() {
      @Override
      public FileVisitResult visitFile(Path file, BasicFileAttributes attrs) {
        String name = relative(refs, file);
        if (attrs.isRegularFile() && name.endsWith(SUFFIX) && name.length() > SUFFIX.length()) {
          found.put(name.substring(0, name.length() - SUFFIX.length()), file);
        }
        return FileVisitResult.CONTINUE;
      }
    });
    return found;
  }

  /**
   * Write {@code text} to {@code file} only when the file does not already hold exactly it, so an
   * unchanged reference keeps its mtime and {@code git status} stays quiet. True when it wrote.
   */
  static boolean writeIfDifferent(Path file, String text) {
    byte[] bytes = text.getBytes(StandardCharsets.UTF_8);
    try {
      if (Files.isRegularFile(file) && java.util.Arrays.equals(Files.readAllBytes(file), bytes)) {
        return false;
      }
      Files.createDirectories(file.getParent());
      Path temp = Files.createTempFile(file.getParent(), "." + file.getFileName(), ".tmp");
      try {
        Files.write(temp, bytes);
        move(temp, file);
      } finally {
        Files.deleteIfExists(temp);
      }
      return true;
    } catch (IOException e) {
      throw CliException.transport("cannot write " + file + ": " + e.getMessage(), e);
    }
  }

  /** {@code from} onto {@code to}, atomically where the file system can, replacing what is there. */
  static void move(Path from, Path to) throws IOException {
    try {
      Files.move(from, to, StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING);
    } catch (java.nio.file.AtomicMoveNotSupportedException notHere) {
      Files.move(from, to, StandardCopyOption.REPLACE_EXISTING);
    }
  }

  /** Remove every directory under {@code refs} that holds nothing any more, deepest first; never {@code refs}. */
  static void pruneEmptyDirectories(Path refs) {
    if (!Files.isDirectory(refs)) {
      return;
    }
    walk(refs, new SimpleFileVisitor<>() {
      @Override
      public FileVisitResult postVisitDirectory(Path dir, IOException failed) throws IOException {
        if (!dir.equals(refs)) {
          try (var entries = Files.list(dir)) {
            if (entries.findAny().isEmpty()) {
              Files.delete(dir);
            }
          }
        }
        return FileVisitResult.CONTINUE;
      }
    });
  }

  /**
   * {@code relative} under {@code root}, refused when it would land outside it: a reference names
   * its file by its own path, and a reference tree is something a branch can carry.
   */
  static Path under(Path root, String relative, String what) {
    Path base = root.toAbsolutePath().normalize();
    Path resolved = base.resolve(relative).normalize();
    if (!resolved.startsWith(base) || resolved.equals(base)) {
      throw CliException.policy(what + " names a file outside --root");
    }
    return resolved;
  }

  /** One item's failure, named by the file or reference it was about. */
  record Failure(String item, CliException cause) {}

  /** Work on one item; a {@link CliException} is that item's failure, and the others carry on. */
  @FunctionalInterface
  interface Task {
    void run(String item);
  }

  /**
   * {@code task} over every item, {@link #PARALLELISM} at a time. Every item is tried, whatever the
   * others do; what failed comes back in the items' order.
   */
  static List<Failure> inParallel(List<String> items, Task task) {
    if (items.isEmpty()) {
      return List.of();
    }
    ExecutorService pool = Executors.newFixedThreadPool(Math.min(PARALLELISM, items.size()), runnable -> {
      Thread thread = new Thread(runnable, "qits-baselines");
      thread.setDaemon(true);
      return thread;
    });
    try {
      List<Future<Failure>> pending = new ArrayList<>();
      for (String item : items) {
        pending.add(pool.submit(() -> {
          try {
            task.run(item);
            return null;
          } catch (CliException failed) {
            return new Failure(item, failed);
          } catch (RuntimeException unexpected) {
            return new Failure(item, CliException.transport(unexpected.toString(), unexpected));
          }
        }));
      }
      List<Failure> failures = new ArrayList<>();
      for (Future<Failure> future : pending) {
        Failure failure;
        try {
          failure = future.get();
        } catch (InterruptedException e) {
          Thread.currentThread().interrupt();
          throw CliException.transport("interrupted", e);
        } catch (java.util.concurrent.ExecutionException e) {
          throw CliException.transport(String.valueOf(e.getCause()), e.getCause());
        }
        if (failure != null) {
          failures.add(failure);
        }
      }
      return failures;
    } finally {
      pool.shutdownNow();
    }
  }

  /**
   * The exit code for {@code failures}: 2 when every one of them is one a retry may cure (the store
   * unreachable, a 5xx, an I/O failure), 1 as soon as one is not.
   */
  static int exitCode(List<Failure> failures) {
    return failures.stream().allMatch(f -> f.cause().code() == ExitCode.TRANSPORT)
        ? ExitCode.TRANSPORT : ExitCode.POLICY;
  }

  private static String relative(Path root, Path file) {
    List<String> parts = new ArrayList<>();
    for (Path part : root.relativize(file)) {
      parts.add(part.toString());
    }
    return String.join("/", parts);
  }

  private static void walk(Path start, SimpleFileVisitor<Path> visitor) {
    try {
      Files.walkFileTree(start, visitor);
    } catch (IOException e) {
      throw CliException.transport("cannot read " + start + ": " + e.getMessage(), e);
    }
  }
}
