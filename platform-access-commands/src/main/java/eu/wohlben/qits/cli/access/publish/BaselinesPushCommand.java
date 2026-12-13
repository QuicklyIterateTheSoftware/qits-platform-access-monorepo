package eu.wohlben.qits.cli.access.publish;

import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;

/**
 * {@code qits artifacts baselines push} (qits-3013): every baseline the includes match, uploaded
 * when the store lacks it, then its reference written. The order is the guarantee: a reference is
 * written only after the store answered that it holds the bytes, so a committed reference never
 * names a blob nobody uploaded.
 */
@TuiCommand(interaction = Interaction.CI_ONLY)
@CommandLine.Command(name = "push", mixinStandardHelpOptions = true,
        description = {"Upload the test baselines under --root that --include matches to the artifacts store, "
                + "and write each one's reference, <refs>/<path>.ref.",
                "For every matching file: its sha-256 and size; when its reference already names exactly "
                        + "those, nothing more (the store is not asked: a reference is only written after the "
                        + "store held the bytes); otherwise uploaded (to the store's ci-baselines repository, "
                        + "labelled with --repository and the path) when the store does not hold those bytes, "
                        + "then its reference written. Then every reference whose path "
                        + "--include matches and whose file is gone is deleted, with the directories that leaves "
                        + "empty, unless --keep-missing matches it too: then it stays. One line at the end: N files, C unchanged, U uploaded, S already stored, "
                        + "R references written, D references deleted. A second run right after changes nothing "
                        + "and sends no request."},
        footerHeading = "%nExamples:%n",
        footer = {
                "  qits artifacts baselines push --include '**/__screenshots__/**' "
                        + "--include 'src/testing/browser/freezes/**'",
                "  qits artifacts baselines push --root web --refs .baselines --include '**/*.png' --verbose",
                "  qits artifacts baselines push --include '**/__screenshots__/**' "
                        + "--keep-missing '**/__screenshots__/**'",
                "  qits artifacts baselines push --include 'tapes/recordings/**'",
                "",
                "- Only .gif, .html, .json, .png and .woff2 files are taken: any other file an include matches is "
                        + "refused, naming it, before anything is uploaded.",
                "- .git, node_modules and the references' own directory are never walked. Symbolic links are "
                        + "skipped.",
                "- --keep-missing is for a run that did not render every baseline and had none downloaded: a "
                        + "test that skipped itself leaves its baseline's reference as it is. What such a run no "
                        + "longer needs is deleted by the tool that knows it (qits-angular screenshots --prune "
                        + "--refs), not by push.",
                "- A failed upload fails the command and names the file; that file's reference is not written. "
                        + "The other files are still uploaded and referenced.",
                "- A 502, 503 or 504, or a request that got no answer, is tried again after 1, 2, 4, 8, 15 and "
                        + "30 seconds before it fails the file: a short redeploy of the store does not fail the run.",
                "- Only a CI run may upload, so the token comes from QITS_PUBLISH_TOKEN_COMMAND, else "
                        + "QITS_PUBLISH_TOKEN, as for `qits artifacts publish`; one token is presented for up to a "
                        + "minute rather than minted per request.",
                "- --repository defaults to QITS_CI_REPO_NAME, which qits-ci sets in every step, else the name of "
                        + "the git remote origin under --root (the last path segment, without .git)."},
        exitCodeListHeading = "%nExit codes:%n",
        exitCodeList = {
                "0:Every matching file is in the store and referenced.",
                "1:Refused, and re-running will not help: invalid arguments, a file of an extension the store "
                        + "does not take, no repository name, or a 4xx.",
                "2:Could not ask, or could not be answered: the store unreachable, an I/O failure, a 5xx, or "
                        + "QITS_DOMAIN not set. A step may retry a 2."})
public class BaselinesPushCommand extends AbstractPublishCommand {

    /** The variable qits-ci names a run's repository by, in every step. */
    static final String REPOSITORY_VARIABLE = "QITS_CI_REPO_NAME";

    /** How long one minted token is presented again (see {@link PublishCredential#reusedFor}). */
    private static final Duration TOKEN_REUSE = Duration.ofMinutes(1);

    @CommandLine.Option(names = "--root", paramLabel = "<dir>", defaultValue = ".",
            description = "The directory the baselines' paths are relative to. Default: the current directory.")
    String root;

    @CommandLine.Option(names = "--refs", paramLabel = "<dir>", defaultValue = Baselines.DEFAULT_REFS,
            description = "Where the references are written, relative to --root. Default: .baselines.")
    String refs;

