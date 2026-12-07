package eu.wohlben.qits.cli.access.ci;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ArrayNode;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.AccessCli;
import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.daemon.Sleeper;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.report.Git;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import picocli.CommandLine;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.PrintStream;
import java.io.PrintWriter;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Clock;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * {@code qits ci screenshot-record} (ticket qits-3449) on real git checkouts: the key covers every
 * source and the script but no output, restore writes exactly a verified record, and save records
 * only a complete render.
 */
class ScreenshotRecordCommandTest {

    private static final ObjectMapper JSON = new ObjectMapper();
    private static final String RUN = "01a25240-0000-7000-8000-000000000001";
    private static final String TOKEN = "ci-run-token-of-this-run";
    /** The outputs as the kind passes them: only what the render and its push write. */
    private static final List<String> GLOBS = List.of(".baselines/**/__screenshots__/**/*.ref",
            ".baselines/**/testing/browser/freezes/**/*.ref", "**/testing/browser/routes.json",
            "**/testing/browser/renderer.txt");

    private static final String[] OUTPUTS = GLOBS.stream().flatMap(g -> java.util.stream.Stream.of("--output-glob", g))
            .toArray(String[]::new);
    private static final String RUN_RECORD = "node_modules/.cache/@qits/angular/screenshot-references.json";

    @TempDir
    Path work;

    private FakePlatform ci;
    private Path repo;
    private Path script;
    private final Map<String, String> env = new HashMap<>();

    record Result(int exit, String out, String err) {
    }

    @BeforeEach
    void start() throws Exception {
        ci = new FakePlatform();
        env.put("QITS_CI_RUN_ID", RUN);
        env.put("QITS_PUBLISH_TOKEN", TOKEN);
        env.put("QITS_DOMAIN", "example.invalid");
        script = work.resolve("script.sh");
        Files.writeString(script, "npm run test:browser\n");
        repo = work.resolve("repo");
        Files.createDirectories(repo);
        git(repo, "init", "-q", "-b", "main");
        write(repo, ".gitignore", "/node_modules\n/src/**/__screenshots__/\n/src/testing/browser/freezes/\n");
        write(repo, "package-lock.json", "{\"lockfileVersion\":3}\n");
        write(repo, "src/app/chip.ts", "export const chip = 'px-1.5';\n");
        write(repo, ".baselines/README.md", "# .baselines\n");
        write(repo, "src/testing/browser/renderer.txt", "playwright=1.63.0\n");
        write(repo, "src/testing/browser/routes.json", "{}\n");
        render(repo, "chip-light", "light pixels");
        render(repo, "chip-dark", "dark pixels");
        git(repo, "add", "-A");
        git(repo, "commit", "-q", "-m", "first");
    }

    @AfterEach
    void stop() {
        ci.close();
    }

    // --- key ------------------------------------------------------------------------------------------

    @Test
    void theKeyCoversTheSourcesAndTheScriptButNoOutput() throws Exception {
        String first = key(repo).out().strip();
        assertThat(first).matches("[0-9a-f]{64}");

        // outputs only: references, the route ledger and the renderer record
        render(repo, "chip-light", "other pixels");
        write(repo, "src/testing/browser/routes.json", "{\"a\":[]}\n");
        write(repo, "src/testing/browser/renderer.txt", "playwright=1.64.0\n");
        git(repo, "commit", "-q", "-am", "outputs");
        assertThat(key(repo).out().strip()).isEqualTo(first);

        // a lockfile is a source
        write(repo, "package-lock.json", "{\"lockfileVersion\":3,\"x\":1}\n");
        git(repo, "commit", "-q", "-am", "lockfile");
        String afterLock = key(repo).out().strip();
        assertThat(afterLock).isNotEqualTo(first);

        // so is .baselines' README, which is no output
        write(repo, ".baselines/README.md", "# .baselines, changed\n");
        git(repo, "commit", "-q", "-am", "readme");
        String afterReadme = key(repo).out().strip();
        assertThat(afterReadme).isNotEqualTo(afterLock);

        // and the script
        Files.writeString(script, "npm run test:browser -- --other\n");
        assertThat(key(repo).out().strip()).isNotEqualTo(afterReadme);
    }

