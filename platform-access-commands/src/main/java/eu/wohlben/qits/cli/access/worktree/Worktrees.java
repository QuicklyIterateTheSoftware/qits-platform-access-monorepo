package eu.wohlben.qits.cli.access.worktree;

import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliFailure;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.Comparator;
import java.util.List;
import java.util.Map;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import java.util.stream.Stream;

/**
 * The git and file steps of {@code qits worktree} (qits-2982), each on one repository's worktree.
 * Nothing here talks to the platform: the commands decide which repositories and which branch, and
 * what the platform says about pushes and releases.
 * <p>
 * The checkout's working tree is never written. A worktree is made with {@code git -C <clone>
 * worktree add}, which writes only the clone's git metadata and the new directory, and removed with
 * {@code git worktree remove} through the same clone, which refuses a worktree with changes.
 */
final class Worktrees {

    static final String MAIN = "refs/remotes/origin/main";

    private final Layout layout;
    private final Map<String, String> env;

    Worktrees(Layout layout, Map<String, String> env) {
        this.layout = layout;
        this.env = env;
    }

    /**
     * Makes, or finds, {@code repository}'s worktree of item {@code qid} on {@code branch}, and says
     * which in a few words: {@code reused}, or {@code created} and where the branch came from. The
     * clone fetches main and the branch first; a fetch that fails is not the end (the worktree is
     * made from what the clone has), but the answer says so.
     */
    String create(String qid, String repository, String branch) throws CliFailure, InterruptedException {
        Path path = layout.worktree(qid, repository);
        if (Files.exists(path)) {
            String on = branchOf(path);
            if (on == null) {
                throw new CliFailure(SafeText.line(path.toString()) + " is there and is not a worktree; move it away "
                        + "first", CliFailure.FAILED);
            }
            if (!on.equals(branch)) {
                throw new CliFailure(SafeText.line(path.toString()) + " is a worktree on " + SafeText.line(on)
                        + ", not " + branch, CliFailure.FAILED);
            }
            return "reused, on " + branch;
        }
        Path clone = layout.clone(repository);
        Git git = new Git(clone.toString(), env);
        Git.Result fetchMain = git.attempt("fetch", "-q", "--no-recurse-submodules", "origin",
                "+refs/heads/main:" + MAIN);
        // The item's branch on origin, when there is one: absent is the ordinary case for a new item.
        git.attempt("fetch", "-q", "--no-recurse-submodules", "origin",
                "+refs/heads/" + branch + ":refs/remotes/origin/" + branch);
        // A worktree directory removed by hand leaves its bookkeeping behind, and git then refuses the
        // path; prune drops only bookkeeping whose directory is gone.
        git.attempt("worktree", "prune");
        try {
            Files.createDirectories(path.getParent());
        } catch (IOException e) {
            throw new CliFailure("Cannot make " + SafeText.line(path.getParent().toString()) + ": " + e.getMessage(),
                    CliFailure.FAILED);
        }
        String from;
        if (git.ask("rev-parse", "--verify", "--quiet", "refs/heads/" + branch) != null) {
            git.run("worktree", "add", "-q", path.toString(), branch);
            from = "the existing local branch";
        } else if (git.ask("rev-parse", "--verify", "--quiet", "refs/remotes/origin/" + branch) != null) {
            git.run("worktree", "add", "-q", "--track", "-b", branch, path.toString(), "origin/" + branch);
            from = "origin/" + branch;
        } else if (git.ask("rev-parse", "--verify", "--quiet", MAIN) != null) {
            git.run("worktree", "add", "-q", "--no-track", "-b", branch, path.toString(), MAIN);
            from = "origin/main";
        } else {
            throw new CliFailure(SafeText.line(clone.toString()) + " has no origin/main to start " + branch + " from"
                    + (fetchMain.exit() == 0 ? "" : ": " + fetchMain.describe()), CliFailure.FAILED);
        }
        return "created on " + branch + " from " + from
                + (fetchMain.exit() == 0 ? "" : " (the fetch of main failed, so origin/main may be behind)");
    }

