package eu.wohlben.qits.cli.access.ci;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.publish.PublishCredential;
import eu.wohlben.qits.cli.access.publish.Store;
import eu.wohlben.qits.cli.access.report.Git;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.IOException;
import java.io.PrintStream;
import java.nio.file.Files;
import java.nio.file.InvalidPathException;
import java.nio.file.Path;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;

/**
 * {@code qits ci screenshot-record key | restore | save} (ticket qits-3449): a screenshot render runs
 * once per change of sources. The screenshot-baselines kind's script runs {@code restore} before it
 * renders and {@code save} after a complete render; {@code key} is for a person.
 */
@TuiCommand(interaction = Interaction.CI_ONLY)
@CommandLine.Command(name = "screenshot-record", mixinStandardHelpOptions = true,
        subcommands = {ScreenshotRecordCommand.KeyCommand.class, ScreenshotRecordCommand.RestoreCommand.class,
                ScreenshotRecordCommand.SaveCommand.class},
        description = {"A screenshot render's outputs, recorded in qits-ci per sources and renderer image, so the "
                        + "same sources are rendered once. Run by the screenshot-baselines script in CI.",
                "key prints the key of the checkout. restore writes a recorded render's outputs into the "
                        + "checkout instead of rendering. save records what a complete render produced."},
        footerHeading = "%nNotes:%n",
        footer = {"- The outputs are the files matching --output-glob (git's :(glob) rules), tracked or untracked and "
                + "not ignored: blob-store references (<refs>/<path>.ref) and plain files such as routes.json. "
                + "Name only what the render writes: any other file, even under a screenshot directory, is a "
                + "source and belongs in the key.",
                "- The key is sha256 of `" + ScreenshotRecords.FORMAT + "`, the git tree id of HEAD without the "
                        + "outputs, and the sha256 of --script. qits-ci adds the renderer image itself: a "
                        + "record is found only by a run on the same ci-slot image digest.",
                "- qits-ci records only a release request's screenshot-baselines automation, and serves a record "
                        + "only to runs of the same release request, when the git host shows that the writer's commit and "
                        + "this run's commit differ in output paths only.",
                "- restore uses a record only when qits-ci holds it for the same key, sources tree and script, "
                        + "and a commit that wrote it (qits-ci's record of the writing run, not the writer's word) has "
                        + "that sources tree in this checkout (fetched from QITS_CI_REPOSITORY_URL when missing).",
                "- A record writes only references of screenshots and freezes under --refs and the files "
                        + "testing/browser/routes.json and renderer.txt; never a path through a symbolic link, "
                        + "under .git*, node_modules or .config. At most 200000 references, 10 files of 4 MiB.",
                "- restore and save take the run from QITS_CI_RUN_ID, the address from QITS_DOMAIN and the "
                        + "bearer from QITS_PUBLISH_TOKEN_COMMAND or QITS_PUBLISH_TOKEN. qits-ci takes only the "
                        + "run's own ci-run token, while the run is running."})
public class ScreenshotRecordCommand implements Runnable {

    static final String RUN_ID = "QITS_CI_RUN_ID";
    static final String REPOSITORY_URL = "QITS_CI_REPOSITORY_URL";

    /** No usable record (restore), or nothing recorded (save): the script renders, or goes on. */
    static final int NONE = 3;

    /** restore wrote part of a record and failed: the checkout is neither the fold nor the record. */
    static final int PARTIAL = 4;