    /**
     * Only what the kind writes is an output: a reference under .baselines and the two files. Any
     * other file under a screenshot or freeze directory is a source and changes the key; a freeze's
     * reference does not.
     */
    @Test
    void anythingButTheKindsOwnFilesIsASource() throws Exception {
        String before = key(repo).out().strip();
        write(repo, ".baselines/src/testing/browser/freezes/src/app/chip.browser.spec.ts/chip.html.ref",
                "sha256:" + "a".repeat(64) + " 12\n");
        git(repo, "add", ".baselines");
        git(repo, "commit", "-q", "-m", "a freeze's reference");
        assertThat(key(repo).out().strip()).as("a freeze reference is an output").isEqualTo(before);

        String last = before;
        for (String source : List.of("src/app/__screenshots__/evil.ts", "src/app/__screenshots__/run.sh",
                "src/app/__screenshots__/chip.browser.spec.ts/tracked.png", ".baselines/src/app/__screenshots__/run.sh",
                ".baselines/src/app/__screenshots__/chip.browser.spec.ts/chip-light.png",
                "src/testing/browser/freezes/manifest.json", ".baselines/src/testing/browser/freezes/loader.js")) {
            write(repo, source, "echo " + source + "\n");
            git(repo, "add", "-f", source);
            git(repo, "commit", "-q", "-m", source);
            String now = key(repo).out().strip();
            assertThat(now).as(source + " is a source").isNotEqualTo(last);
            last = now;
        }
    }

    @Test
    void anotherCommitsKeyIsReadFromItsTreeAndAChangedSourceHasNone() throws Exception {
        String head = git(repo, "rev-parse", "HEAD").text().strip();
        String headKey = key(repo).out().strip();
        write(repo, "src/app/chip.ts", "export const chip = 'px-2';\n");
        git(repo, "commit", "-q", "-am", "chip");
        assertThat(key(repo, "--rev", head).out().strip()).isEqualTo(headKey);

        write(repo, "src/app/chip.ts", "export const chip = 'px-3';\n");
        Result dirty = key(repo);
        assertThat(dirty.exit()).isEqualTo(3);
        assertThat(dirty.err()).contains("src/app/chip.ts");
    }

    // --- save -----------------------------------------------------------------------------------------

    @Test
    void aCompleteRenderIsRecordedWithItsReferencesAndFiles() throws Exception {
        runRecord(repo, true);
        String key = key(repo).out().strip();
        String put = "/ci/api/runs/" + RUN + "/screenshot-records/" + key;
        ci.answer("PUT", put, 200, """
                {"key":"%s","commitSha":"abc","rendererImage":"r@sha256:1","runId":"%s","references":2,"files":2}
                """.formatted(key, RUN));

        Result result = save(repo);

        assertThat(result.exit()).as(result.out() + result.err()).isZero();
        assertThat(result.out()).startsWith("recorded: 2 references and 2 files for sources ");
        FakePlatform.Request request = ci.requests("PUT", put).getFirst();
        assertThat(request.authorization()).isEqualTo("Bearer " + TOKEN);
        JsonNode body = JSON.readTree(request.body());
        assertThat(body.path("references")).extracting(r -> r.path("path").asText()).containsExactly(
                ".baselines/src/app/__screenshots__/chip.browser.spec.ts/chip-dark.png.ref",
                ".baselines/src/app/__screenshots__/chip.browser.spec.ts/chip-light.png.ref");
        assertThat(body.path("references").get(1).path("sha256").asText())
                .isEqualTo(ScreenshotRecords.sha256("light pixels"));
        assertThat(body.path("references").get(1).path("size").asLong()).isEqualTo(12);
        assertThat(body.path("files")).extracting(f -> f.path("path").asText()).containsExactly(
                "src/testing/browser/renderer.txt", "src/testing/browser/routes.json");
        String[] parts = keyParts(repo);
        assertThat(body.path("sourcesTree").asText()).isEqualTo(parts[0]);
        assertThat(body.path("scriptSha256").asText()).isEqualTo(parts[1]);
        assertThat(ScreenshotRecords.key(parts[0], parts[1])).isEqualTo(key);
    }