    @CommandLine.Option(names = "--include", paramLabel = "<glob>", required = true,
            description = "A glob of baseline paths relative to --root, such as '**/__screenshots__/**'. "
                    + "Repeat it for more; at least one.")
    List<String> includes = new ArrayList<>();

    @CommandLine.Option(names = "--keep-missing", paramLabel = "<glob>",
            description = "A glob of baseline paths, like --include, whose reference stays when its file is "
                    + "not there. Repeat it for more. Default: none, so every reference whose file is gone is "
                    + "deleted.")
    List<String> keepMissing = new ArrayList<>();

    @CommandLine.Option(names = "--repository", paramLabel = "<name>",
            description = "The repository the baselines belong to, sent with each upload. Default: "
                    + "QITS_CI_REPO_NAME, else the git remote origin's name.")
    String repository;

    @CommandLine.Option(names = "--store-repository", paramLabel = "<name>",
            defaultValue = BaselineStore.DEFAULT_REPOSITORY,
            description = "The artifacts store's repository the bytes go to. Default: ci-baselines.")
    String storeRepository;

    @CommandLine.Option(names = "--verbose", description = "Also print one line per file.")
    boolean verbose;

    @Override
    protected int run(Env env, Console console) {
        Path rootDir = Path.of(root);
        if (!Files.isDirectory(rootDir)) {
            throw CliException.policy("--root " + root + " is not a directory");
        }
        Path refsDir = rootDir.resolve(refs);
        Baselines.Includes matching = Baselines.Includes.of(includes);
        // A baseline the run did not render may still be wanted (qits-3418): with no download first,
        // only the reference says it exists, and only the prune may decide it is gone.
        Baselines.Includes kept = keepMissing.isEmpty() ? null : Baselines.Includes.of(keepMissing);
        List<String> files = Baselines.files(rootDir, refsDir).stream().filter(matching::matches).toList();
        refuseWhatTheStoreWouldNotTake(files);
        String source = repository == null ? repositoryOf(env, rootDir) : repository;
        BaselineStore store = new BaselineStore(http(TOKEN_REUSE), store(env), storeRepository);

        AtomicInteger unchanged = new AtomicInteger();
        AtomicInteger uploaded = new AtomicInteger();
        AtomicInteger stored = new AtomicInteger();
        AtomicInteger written = new AtomicInteger();
        List<Baselines.Failure> failures = Baselines.inParallel(files, relative -> {
            Path file = rootDir.resolve(relative);
            Baselines.Reference reference = Baselines.Reference.of(file);
            Path referenceFile = refsDir.resolve(relative + Baselines.SUFFIX);
            // The reference already names these bytes (qits-3360): it was written only after the
            // store answered that it holds them, so it is the proof, and the store is not asked.
            if (reference.equals(existing(referenceFile))) {
                unchanged.incrementAndGet();
                if (verbose) {
                    console.info("unchanged " + relative);
                }
                return;
            }
            if (store.has(reference.sha256())) {
                stored.incrementAndGet();
                if (verbose) {
                    console.info("already stored " + relative);
                }
            } else {
                store.upload(file, reference.sha256(), Baselines.mediaType(relative), source, relative);
                uploaded.incrementAndGet();
                if (verbose) {
                    console.info("uploaded " + relative + " (" + reference.size() + " bytes)");
                }
            }
            // Only now: the store has answered that it holds these bytes.
            if (Baselines.writeIfDifferent(referenceFile, reference.text())) {
                written.incrementAndGet();
            }
        });

        int deleted = 0;
        for (Map.Entry<String, Path> reference : Baselines.references(refsDir).entrySet()) {
            String relative = reference.getKey();
            if (matching.matches(relative) && !Files.exists(rootDir.resolve(relative))
                    && (kept == null || !kept.matches(relative))) {
                try {
                    Files.delete(reference.getValue());
                } catch (IOException e) {
                    throw CliException.transport("cannot delete " + reference.getValue() + ": " + e.getMessage(), e);
                }
                deleted++;
                if (verbose) {
                    console.info("deleted the reference of " + relative + ", whose file is gone");
                }
            }
        }
        Baselines.pruneEmptyDirectories(refsDir);

        console.answer(files.size() + " files, " + unchanged.get() + " unchanged, " + uploaded.get() + " uploaded, "
                + stored.get()
                + " already stored, " + written.get() + " references written, " + deleted + " references deleted");
        if (!failures.isEmpty()) {
            report(console, failures);
            throw new CliException(Baselines.exitCode(failures), failures.size() + " of " + files.size()
                    + " files were not pushed and have no new reference: " + names(failures));
        }
        return ExitCode.OK;
    }