    @CommandLine.ParentCommand
    CiCommand parent;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command: key, restore or save.");
    }

    /** What the three commands share: the checkout, its outputs and the kind script. */
    abstract static class Base extends PlatformCommand {

        @CommandLine.ParentCommand
        ScreenshotRecordCommand group;

        @CommandLine.Option(names = "--output-glob", required = true, paramLabel = "<glob>",
                description = "A glob of files the render writes, relative to --root, as git's :(glob) reads it. "
                        + "Once per glob.")
        List<String> outputs = new ArrayList<>();

        @CommandLine.Option(names = "--script", required = true, paramLabel = "<file>",
                description = "The script that renders: its bytes are part of the key.")
        Path script;

        @CommandLine.Option(names = "--refs", paramLabel = "<dir>",
                description = "Where the blob-store references are, relative to --root. Default: .baselines.")
        String refs = ".baselines";

        @CommandLine.Option(names = "--root", paramLabel = "<dir>",
                description = "The checkout. Default: the working directory.")
        String root;

        /** qits-ci's origin when the suite says so; null composes it from QITS_DOMAIN. */
        String ciOrigin;

        Path tree() throws CliFailure {
            Path tree;
            try {
                tree = root == null || root.isBlank() ? Path.of("") : Path.of(root.strip());
            } catch (InvalidPathException notAPath) {
                throw new CliFailure("--root '" + root + "' is not a path.", CliFailure.USAGE);
            }
            tree = tree.toAbsolutePath().normalize();
            if (!Files.isDirectory(tree)) {
                throw new CliFailure("--root " + tree + " is not a directory.", CliFailure.USAGE);
            }
            return tree;
        }

        ScreenshotRecords records(Path tree) throws CliFailure {
            try {
                return new ScreenshotRecords(new Git(tree, "git", Duration.ofSeconds(120)), tree, outputs, refs);
            } catch (ScreenshotRecords.Refused refused) {
                throw new CliFailure(refused.getMessage() + ".", CliFailure.USAGE);
            }
        }

        String scriptSha256() throws CliFailure {
            try {
                return ScreenshotRecords.scriptSha256(script);
            } catch (ScreenshotRecords.Refused refused) {
                throw new CliFailure(refused.getMessage() + ".", CliFailure.USAGE);
            }
        }

        void refuseAddressing() throws CliFailure {
            List<String> refused = new ArrayList<>(group.parent.addressingOptionsGiven());
            if (group.parent.output() != null) {
                refused.add("--output");
            }
            if (!refused.isEmpty()) {
                throw new CliFailure(String.join(", ", refused) + (refused.size() == 1 ? " does" : " do")
                        + " not apply here: the run comes from QITS_CI_RUN_ID and the address from QITS_DOMAIN.",
                        CliFailure.USAGE);
            }
        }

        String runId(Map<String, String> env) throws CliFailure {
            String run = env.get(RUN_ID);
            if (run == null || run.isBlank()) {
                throw new CliFailure("Not in a CI step: " + RUN_ID + " is not set. qits-ci sets it in every step.",
                        CliFailure.USAGE);
            }
            return run.strip();
        }

        CiApi ci(CliContext context) throws CliFailure {
            String origin = ciOrigin != null ? ciOrigin : Store.publicOrigin("ci", context.env());
            return new CiApi(new PlatformClient(PublishCredential.forCiStep(context.env(), context.err())), origin);
        }
    }

    @TuiCommand(interaction = Interaction.CI_ONLY)
    @CommandLine.Command(name = "key", mixinStandardHelpOptions = true,
            description = "Print the key of the checkout's sources and the kind script, then the sources tree "
                    + "and the script's sha256 on stderr.",
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits ci screenshot-record key --script /tmp/qits-check-screenshot-baselines.sh \\",
                    "      --output-glob '.baselines/**/__screenshots__/**/*.ref' "
                            + "--output-glob '**/testing/browser/routes.json'"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:Printed.", "1:git failed.", "2:Used wrongly.",
                    "3:Tracked files outside the outputs differ from HEAD, so the checkout has no key."})
    public static class KeyCommand extends Base {

        @CommandLine.Option(names = "--rev", paramLabel = "<commit>",
                description = "Another commit's key; the worktree is then not looked at. Default: HEAD.")
        String rev;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            Path tree = tree();
            ScreenshotRecords records = records(tree);
            String scriptSha = scriptSha256();
            try {
                if (rev == null) {
                    List<String> changed = records.changedSources();
                    if (!changed.isEmpty()) {
                        context.err().println("no key: " + changed.size() + " tracked file(s) outside the outputs "
                                + "differ from HEAD: " + ScreenshotRecords.some(changed, 5));
                        return NONE;
                    }
                }
                String sources = records.sourcesTree(rev == null ? "HEAD" : rev);
                context.out().println(ScreenshotRecords.key(sources, scriptSha));
                context.err().println("sources " + sources);
                context.err().println("script " + scriptSha);
                return 0;
            } catch (Git.Failure failed) {
                throw new CliFailure(failed.getMessage(), CliFailure.FAILED);
            }
        }
    }

    @TuiCommand(interaction = Interaction.CI_ONLY)
    @CommandLine.Command(name = "restore", mixinStandardHelpOptions = true,
            description = {"Write the outputs of a recorded render of these sources into the checkout, instead of "
                    + "rendering. The outputs are then exactly the record's: other output files are deleted.",
                    "One line on stdout says which path the script takes: `not rendering: ...` (exit 0) or "
                            + "`rendering: ...` and why (exit 3)."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits ci screenshot-record restore --script \"$0\" \\",
                    "      --output-glob '.baselines/**/__screenshots__/**/*.ref' \\",
                    "      --output-glob '.baselines/**/testing/browser/freezes/**/*.ref' \\",
                    "      --output-glob '**/testing/browser/routes.json' \\",
                    "      --output-glob '**/testing/browser/renderer.txt'"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:Restored: render nothing.",
                    "2:Used wrongly, or not in a CI step.",
                    "3:No usable record (none, its writers disagree, none could be verified, qits-ci could not "
                            + "be asked, or tracked sources differ from HEAD): render. Nothing was written.",
                    "4:The record was written in part and then failed: the checkout is not usable."})
    public static class RestoreCommand extends Base {

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            refuseAddressing();
            PrintStream out = context.out();
            String runId = runId(context.env());
            Path tree = tree();
            ScreenshotRecords records = records(tree);
            String scriptSha = scriptSha256();
            CiApi ci = ci(context);
            String sources;
            String head;
            try {
                List<String> changed = records.changedSources();
                if (!changed.isEmpty()) {
                    out.println("rendering: " + changed.size() + " tracked file(s) outside the outputs differ from "
                            + "HEAD, so the checkout has no key: " + ScreenshotRecords.some(changed, 5));
                    return NONE;
                }
                head = records.commit("HEAD");
                sources = records.sourcesTree("HEAD");
            } catch (Git.Failure failed) {
                out.println("rendering: the key could not be computed: " + failed.getMessage());
                return NONE;
            }
            String key = ScreenshotRecords.key(sources, scriptSha);
            JsonNode record;
            try {
                record = ci.screenshotRecord(runId, key);
            } catch (CliFailure failed) {
                String why = failed.status() == 404 ? "no screenshot record for sources " + sources
                        + " on this renderer" : failed.status() == 409 ? "the screenshot record is not usable"
                        : "the screenshot record could not be read";
                out.println("rendering: " + why + " (key " + key + "; qits-ci: " + oneLine(failed.getMessage()) + ")");
                return NONE;
            }
            if (!key.equals(record.path("key").asText()) || !sources.equals(record.path("sourcesTree").asText())
                    || !scriptSha.equals(record.path("scriptSha256").asText())) {
                out.println("rendering: qits-ci answered a record of other sources or another script (key "
                        + record.path("key").asText() + ", sources " + record.path("sourcesTree").asText()
                        + "; asked key " + key + ", sources " + sources + ")");
                return NONE;
            }
            String verified = null;
            List<String> unverified = new ArrayList<>();
            for (JsonNode writer : record.path("writers")) {
                String commit = writer.path("commitSha").asText();
                String writerRun = writer.path("runId").asText();
                if (!sources.equals(writer.path("sourcesTree").asText())) {
                    unverified.add("run " + writerRun + " at " + commit + ": it recorded other sources ("
                            + writer.path("sourcesTree").asText() + ")");
                    continue;
                }
                try {
                    String reason = verify(records, context.env(), head, sources, commit);
                    if (reason == null) {
                        verified = "run " + writerRun + " at " + commit;
                        break;
                    }
                    unverified.add("run " + writerRun + " at " + commit + ": " + reason);
                } catch (Git.Failure failed) {
                    unverified.add("run " + writerRun + " at " + commit + ": " + failed.getMessage());
                }
            }
            if (verified == null) {
                out.println("rendering: no writer of the screenshot record could be shown to have these sources ("
                        + sources + "): " + (unverified.isEmpty() ? "it names none" : ScreenshotRecords.some(
                        unverified, 3)));
                return NONE;
            }
            ScreenshotRecords.Outputs outputs;
            try {
                outputs = ScreenshotRecords.outputs(record);
            } catch (ScreenshotRecords.Refused refused) {
                out.println("rendering: " + refused.getMessage());
                return NONE;
            }
            ScreenshotRecords.Applied applied;
            try {
                applied = records.apply(outputs);
            } catch (ScreenshotRecords.Refused refused) {
                out.println("rendering: " + refused.getMessage());
                return NONE;
            } catch (IOException | Git.Failure failed) {
                context.err().println("the screenshot record was written in part: " + failed.getMessage());
                return PARTIAL;
            }
            out.println("not rendering: restored the screenshot record of " + verified + " (sources " + sources
                    + ", renderer " + record.path("rendererImage").asText() + "): "
                    + outputs.references().size() + " references and " + outputs.files().size() + " files; "
                    + applied.written() + " written, " + applied.deleted() + " deleted, " + applied.unchanged()
                    + " unchanged");
            return 0;
        }

        /**
         * Null when {@code commit} has the sources tree {@code sources}; else why not. A commit this
         * checkout lacks is fetched from the repository the step cloned.
         */
        private static String verify(ScreenshotRecords records, Map<String, String> env, String head, String sources,
                                     String commit) throws Git.Failure, InterruptedException {
            if (commit.equals(head)) {
                return null;
            }
            if (records.commit(commit) == null) {
                String url = env.get(REPOSITORY_URL);
                if (url == null || url.isBlank() || !records.fetch(url.strip(), commit)
                        || records.commit(commit) == null) {
                    return "the commit could not be fetched";
                }
            }
            String theirs = records.sourcesTree(commit);
            return sources.equals(theirs) ? null : "its sources are " + theirs;
        }
    }

    @TuiCommand(interaction = Interaction.CI_ONLY)
    @CommandLine.Command(name = "save", mixinStandardHelpOptions = true,
            description = {"Record what this render produced, after it passed. Refuses a render that was not "
                    + "complete: a reference without its rendered file (a test that skipped itself), a spec the "
                    + "run record does not mark complete, or tracked sources that differ from HEAD.",
                    "One line on stdout: `recorded: ...` (exit 0) or `not recorded: ...` and why (exit 3)."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits ci screenshot-record save --script \"$0\" "
                    + "--output-glob '.baselines/**/__screenshots__/**/*.ref' \\",
                    "      --run-record node_modules/.cache/@qits/angular/screenshot-references.json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:Recorded.",
                    "1:qits-ci refused the record or could not be reached.",
                    "2:Used wrongly, or not in a CI step.",
                    "3:Not recorded: the render was not complete, or tracked sources differ from HEAD."})
    public static class SaveCommand extends Base {

        @CommandLine.Option(names = "--run-record", required = true, paramLabel = "<file>",
                description = "@qits/angular's record of the browser run, written by this run: every spec in it "
                        + "must be complete (every test ran and passed).")
        Path runRecord;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            refuseAddressing();
            PrintStream out = context.out();
            String runId = runId(context.env());
            Path tree = tree();
            ScreenshotRecords records = records(tree);
            String scriptSha = scriptSha256();
            CiApi ci = ci(context);
            String incomplete = incomplete(tree.resolve(runRecord));
            if (incomplete != null) {
                out.println("not recorded: " + incomplete);
                return NONE;
            }
            String sources;
            ScreenshotRecords.Outputs outputs;
            try {
                List<String> changed = records.changedSources();
                if (!changed.isEmpty()) {
                    out.println("not recorded: " + changed.size() + " tracked file(s) outside the outputs differ "
                            + "from HEAD: " + ScreenshotRecords.some(changed, 5));
                    return NONE;
                }
                sources = records.sourcesTree("HEAD");
                outputs = records.collect();
            } catch (Git.Failure | ScreenshotRecords.Refused failed) {
                out.println("not recorded: " + failed.getMessage());
                return NONE;
            }
            if (outputs.references().isEmpty()) {
                out.println("not recorded: the render left no reference under " + refs + "/");
                return NONE;
            }
            List<String> unrendered = records.unrendered(outputs);
            if (!unrendered.isEmpty()) {
                out.println("not recorded: " + unrendered.size() + " reference(s) were not rendered by this run: "
                        + ScreenshotRecords.some(unrendered, 5));
                return NONE;
            }
            String key = ScreenshotRecords.key(sources, scriptSha);
            JsonNode answer;
            try {
                answer = ci.putScreenshotRecord(runId, key, ScreenshotRecords.body(sources, scriptSha, outputs));
            } catch (CliFailure failed) {
                out.println("not recorded: qits-ci refused: " + oneLine(failed.getMessage()));
                return CliFailure.FAILED;
            }
            out.println("recorded: " + outputs.references().size() + " references and " + outputs.files().size()
                    + " files for sources " + sources + " (key " + key + ", commit "
                    + answer.path("commitSha").asText() + ", renderer " + answer.path("rendererImage").asText()
                    + ")");
            return 0;
        }

        /** Null when the run record marks every spec complete; else what is missing. */
        static String incomplete(Path file) {
            JsonNode record;
            try {
                record = new ObjectMapper().readTree(file.toFile());
            } catch (IOException e) {
                return "the browser run left no readable run record at " + file + " (" + oneLine(e.getMessage())
                        + "), so it cannot be shown complete";
            }
            JsonNode specs = record == null ? null : record.path("specs");
            if (specs == null || !specs.isObject() || specs.isEmpty()) {
                return "the run record " + file + " names no spec";
            }
            List<String> open = new ArrayList<>();
            specs.fields().forEachRemaining(spec -> {
                if (!spec.getValue().path("complete").asBoolean(false)) {
                    open.add(spec.getKey());
                }
            });
            return open.isEmpty() ? null : open.size() + " spec(s) did not run completely (a test failed, skipped "
                    + "or was filtered): " + ScreenshotRecords.some(open, 5);
        }
    }

    static String oneLine(String text) {
        return text == null ? "" : text.replaceAll("\\s+", " ").strip();
    }
}