    @Test
    void aSkippedTestsReferenceWithoutItsFileIsNotRecorded() throws Exception {
        runRecord(repo, true);
        Files.delete(repo.resolve("src/app/__screenshots__/chip.browser.spec.ts/chip-dark.png"));

        Result result = save(repo);

        assertThat(result.exit()).isEqualTo(3);
        assertThat(result.out()).isEqualTo("not recorded: 1 reference(s) were not rendered by this run: "
                + "src/app/__screenshots__/chip.browser.spec.ts/chip-dark.png is not there\n");
        assertThat(ci.requests).isEmpty();
    }

    @Test
    void aFileThatDiffersFromItsReferenceIsNotRecorded() throws Exception {
        runRecord(repo, true);
        Files.writeString(repo.resolve("src/app/__screenshots__/chip.browser.spec.ts/chip-dark.png"), "stale");

        Result result = save(repo);

        assertThat(result.exit()).isEqualTo(3);
        assertThat(result.out()).contains("chip-dark.png differs from its reference");
        assertThat(ci.requests).isEmpty();
    }

    @Test
    void aRunRecordWithAnIncompleteSpecOrNoneAtAllIsNotRecorded() throws Exception {
        Result none = save(repo);
        assertThat(none.exit()).isEqualTo(3);
        assertThat(none.out()).startsWith("not recorded: the browser run left no readable run record at ");

        runRecord(repo, false);
        Result incomplete = save(repo);
        assertThat(incomplete.exit()).isEqualTo(3);
        assertThat(incomplete.out()).isEqualTo("not recorded: 1 spec(s) did not run completely (a test failed, "
                + "skipped or was filtered): src/app/chip.browser.spec.ts\n");
        assertThat(ci.requests).isEmpty();
    }

    @Test
    void aChangedSourceIsNotRecorded() throws Exception {
        runRecord(repo, true);
        write(repo, "src/app/chip.ts", "export const chip = 'px-9';\n");

        Result result = save(repo);

        assertThat(result.exit()).isEqualTo(3);
        assertThat(result.out()).contains("differ from HEAD: src/app/chip.ts");
        assertThat(ci.requests).isEmpty();
    }