    /**
     * The reference already at {@code referenceFile}, or null when there is none or it is not a
     * well-formed reference (then the store is asked, as for a new file).
     */
    private static Baselines.Reference existing(Path referenceFile) {
        if (!Files.isRegularFile(referenceFile)) {
            return null;
        }
        try {
            return Baselines.Reference.parse(Files.readString(referenceFile, StandardCharsets.UTF_8), "");
        } catch (IOException | CliException unreadable) {
            return null;
        }
    }

    /**
     * Every file an include matches that the store would refuse, named before anything is sent: an
     * extension it has no media type for, or a path that cannot travel as a header value.
     */
    private static void refuseWhatTheStoreWouldNotTake(List<String> files) {
        List<String> unknown = new ArrayList<>();
        List<String> unsendable = new ArrayList<>();
        for (String file : files) {
            if (Baselines.mediaType(file) == null) {
                unknown.add(file);
            } else if (!file.chars().allMatch(c -> c >= 0x20 && c < 0x7f)) {
                unsendable.add(file);
            }
        }
        if (!unknown.isEmpty()) {
            throw CliException.policy("nothing was uploaded: the store takes only " + Baselines.knownExtensions()
                    + " baselines, and --include matches " + unknown.size() + " other file"
                    + (unknown.size() == 1 ? "" : "s") + ": " + String.join(", ", first(unknown)));
        }
        if (!unsendable.isEmpty()) {
            throw CliException.policy("nothing was uploaded: a baseline's path travels as a header value, which "
                    + "takes printable ASCII only, and these paths are not: " + String.join(", ", first(unsendable)));
        }
    }

    /**
     * The repository the baselines belong to: qits-ci's {@code QITS_CI_REPO_NAME}, else the last
     * segment of {@code git remote get-url origin} under the root, without {@code .git}.
     */
    static String repositoryOf(Env env, Path root) {
        String named = env.get(REPOSITORY_VARIABLE);
        if (named != null && !named.isBlank()) {
            return named.strip();
        }
        String origin = gitOrigin(root);
        if (origin != null) {
            String trimmed = origin.strip().replaceAll("/+$", "");
            String name = trimmed.substring(Math.max(trimmed.lastIndexOf('/'), trimmed.lastIndexOf(':')) + 1);
            if (name.endsWith(".git")) {
                name = name.substring(0, name.length() - ".git".length());
            }
            if (!name.isBlank()) {
                return name;
            }
        }
        throw CliException.policy("no repository name to label the baselines with: give --repository, or run "
                + "where " + REPOSITORY_VARIABLE + " is set or --root has a git remote named origin");
    }

    private static String gitOrigin(Path root) {
        try {
            Process git = new ProcessBuilder("git", "-C", root.toString(), "remote", "get-url", "origin")
                    .redirectError(ProcessBuilder.Redirect.DISCARD)
                    .start();
            String printed;
            try (InputStream out = git.getInputStream()) {
                printed = new String(out.readAllBytes(), StandardCharsets.UTF_8);
            }
            if (!git.waitFor(30, TimeUnit.SECONDS)) {
                git.destroyForcibly();
                return null;
            }
            return git.exitValue() == 0 && !printed.isBlank() ? printed : null;
        } catch (IOException noGit) {
            return null;
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            return null;
        }
    }

    /** Each failure on a line of its own, the first {@link #LISTED} of them. */
    static void report(Console console, List<Baselines.Failure> failures) {
        for (Baselines.Failure failure : failures.subList(0, Math.min(LISTED, failures.size()))) {
            console.info("failed: " + failure.item() + ": " + failure.cause().getMessage());
        }
        if (failures.size() > LISTED) {
            console.info("failed: " + (failures.size() - LISTED) + " more");
        }
    }

    static String names(List<Baselines.Failure> failures) {
        return String.join(", ", first(failures.stream().map(Baselines.Failure::item).toList()));
    }

    /** How many failures or files a message names before it says how many more there are. */
    static final int LISTED = 20;

    private static List<String> first(List<String> items) {
        if (items.size() <= LISTED) {
            return items;
        }
        List<String> shown = new ArrayList<>(items.subList(0, LISTED));
        shown.add("and " + (items.size() - LISTED) + " more");
        return shown;
    }
}
