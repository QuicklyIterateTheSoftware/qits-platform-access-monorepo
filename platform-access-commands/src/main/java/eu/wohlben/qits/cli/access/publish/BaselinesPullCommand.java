package eu.wohlben.qits.cli.access.publish;

import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.LinkOption;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.concurrent.atomic.AtomicInteger;

/**
 * {@code qits artifacts baselines pull} (qits-3013): the files the references name, put in place.
 * A file already holding the referenced bytes is left alone; any other is downloaded beside its
 * place, checked against the reference's sha-256 and size, and only then moved over it, so a
 * failed or wrong download never leaves a half-written baseline behind.
 */
@TuiCommand(interaction = Interaction.LOCAL, effect = Effect.READ)
@CommandLine.Command(name = "pull", mixinStandardHelpOptions = true,
        description = {"Put the test baselines the references under <refs> name in place under --root, from the "
                + "artifacts store.",
                "For every <refs>/<path>.ref (only those whose <path> --include matches, when it is given): a file "
                        + "at <path> with the referenced size and sha-256 is left as it is; otherwise the bytes are "
                        + "downloaded next to it, checked against the reference, and moved into place. One line at "
                        + "the end: N references, D downloaded, S already there."},
        footerHeading = "%nExamples:%n",
        footer = {
                "  qits artifacts baselines pull",
                "  qits artifacts baselines pull --root web --include 'src/testing/browser/freezes/**'",
                "",
                "- It never deletes a file: a baseline that no reference names stays where it is.",
                "- A 502, 503 or 504, or a request that got no answer, is tried again after 1, 2, 4, 8, 15 and "
                        + "30 seconds before it fails the file: a short redeploy of the store does not fail the run.",
                "- A reference that is malformed, that names a blob the store does not hold (404), or whose blob "
                        + "does not match it is reported by name; the others are still pulled, and the command "
                        + "then exits non-zero listing what failed.",
                "- Reads go out with the command's own credential, as every platform command's do: the run's "
                        + "QITS_TOKEN in a CI step, the workspace's token, or the session on a workstation."},
        exitCodeListHeading = "%nExit codes:%n",
        exitCodeList = {
                "0:Every referenced file is in place.",
                "1:Refused, and re-running will not help: invalid arguments, a malformed reference, a blob the "
                        + "store does not hold or that does not match its reference, or a 4xx.",
                "2:Could not ask, or could not be answered: the store unreachable, an I/O failure, a 5xx, or "
                        + "QITS_DOMAIN not set. Retrying may help."})
public class BaselinesPullCommand extends AbstractPublishCommand {

    @CommandLine.Option(names = "--root", paramLabel = "<dir>", defaultValue = ".",
            description = "The directory the baselines' paths are relative to. Default: the current directory.")
    String root;

    @CommandLine.Option(names = "--refs", paramLabel = "<dir>", defaultValue = Baselines.DEFAULT_REFS,
            description = "Where the references are, relative to --root. Default: .baselines.")
    String refs;

    @CommandLine.Option(names = "--include", paramLabel = "<glob>",
            description = "Only the references whose baseline path, relative to --root, this glob matches. "
                    + "Repeat it for more. Default: every reference.")
    List<String> includes = new ArrayList<>();

    @CommandLine.Option(names = "--store-repository", paramLabel = "<name>",
            defaultValue = BaselineStore.DEFAULT_REPOSITORY,
            description = "The artifacts store's repository the bytes are in. Default: ci-baselines.")
    String storeRepository;

    @CommandLine.Option(names = "--verbose", description = "Also print one line per file downloaded.")
    boolean verbose;

    @Override
    protected int run(Env env, Console console) {
        Path rootDir = Path.of(root);
        if (!Files.isDirectory(rootDir)) {
            throw CliException.policy("--root " + root + " is not a directory");
        }
        Path refsDir = rootDir.resolve(refs);
        Baselines.Includes matching = includes.isEmpty() ? null : Baselines.Includes.of(includes);
        Map<String, Path> references = Baselines.references(refsDir);
        List<String> selected = references.keySet().stream()
                .filter(path -> matching == null || matching.matches(path)).toList();
        BaselineStore store = new BaselineStore(httpAsCaller(), store(env), storeRepository);

        AtomicInteger downloaded = new AtomicInteger();
        AtomicInteger there = new AtomicInteger();
        // Each failure is named by its reference, the file a person opens to see what it says.
        Map<String, String> byName = new java.util.LinkedHashMap<>();
        selected.forEach(relative -> byName.put(refs + "/" + relative + Baselines.SUFFIX, relative));
        List<Baselines.Failure> failures = Baselines.inParallel(List.copyOf(byName.keySet()), name -> {
            String relative = byName.get(name);
            Baselines.Reference wanted = Baselines.Reference.parse(read(references.get(relative)), name);
            Path target = Baselines.under(rootDir, relative, name);
            if (holds(target, wanted)) {
                there.incrementAndGet();
                return;
            }
            fetch(store, wanted, target, name);
            downloaded.incrementAndGet();
            if (verbose) {
                console.info("downloaded " + relative + " (" + wanted.size() + " bytes)");
            }
        });

        console.answer(selected.size() + " references, " + downloaded.get() + " downloaded, " + there.get()
                + " already there");
        if (!failures.isEmpty()) {
            BaselinesPushCommand.report(console, failures);
            throw new CliException(Baselines.exitCode(failures), failures.size() + " of " + selected.size()
                    + " references were not pulled: " + BaselinesPushCommand.names(failures));
        }
        return ExitCode.OK;
    }

    /** Whether {@code target} is a regular file holding exactly the referenced bytes; size first, it is free. */
    private static boolean holds(Path target, Baselines.Reference wanted) {
        try {
            return Files.isRegularFile(target, LinkOption.NOFOLLOW_LINKS)
                    && Files.size(target) == wanted.size()
                    && Baselines.Reference.of(target).equals(wanted);
        } catch (IOException e) {
            throw CliException.transport("cannot read " + target + ": " + e.getMessage(), e);
        }
    }

    /** Download beside {@code target}, check, and move over it; the temp file never outlives the attempt. */
    private static void fetch(BaselineStore store, Baselines.Reference wanted, Path target, String name) {
        Path temp;
        try {
            Files.createDirectories(target.getParent());
            temp = Files.createTempFile(target.getParent(), "." + target.getFileName(), ".download");
        } catch (IOException e) {
            throw CliException.transport("cannot write beside " + target + ": " + e.getMessage(), e);
        }
        try {
            if (!store.download(wanted.sha256(), temp)) {
                throw CliException.policy("the store holds no blob " + wanted.sha256() + " (404)");
            }
            Baselines.Reference got = Baselines.Reference.of(temp);
            if (!got.equals(wanted)) {
                throw CliException.policy("the store's blob is " + got.sha256() + ", " + got.size()
                        + " bytes, not what " + name + " names (" + wanted.sha256() + ", " + wanted.size() + " bytes)");
            }
            Baselines.move(temp, target);
        } catch (IOException e) {
            throw CliException.transport("cannot put " + target + " in place: " + e.getMessage(), e);
        } finally {
            try {
                Files.deleteIfExists(temp);
            } catch (IOException ignored) {
                // A temp file that cannot be removed is litter, not a failure of the pull.
            }
        }
    }

    private static String read(Path reference) {
        try {
            return Files.readString(reference, StandardCharsets.UTF_8);
        } catch (java.nio.charset.MalformedInputException notText) {
            return "";
        } catch (IOException e) {
            throw CliException.transport("cannot read " + reference + ": " + e.getMessage(), e);
        }
    }
}