    @Test
    void aRefusedRecordFailsTheCommand() throws Exception {
        runRecord(repo, true);
        String key = key(repo).out().strip();
        ci.answer("PUT", "/ci/api/runs/" + RUN + "/screenshot-records/" + key, 403,
                "{\"message\":\"only a release request's QA run records screenshots\"}");

        Result result = save(repo);

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.out()).startsWith("not recorded: qits-ci refused: ");
    }

    // --- restore --------------------------------------------------------------------------------------

    @Test
    void noRecordMeansRender() throws Exception {
        String key = key(repo).out().strip();
        ci.answer("GET", "/ci/api/runs/" + RUN + "/screenshot-records/" + key, 404,
                "{\"message\":\"no screenshot record for these sources and this renderer\"}");

        Result result = restore(repo);

        assertThat(result.exit()).isEqualTo(3);
        assertThat(result.out()).startsWith("rendering: no screenshot record for sources ");
        assertThat(ci.requests).singleElement()
                .satisfies(r -> assertThat(r.authorization()).isEqualTo("Bearer " + TOKEN));
    }

    @Test
    void disagreeingWritersMeanRender() throws Exception {
        String key = key(repo).out().strip();
        ci.answer("GET", "/ci/api/runs/" + RUN + "/screenshot-records/" + key, 409,
                "{\"message\":\"the screenshot records for this key disagree\"}");

        Result result = restore(repo);

        assertThat(result.exit()).isEqualTo(3);
        assertThat(result.out()).startsWith("rendering: the screenshot record is not usable");
    }

    /**
     * The flow of a release request: QA renders fold F1 and records it; the automation's commit on
     * F1 changes only outputs; QA on that commit restores the record and its outputs are then the
     * committed ones (passes), and a fold whose references are stale shows exactly those as changed.
     */
    @Test
    void aRecordOfTheSameSourcesIsWrittenExactlyAndAStaleFoldShowsItsDifference() throws Exception {
        // F1 renders: the chip changed, so one reference changes, one is new, one is gone
        write(repo, "src/app/chip.ts", "export const chip = 'px-2';\n");
        git(repo, "commit", "-q", "-am", "chip px-2");
        String f1 = git(repo, "rev-parse", "HEAD").text().strip();
        render(repo, "chip-light", "light pixels, wider");
        render(repo, "chip-hover", "hover pixels");
        Files.delete(repo.resolve(".baselines/src/app/__screenshots__/chip.browser.spec.ts/chip-dark.png.ref"));
        write(repo, "src/testing/browser/routes.json", "{\"chip\":[]}\n");
        ScreenshotRecords.Outputs rendered = records(repo).collect();
        String key = key(repo).out().strip();

        // the fold as QA sees it again: back at F1's committed (stale) outputs
        git(repo, "checkout", "-q", "--", ".");
        git(repo, "clean", "-q", "-fd", ".baselines");
        ci.answer("GET", "/ci/api/runs/" + RUN + "/screenshot-records/" + key, 200,
                answer(key, rendered, List.of(f1)).toString());

        Result result = restore(repo);

        assertThat(result.exit()).as(result.out() + result.err()).isZero();
        assertThat(result.out()).startsWith("not rendering: restored the screenshot record of run w-0 at " + f1);
        assertThat(result.out()).endsWith("3 written, 1 deleted, 1 unchanged\n");
        assertThat(git(repo, "status", "--porcelain").text()).isEqualTo("""
                 D .baselines/src/app/__screenshots__/chip.browser.spec.ts/chip-dark.png.ref
                 M .baselines/src/app/__screenshots__/chip.browser.spec.ts/chip-light.png.ref
                 M src/testing/browser/routes.json
                ?? .baselines/src/app/__screenshots__/chip.browser.spec.ts/chip-hover.png.ref
                """);

        // the automation commits that: QA on the new commit restores the same record and is clean
        git(repo, "add", "-A");
        git(repo, "commit", "-q", "-m", "chore: update screenshot baselines");
        Result again = restore(repo);
        assertThat(again.exit()).isZero();
        assertThat(again.out()).endsWith("0 written, 0 deleted, 4 unchanged\n");
        assertThat(git(repo, "status", "--porcelain").text()).isEmpty();
    }

    @Test
    void aWriterWithOtherSourcesIsNotTrusted() throws Exception {
        String planted = git(repo, "rev-parse", "HEAD").text().strip();
        write(repo, "src/app/chip.ts", "export const chip = 'px-2';\n");
        git(repo, "commit", "-q", "-am", "chip px-2");
        String key = key(repo).out().strip();
        ScreenshotRecords.Outputs outputs = records(repo).collect();
        ci.answer("GET", "/ci/api/runs/" + RUN + "/screenshot-records/" + key, 200,
                answer(key, outputs, List.of(planted)).toString());

        Result result = restore(repo);

        assertThat(result.exit()).isEqualTo(3);
        assertThat(result.out()).startsWith("rendering: no writer of the screenshot record could be shown to have "
                + "these sources");
        assertThat(result.out()).contains("run w-0 at " + planted + ": its sources are ");
    }

    @Test
    void aWriterCommitThisCheckoutLacksIsFetchedAndChecked() throws Exception {
        Path other = work.resolve("other");
        git(work, "clone", "-q", repo.toString(), other.toString());
        // the writer: a commit that changed outputs only, on the origin and not in this clone
        render(repo, "chip-light", "rerendered");
        git(repo, "commit", "-q", "-am", "outputs only");
        String writer = git(repo, "rev-parse", "HEAD").text().strip();
        String key = key(other).out().strip();
        ScreenshotRecords.Outputs outputs = records(repo).collect();
        ci.answer("GET", "/ci/api/runs/" + RUN + "/screenshot-records/" + key, 200,
                answer(key, outputs, List.of(writer)).toString());
        git(repo, "config", "uploadpack.allowAnySHA1InWant", "true");
        env.put("QITS_CI_REPOSITORY_URL", repo.toUri().toString());

        Result result = restore(other);

        assertThat(result.exit()).as(result.out() + result.err()).isZero();
        assertThat(result.out()).startsWith("not rendering: restored the screenshot record of run w-0 at " + writer);
        assertThat(git(other, "status", "--porcelain").text()).isEqualTo(
                " M .baselines/src/app/__screenshots__/chip.browser.spec.ts/chip-light.png.ref\n");
    }

    @Test
    void aRecordNamingAPathOutsideTheOutputsWritesNothing() throws Exception {
        String head = git(repo, "rev-parse", "HEAD").text().strip();
        String key = key(repo).out().strip();
        ScreenshotRecords.Outputs outputs = records(repo).collect();
        List<ScreenshotRecords.OutputFile> files = new ArrayList<>(outputs.files());
        files.add(new ScreenshotRecords.OutputFile("src/app/chip.ts", "pwned".getBytes(StandardCharsets.UTF_8)));
        ci.answer("GET", "/ci/api/runs/" + RUN + "/screenshot-records/" + key, 200,
                answer(key, new ScreenshotRecords.Outputs(outputs.references(), files), List.of(head)).toString());

        Result result = restore(repo);

        assertThat(result.exit()).isEqualTo(3);
        assertThat(result.out()).isEqualTo("rendering: the record names src/app/chip.ts, which is not an output of "
                + "this render\n");
        assertThat(git(repo, "status", "--porcelain").text()).isEmpty();
    }

    /**
     * A branch build plants a record: qits-ci holds it under this checkout's key, and the planting
     * run's commit (qits-ci's, not the planter's word) claims these sources but has others. Nothing
     * is written and the script renders.
     */
    @Test
    void aPlantedRecordWhoseWriterHasOtherSourcesMakesNobodySkipTheRender() throws Exception {
        String planter = git(repo, "rev-parse", "HEAD").text().strip();
        write(repo, "src/app/chip.ts", "export const chip = 'px-2';\n");
        git(repo, "commit", "-q", "-am", "chip px-2: needs new screenshots");
        String key = key(repo).out().strip();
        // the planted outputs: the old, now stale, references
        ScreenshotRecords.Outputs stale = records(repo).collect();
        ci.answer("GET", "/ci/api/runs/" + RUN + "/screenshot-records/" + key, 200,
                answer(key, stale, List.of(planter)).toString());

        Result result = restore(repo);

        assertThat(result.exit()).isEqualTo(3);
        assertThat(result.out()).startsWith("rendering: no writer of the screenshot record could be shown");
        assertThat(git(repo, "status", "--porcelain").text()).isEmpty();
    }

    @Test
    void aWriterThatRecordedOtherSourcesIsNotTrusted() throws Exception {
        String head = git(repo, "rev-parse", "HEAD").text().strip();
        String key = key(repo).out().strip();
        String[] parts = keyParts(repo);
        ObjectNode answer = answer(key, records(repo).collect(), List.of(head));
        ((ObjectNode) answer.path("writers").get(0)).put("sourcesTree", "f".repeat(40));
        ci.answer("GET", "/ci/api/runs/" + RUN + "/screenshot-records/" + key, 200, answer.toString());

        Result result = restore(repo);

        assertThat(result.exit()).isEqualTo(3);
        assertThat(result.out()).contains("it recorded other sources (" + "f".repeat(40) + ")");
        assertThat(parts[0]).isNotEqualTo("f".repeat(40));
    }

    @Test
    void aRecordOfOtherSourcesUnderThisKeyIsNotUsed() throws Exception {
        String head = git(repo, "rev-parse", "HEAD").text().strip();
        String key = key(repo).out().strip();
        ObjectNode answer = answer(key, "e".repeat(40), keyParts(repo)[1], records(repo).collect(), List.of(head));
        ci.answer("GET", "/ci/api/runs/" + RUN + "/screenshot-records/" + key, 200, answer.toString());

        Result result = restore(repo);

        assertThat(result.exit()).isEqualTo(3);
        assertThat(result.out()).startsWith("rendering: qits-ci answered a record of other sources");
    }

    @Test
    void aRecordIsRefusedForEveryPathOutsideTheAllowlistAndWritesNothing() throws Exception {
        List<String> references = List.of(
                "src/app/__screenshots__/x.png.ref",                       // outside .baselines
                ".baselines/src/app/__screenshots__/x.png",                 // no .ref
                ".baselines/src/app/chip.ts.ref",                            // no screenshot or freeze
                ".baselines/.git/__screenshots__/x.png.ref",                 // .git segment
                ".baselines/node_modules/__screenshots__/x.png.ref",         // node_modules
                ".baselines/.config/__screenshots__/x.png.ref");             // .config
        List<String> files = List.of(
                "src/testing/browser/other.json",                           // not routes.json or renderer.txt
                ".gitmodules",
                "node_modules/testing/browser/routes.json",
                ".config/testing/browser/routes.json",
                ".git/testing/browser/routes.json");
        String head = git(repo, "rev-parse", "HEAD").text().strip();
        String key = key(repo).out().strip();
        ScreenshotRecords.Outputs good = records(repo).collect();
        for (String bad : references) {
            List<ScreenshotRecords.Reference> refs = new ArrayList<>(good.references());
            refs.add(new ScreenshotRecords.Reference(bad, "a".repeat(64), 1));
            refused(key, new ScreenshotRecords.Outputs(refs, good.files()), head, bad);
        }
        for (String bad : files) {
            List<ScreenshotRecords.OutputFile> list = new ArrayList<>(good.files());
            list.add(new ScreenshotRecords.OutputFile(bad, "x".getBytes(StandardCharsets.UTF_8)));
            refused(key, new ScreenshotRecords.Outputs(good.references(), list), head, bad);
        }
        List<ScreenshotRecords.OutputFile> eleven = new ArrayList<>();
        for (int i = 0; i < 11; i++) {
            eleven.add(new ScreenshotRecords.OutputFile("d" + i + "/testing/browser/routes.json", new byte[1]));
        }
        refused(key, new ScreenshotRecords.Outputs(good.references(), eleven), head, "11 files");
        refused(key, new ScreenshotRecords.Outputs(good.references(), List.of(new ScreenshotRecords.OutputFile(
                "src/testing/browser/routes.json", new byte[ScreenshotRecords.MAX_FILE_BYTES + 1]))), head,
                "larger than");
    }

    @Test
    void aRecordIsRefusedWhenASymbolicLinkWouldLeadItOutOfTheCheckout() throws Exception {
        Path outside = Files.createDirectories(work.resolve("outside"));
        Path dir = repo.resolve(".baselines/src/app/__screenshots__");
        // the checkout's references moved behind a link to a directory outside it
        Path moved = Files.createDirectories(work.resolve("moved"));
        Files.move(dir, moved.resolve("__screenshots__"));
        Files.createSymbolicLink(dir, outside);
        String head = git(repo, "rev-parse", "HEAD").text().strip();
        ScreenshotRecords.Outputs outputs = new ScreenshotRecords.Outputs(List.of(new ScreenshotRecords.Reference(
                ".baselines/src/app/__screenshots__/chip.browser.spec.ts/chip-light.png.ref", "a".repeat(64), 1)),
                List.of());
        String key = ScreenshotRecords.key(records(repo).sourcesTree("HEAD"), ScreenshotRecords.scriptSha256(script));
        ci.answer("GET", "/ci/api/runs/" + RUN + "/screenshot-records/" + key, 200,
                answer(key, records(repo).sourcesTree("HEAD"), ScreenshotRecords.scriptSha256(script), outputs,
                        List.of(head)).toString());

        Result result = restore(repo);

        assertThat(result.out()).contains("goes through a symbolic link");
        assertThat(result.exit()).isEqualTo(3);
        try (var left = Files.list(outside)) {
            assertThat(left).isEmpty();
        }
    }

    private void refused(String key, ScreenshotRecords.Outputs outputs, String head, String named) throws Exception {
        ci.answer("GET", "/ci/api/runs/" + RUN + "/screenshot-records/" + key, 200,
                answer(key, outputs, List.of(head)).toString());
        Result result = restore(repo);
        assertThat(result.exit()).as(named + ": " + result.out()).isEqualTo(3);
        assertThat(result.out()).as(named).startsWith("rendering: ");
        assertThat(git(repo, "status", "--porcelain", "--ignored").text()).as(named)
                .doesNotContain("x.png").doesNotContain("other.json").doesNotContain(".gitmodules")
                .doesNotContain("d0/");
        assertThat(git(repo, "status", "--porcelain").text()).as(named).isEmpty();
    }

    @Test
    void aChangedSourceMeansRenderWithoutAsking() throws Exception {
        write(repo, "src/app/chip.ts", "export const chip = 'px-9';\n");

        Result result = restore(repo);

        assertThat(result.exit()).isEqualTo(3);
        assertThat(result.out()).startsWith("rendering: 1 tracked file(s) outside the outputs differ from HEAD");
        assertThat(ci.requests).isEmpty();
    }

    @Test
    void theGlobsReadAsGitReadsThem() throws Exception {
        assertThat(ScreenshotRecords.globPattern("**/__screenshots__/**").matcher("__screenshots__/a.png").matches())
                .isTrue();
        assertThat(ScreenshotRecords.globPattern("**/__screenshots__/**").matcher(
                ".baselines/src/a/__screenshots__/s.ts/a.png.ref").matches()).isTrue();
        assertThat(ScreenshotRecords.globPattern("**/testing/browser/routes.json").matcher(
                "src/testing/browser/routes.json").matches()).isTrue();
        assertThat(ScreenshotRecords.globPattern("**/testing/browser/routes.json").matcher(
                "src/testing/browser/routes.json.bak").matches()).isFalse();
        assertThat(ScreenshotRecords.globPattern("**/testing/browser/freezes/**").matcher(
                "src/testing/browser/freezes.ts").matches()).isFalse();
        java.util.regex.Pattern refs = ScreenshotRecords.globPattern(".baselines/**/__screenshots__/**/*.ref");
        assertThat(refs.matcher(".baselines/src/a/__screenshots__/s.ts/a.png.ref").matches()).isTrue();
        assertThat(refs.matcher(".baselines/__screenshots__/a.png.ref").matches()).isTrue();
        assertThat(refs.matcher(".baselines/src/a/__screenshots__/s.ts/run.sh").matches()).isFalse();
        assertThat(refs.matcher("src/a/__screenshots__/s.ts/a.png.ref").matches()).isFalse();
        assertThat(ScreenshotRecords.globPattern(".baselines/**/testing/browser/freezes/**/*.ref").matcher(
                ".baselines/src/testing/browser/freezes/src/a/s.ts/x.html.ref").matches()).isTrue();
    }

    // --- fixtures -------------------------------------------------------------------------------------

    /** A rendered screenshot and its reference, as a render followed by `baselines push` leaves them. */
    private static void render(Path root, String name, String pixels) throws Exception {
        String file = "src/app/__screenshots__/chip.browser.spec.ts/" + name + ".png";
        write(root, file, pixels);
        write(root, ".baselines/" + file + ".ref", "sha256:" + ScreenshotRecords.sha256(pixels) + " "
                + pixels.getBytes(StandardCharsets.UTF_8).length + "\n");
    }

    private static void runRecord(Path root, boolean complete) throws Exception {
        write(root, RUN_RECORD, """
                {"version":1,"specs":{"src/app/chip.browser.spec.ts":{"sha256":"x","complete":%s,"references":[]}}}
                """.formatted(complete));
    }

    /** qits-ci's answer: every writer claims the sources tree the key was made from. */
    private ObjectNode answer(String key, ScreenshotRecords.Outputs outputs, List<String> writers) throws Exception {
        String[] parts = keyParts(repo);
        return answer(key, parts[0], parts[1], outputs, writers);
    }

    private static ObjectNode answer(String key, String sources, String scriptSha, ScreenshotRecords.Outputs outputs,
                                     List<String> writers) {
        ObjectNode answer = ScreenshotRecords.body(sources, scriptSha, outputs);
        answer.put("key", key).put("rendererImage", "registry/qits/build-images/ci-slot@sha256:1")
                .put("contentSha256", "c");
        ArrayNode list = answer.putArray("writers");
        for (int i = 0; i < writers.size(); i++) {
            list.addObject().put("runId", "w-" + i).put("commitSha", writers.get(i)).put("sourcesTree", sources)
                    .put("recordedAt", "2026-12-07T21:00:00Z");
        }
        return answer;
    }

    /** The sources tree and script sha256 `key` prints on stderr. */
    private String[] keyParts(Path root) {
        String err = key(root).err();
        return new String[] {err.replaceAll("(?s).*sources (\\S+).*", "$1"), err.replaceAll("(?s).*script (\\S+).*", "$1")};
    }

    private ScreenshotRecords records(Path root) throws Exception {
        return new ScreenshotRecords(new Git(root), root, GLOBS, ".baselines");
    }

    private static void write(Path root, String path, String text) throws Exception {
        Path file = root.resolve(path);
        Files.createDirectories(file.getParent());
        Files.writeString(file, text);
    }

    private static Git.Result git(Path directory, String... arguments) throws Exception {
        String[] all = new String[arguments.length + 4];
        System.arraycopy(new String[] {"-c", "user.name=qits", "-c", "user.email=qits@example.invalid"}, 0, all, 0, 4);
        System.arraycopy(arguments, 0, all, 4, arguments.length);
        Git.Result result = new Git(directory).run(all);
        assertThat(result.ok()).as("git " + String.join(" ", arguments) + ": " + result.err()).isTrue();
        return result;
    }

    private Result key(Path root, String... more) {
        return command(root, "key", more);
    }

    private Result restore(Path root) {
        return command(root, "restore");
    }

    private Result save(Path root) {
        return command(root, "save", "--run-record", RUN_RECORD);
    }

    private Result command(Path root, String name, String... more) {
        List<String> args = new ArrayList<>(List.of("ci", "screenshot-record", name, "--root", root.toString(),
                "--script", script.toString()));
        args.addAll(List.of(OUTPUTS));
        args.addAll(List.of(more));
        return run(args.toArray(String[]::new));
    }

    private Result run(String... args) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        PrintStream outStream = new PrintStream(out, true, StandardCharsets.UTF_8);
        PrintStream errStream = new PrintStream(err, true, StandardCharsets.UTF_8);
        CliContext context = new CliContext(Map.copyOf(env), InputStream.nullInputStream(), outStream, errStream,
                Clock.systemUTC(), Sleeper.real(), name -> null, stop -> { });
        String origin = ci.url();
        CommandLine cli = new CommandLine(new AccessCli(), new CommandLine.IFactory() {
            @Override
            public <K> K create(Class<K> type) throws Exception {
                K made = CommandLine.defaultFactory().create(type);
                if (made instanceof PlatformCommand command) {
                    command.useContext(context);
                }
                if (made instanceof ScreenshotRecordCommand.Base base) {
                    base.ciOrigin = origin;
                }
                return made;
            }
        });
        cli.setOut(new PrintWriter(outStream, true, StandardCharsets.UTF_8));
        cli.setErr(new PrintWriter(errStream, true, StandardCharsets.UTF_8));
        int exit = cli.execute(args);
        return new Result(exit, out.toString(StandardCharsets.UTF_8), err.toString(StandardCharsets.UTF_8));
    }
}