    /**
     * Removes {@code repository}'s worktree of item {@code qid} through the clone that made it, and
     * says what happened. Git's own refusal (changes in the worktree) is the failure.
     */
    String remove(String qid, String repository) throws CliFailure, InterruptedException {
        Path path = layout.worktree(qid, repository);
        if (!Files.exists(path)) {
            return "not there";
        }
        String common = commonDir(path);
        if (common == null) {
            throw new CliFailure(SafeText.line(path.toString()) + " is not a worktree; nothing was removed",
                    CliFailure.FAILED);
        }
        Git owner = new Git(path.getParent().toString(), env);
        owner.run("--git-dir=" + common, "worktree", "remove", path.toString());
        return "removed";
    }

    /** The branch the worktree at {@code path} is on, or null when it is not a worktree of its own. */
    String branchOf(Path path) throws CliFailure, InterruptedException {
        Git git = new Git(path.toString(), env);
        String top = git.ask("rev-parse", "--show-toplevel");
        if (top == null || !samePath(Path.of(top), path)) {
            return null;
        }
        String branch = git.ask("symbolic-ref", "--quiet", "--short", "HEAD");
        return branch == null ? "a detached HEAD" : branch;
    }

    /** The paths {@code git status} names as changed or untracked in the worktree, ignored files left out. */
    List<String> changes(Path path) throws CliFailure, InterruptedException {
        Git.Result status = new Git(path.toString(), env).attempt("status", "--porcelain", "--untracked-files=normal",
                "--ignore-submodules=dirty");
        if (status.exit() != 0) {
            throw new CliFailure(status.describe(), CliFailure.FAILED);
        }
        // Not stripped: the first line's leading blank is a status column, not padding.
        return status.out()
                .lines().filter(line -> !line.isBlank())
                .map(line -> SafeText.line(line.length() > 3 ? line.substring(3) : line.strip())).toList();
    }

    /**
     * The worktree's commits that its clone's {@code origin/main} lacks, newest first. A lagging
     * {@code origin/main} only makes this longer, never shorter, so it is what is asked of the platform,
     * not the answer.
     */
    List<String> localCommits(Path path) throws CliFailure, InterruptedException {
        Git git = new Git(path.toString(), env);
        String head = git.ask("rev-parse", "--verify", "--quiet", "HEAD");
        if (head == null) {
            return List.of();
        }
        String range = git.ask("rev-parse", "--verify", "--quiet", MAIN) == null
                ? git.run("rev-list", "HEAD") : git.run("rev-list", "HEAD", "^" + MAIN);
        return range.lines().filter(line -> !line.isBlank()).toList();
    }

    /** The commit the worktree's HEAD is at, or null. */
    String head(Path path) throws CliFailure, InterruptedException {
        return new Git(path.toString(), env).ask("rev-parse", "--verify", "--quiet", "HEAD");
    }

    // --- the item's Maven repository ---

    /** Makes the item's own Maven repository, when it is not there yet; the flags that use it. */
    String setUpMaven(String qid) throws CliFailure {
        Path repository = layout.maven(qid);
        try {
            Files.createDirectories(repository);
        } catch (IOException e) {
            throw new CliFailure("Cannot make " + SafeText.line(repository.toString()) + ": " + e.getMessage(),
                    CliFailure.FAILED);
        }
        return mavenFlags(qid);
    }

    /**
     * {@code -Dmaven.repo.local=<item's> -Dmaven.repo.local.tail=<shared>}: the item's repository
     * first, and the shared one behind it, read only (Maven 3.9's chained local repository), so a
     * build finds what is already there and writes only the item's. The shared one is the
     * {@code -Dmaven.repo.local} MAVEN_OPTS names, else {@code ~/.m2/repository}; no tail when it is
     * not there.
     */
    String mavenFlags(String qid) {
        String flags = "-Dmaven.repo.local=" + layout.maven(qid);
        Path shared = sharedMaven();
        return shared == null ? flags : flags + " -Dmaven.repo.local.tail=" + shared;
    }

    private static final Pattern REPO_LOCAL = Pattern.compile("-Dmaven\\.repo\\.local=(\\S+)");

