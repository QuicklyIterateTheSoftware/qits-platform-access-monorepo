package eu.wohlben.qits.cli.access.worktree;

import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliFailure;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.regex.Pattern;
import java.util.stream.Stream;

/**
 * Where an item's worktrees live (qits-2982). The checkout is a clone of the wrapper, every
 * submodule a clone of its own inside it; it is only ever read and given git metadata (fetches, a
 * worktree's bookkeeping), never a change to its working tree. Beside it, {@code worktrees/}:
 *
 * <pre>
 *   &lt;checkout parent&gt;/worktrees/&lt;qualified id&gt;/&lt;wrapper&gt;       the wrapper's worktree
 *   &lt;checkout parent&gt;/worktrees/&lt;qualified id&gt;/&lt;repository&gt;    one per submodule repository
 *   &lt;checkout parent&gt;/worktrees/&lt;qualified id&gt;/.m2/repository   the item's own Maven repository
 * </pre>
 *
 * A submodule's repository is found by its {@code .gitmodules} name, which on this estate is the
 * bare repository name (the wrapper's CLAUDE.md, "Adding a submodule").
 */
final class Layout {

    /** The variable that names the checkout when --checkout does not. */
    static final String CHECKOUT_ENV = "QITS_WORKTREE_CHECKOUT";
    /** The standing agent's wrapper repository name, set by qits-workspaces' workspace-daemon. */
    static final String WRAPPER_ENV = "QITS_WORKTREE_WRAPPER";
    /** Legacy wrapper name set by qits-agents-daemon, kept as a fallback during transition. */
    static final String LEGACY_WRAPPER_ENV = "QITS_AGENTS_DAEMON_WRAPPER";
    static final String MAVEN_DIR = ".m2";

    /** A qualified id: the project's slug, a dash, the number. */
    static final Pattern QUALIFIED_ID = Pattern.compile("[a-z0-9][a-z0-9-]*-[0-9]+");
    /** A repository name: what a directory under the item's may be called. */
    static final Pattern REPOSITORY = Pattern.compile("[A-Za-z0-9][A-Za-z0-9._-]*");

    final Path checkout;
    final String wrapper;
    final Path root;
    private final Map<String, String> env;
    private Map<String, String> submodules;

    private Layout(Path checkout, String wrapperName, Map<String, String> env) {
        this.checkout = checkout;
        this.wrapper = wrapperName != null ? wrapperName : checkout.getFileName().toString();
        Path parent = checkout.getParent();
        this.root = (parent == null ? checkout : parent).resolve("worktrees");
        this.env = env;
    }

    /** The layout around the checkout --checkout names, else {@value #CHECKOUT_ENV}, else {@code /workspace/<wrapper>}. */
    static Layout of(String option, Map<String, String> env) throws CliFailure {
        String wrapperName = blankToNull(env.get(WRAPPER_ENV));
        if (wrapperName == null) {
            wrapperName = blankToNull(env.get(LEGACY_WRAPPER_ENV));
        }
        String named = blankToNull(option);
        if (named == null) {
            named = blankToNull(env.get(CHECKOUT_ENV));
        }
        if (named == null && wrapperName != null) {
            named = "/workspace/" + wrapperName;
        }
        if (named == null) {
            throw new CliFailure("Name the checkout the worktrees are made from: --checkout <wrapper clone>, or set "
                    + CHECKOUT_ENV + ".", CliFailure.USAGE);
        }
        Path checkout = Path.of(named).toAbsolutePath().normalize();
        if (!Files.exists(checkout.resolve(".git"))) {
            throw new CliFailure(SafeText.line(checkout.toString()) + " is not a clone of a wrapper: it has no .git.",
                    CliFailure.USAGE);
        }
        return new Layout(checkout, wrapperName, env);
    }

    /** The qualified id as given, or a usage failure: the local commands find an item's directory by it. */
    static String qualifiedId(String item) throws CliFailure {
        String id = item == null ? "" : item.strip();
        if (!QUALIFIED_ID.matcher(id).matches()) {
            throw new CliFailure("Name the item by its qualified id, like qits-123, not '" + SafeText.line(id) + "'.",
                    CliFailure.USAGE);
        }
        return id;
    }

    /** A repository name as given, or a usage failure: it becomes a directory name. */
    static String repositoryName(String repo) throws CliFailure {
        String name = repo == null ? "" : repo.strip();
        if (!REPOSITORY.matcher(name).matches() || name.contains("..")) {
            throw new CliFailure("'" + SafeText.line(name) + "' is not a repository name.", CliFailure.USAGE);
        }
        return name;
    }

    Path itemDir(String qid) {
        return root.resolve(qid);
    }

    Path worktree(String qid, String repository) {
        return itemDir(qid).resolve(repository);
    }

    Path maven(String qid) {
        return itemDir(qid).resolve(MAVEN_DIR).resolve("repository");
    }

    /**
     * The clone a repository's worktrees are made from: the checkout for the wrapper, else the
     * submodule {@code .gitmodules} declares under that name (or, failing that, at a path ending in
     * it). A failure says why there is none.
     */
    Path clone(String repository) throws CliFailure, InterruptedException {
        if (repository.equals(wrapper)) {
            return checkout;
        }
        String path = submodules().get(repository);
        if (path == null) {
            path = submodules().values().stream()
                    .filter(p -> p.equals(repository) || p.endsWith("/" + repository)).findFirst().orElse(null);
        }
        if (path == null) {
            throw new CliFailure("the wrapper's .gitmodules declares no submodule " + repository, CliFailure.FAILED);
        }
        Path clone = checkout.resolve(path).normalize();
        if (!clone.startsWith(checkout) || !Files.exists(clone.resolve(".git"))) {
            throw new CliFailure("the submodule " + SafeText.line(path) + " is not checked out in "
                    + SafeText.line(checkout.toString()), CliFailure.FAILED);
        }
        return clone;
    }

    /** The worktree directories under the item's, by repository name, in name order; .m2 is not one. */
    List<String> existing(String qid) throws CliFailure {
        Path dir = itemDir(qid);
        List<String> names = new ArrayList<>();
        if (!Files.isDirectory(dir)) {
            return names;
        }
        try (Stream<Path> entries = Files.list(dir)) {
            entries.filter(Files::isDirectory).map(p -> p.getFileName().toString())
                    .filter(name -> !name.equals(MAVEN_DIR)).sorted().forEach(names::add);
        } catch (IOException e) {
            throw new CliFailure("Cannot list " + SafeText.line(dir.toString()) + ": " + e.getMessage(), CliFailure.FAILED);
        }
        return names;
    }

    /** {@code .gitmodules} of the checkout: submodule name to path, read once. */
    private Map<String, String> submodules() throws CliFailure, InterruptedException {
        if (submodules == null) {
            submodules = new LinkedHashMap<>();
            Git git = new Git(checkout.toString(), env);
            String keys = git.ask("config", "-f", ".gitmodules", "--name-only", "--get-regexp", "^submodule\\..*\\.path$");
            if (keys != null) {
                for (String key : keys.lines().map(String::strip).filter(line -> !line.isEmpty()).toList()) {
                    String name = key.substring("submodule.".length(), key.length() - ".path".length());
                    String path = git.ask("config", "-f", ".gitmodules", "--get", key);
                    if (path != null && !path.isBlank()) {
                        submodules.put(name, path.strip());
                    }
                }
            }
        }
        return submodules;
    }

    private static String blankToNull(String value) {
        return value == null || value.isBlank() ? null : value.strip();
    }
}