    Path sharedMaven() {
        String opts = env.get("MAVEN_OPTS");
        Path shared = null;
        if (opts != null) {
            Matcher named = REPO_LOCAL.matcher(opts);
            if (named.find()) {
                shared = Path.of(named.group(1));
            }
        }
        if (shared == null && env.get("HOME") != null && !env.get("HOME").isBlank()) {
            shared = Path.of(env.get("HOME"), ".m2", "repository");
        }
        return shared != null && Files.isDirectory(shared) ? shared.toAbsolutePath().normalize() : null;
    }

    /** A Maven coordinate segment: no separators, no parent references. */
    private static final Pattern SEGMENT = Pattern.compile("[A-Za-z0-9_][A-Za-z0-9._-]*");

    /**
     * Deletes {@code groupId:artifactId[:version]} from the item's Maven repository only: one
     * version, or every version of the artifact. Answers the directory it deleted, or null when there
     * was nothing to delete.
     */
    Path drop(String qid, String coordinate) throws CliFailure {
        String[] parts = coordinate == null ? new String[0] : coordinate.strip().split(":", -1);
        if (parts.length < 2 || parts.length > 3) {
            throw new CliFailure("Name the artifact as <groupId>:<artifactId>[:<version>], not '"
                    + SafeText.line(String.valueOf(coordinate)) + "'.", CliFailure.USAGE);
        }
        for (String part : parts) {
            if (!SEGMENT.matcher(part).matches() || part.contains("..")) {
                throw new CliFailure("'" + SafeText.line(part) + "' is not a usable part of a Maven coordinate.",
                        CliFailure.USAGE);
            }
        }
        Path repository = layout.maven(qid);
        Path target = repository.resolve(parts[0].replace('.', '/')).resolve(parts[1]);
        if (parts.length == 3) {
            target = target.resolve(parts[2]);
        }
        target = target.normalize();
        if (!target.startsWith(repository) || target.equals(repository)) {
            throw new CliFailure("'" + SafeText.line(coordinate) + "' points outside the item's Maven repository.",
                    CliFailure.USAGE);
        }
        if (!Files.isDirectory(target)) {
            return null;
        }
        deleteTree(target);
        return target;
    }

    /** Deletes the item's Maven repository, and the item's directory when nothing else is left in it. */
    void dropItemDirectory(String qid) throws CliFailure {
        Path maven = layout.itemDir(qid).resolve(Layout.MAVEN_DIR);
        if (Files.isDirectory(maven)) {
            deleteTree(maven);
        }
        Path dir = layout.itemDir(qid);
        try (Stream<Path> left = Files.isDirectory(dir) ? Files.list(dir) : Stream.empty()) {
            if (Files.isDirectory(dir) && left.findAny().isEmpty()) {
                Files.delete(dir);
            }
        } catch (IOException e) {
            throw new CliFailure("Cannot remove " + SafeText.line(dir.toString()) + ": " + e.getMessage(),
                    CliFailure.FAILED);
        }
    }

    private static void deleteTree(Path top) throws CliFailure {
        try (Stream<Path> all = Files.walk(top)) {
            for (Path path : all.sorted(Comparator.reverseOrder()).toList()) {
                Files.delete(path);
            }
        } catch (IOException e) {
            throw new CliFailure("Cannot delete " + SafeText.line(top.toString()) + ": " + e.getMessage(),
                    CliFailure.FAILED);
        }
    }

    private String commonDir(Path path) throws CliFailure, InterruptedException {
        Git git = new Git(path.toString(), env);
        String top = git.ask("rev-parse", "--show-toplevel");
        if (top == null || !samePath(Path.of(top), path)) {
            return null;
        }
        String common = git.ask("rev-parse", "--path-format=absolute", "--git-common-dir");
        return common == null || common.isBlank() ? null : common;
    }

    private static boolean samePath(Path a, Path b) {
        try {
            return a.toRealPath().equals(b.toRealPath());
        } catch (IOException e) {
            return a.toAbsolutePath().normalize().equals(b.toAbsolutePath().normalize());
        }
    }
}
