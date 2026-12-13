package eu.wohlben.qits.cli.access.publish;

import static org.assertj.core.api.Assertions.assertThat;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.FileTime;
import java.security.MessageDigest;
import java.time.Duration;
import java.util.HexFormat;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicInteger;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

/**
 * {@code qits artifacts baselines push} and {@code pull} (qits-3013) against a blob store that
 * remembers what it was given: HEAD answers whether a blob is held, POST stores the body and
 * answers its content id, GET serves it.
 */
class BaselinesTest {

  private static final String BLOBS = "/artifacts/api/repositories/ci-baselines/blobs";
  private static final String SCREENSHOTS = "**/__screenshots__/**";
  private static final String FREEZES = "src/testing/browser/freezes/**";

  @TempDir Path root;

  private StubStore store;
  private final Map<String, String> blobs = new ConcurrentHashMap<>();
  private Harness cli;
  private final List<Duration> retryDelays = BaselineStore.retryDelays;

  @BeforeEach
  void setUp() {
    // The store's waits between tries, as many but none long (qits-3360).
    BaselineStore.retryDelays = retryDelays.stream().map(d -> Duration.ofMillis(1)).toList();
    store = new StubStore();
    store.answer("HEAD", BLOBS + "/*", request ->
        StubStore.Reply.of(blobs.containsKey(idOf(request.path())) ? 200 : 404, ""));
    store.answer("GET", BLOBS + "/*", request -> {
      String bytes = blobs.get(idOf(request.path()));
      return bytes == null ? StubStore.Reply.of(404, "no such blob") : StubStore.Reply.of(200, bytes);
    });
    store.answer("POST", BLOBS, request -> {
      String id = hex(request.body());
      boolean existing = blobs.putIfAbsent(id, request.bodyText()) != null;
      return StubStore.Reply.of(201, "{\"id\":\"" + id + "\",\"existing\":" + existing + "}");
    });
    cli = new Harness().store(store)
        .with("QITS_PUBLISH_TOKEN", "ci-run-token")
        .with("QITS_TOKEN", "workspace-token")
        .with("QITS_CI_REPO_NAME", "qits-landing-app");
  }

  @AfterEach
  void tearDown() {
    BaselineStore.retryDelays = retryDelays;
    store.close();
  }

  // --- push ------------------------------------------------------------------------------------

  @Test
  void pushUploadsWhatTheStoreLacksAndWritesTheReferencesInAMirroredTree() throws Exception {
    write("src/app/__screenshots__/home.png", "png-bytes");
    write("src/testing/browser/freezes/home/index.html", "<html></html>");
    write("src/testing/browser/freezes/manifest.json", "{}");
    write("src/app/home.ts", "not a baseline");
    blobs.put(hex("{}".getBytes(StandardCharsets.UTF_8)), "{}");

    Harness.Run run = push();

    assertThat(run.code()).as(run.err()).isEqualTo(ExitCode.OK);
    assertThat(run.out().strip())
        .isEqualTo("3 files, 0 unchanged, 2 uploaded, 1 already stored, 3 references written, "
            + "0 references deleted");
    assertThat(Files.readString(root.resolve(".baselines/src/app/__screenshots__/home.png.ref")))
        .isEqualTo("sha256:" + hex("png-bytes".getBytes(StandardCharsets.UTF_8)) + " 9\n");
    assertThat(root.resolve(".baselines/src/testing/browser/freezes/manifest.json.ref")).exists();
    assertThat(root.resolve(".baselines/src/app/home.ts.ref")).doesNotExist();
    assertThat(root.resolve("src/app/__screenshots__/home.png.ref")).doesNotExist();

    StubStore.Request upload = store.requests().stream()
        .filter(r -> r.method().equals("POST") && r.bodyText().equals("png-bytes")).findFirst().orElseThrow();
    assertThat(upload.header("Content-Type")).isEqualTo("image/png");
    assertThat(upload.header("X-Artifacts-Meta-git.repository.name")).isEqualTo("qits-landing-app");
    assertThat(upload.header("X-Artifacts-Meta-qits.path")).isEqualTo("src/app/__screenshots__/home.png");
    assertThat(upload.header("Authorization")).isEqualTo("Bearer ci-run-token");
    assertThat(store.requests().stream().filter(r -> r.method().equals("POST") && r.bodyText().equals("{}")))
        .as("a blob the store holds is not sent again").isEmpty();
  }

  @Test
  void aSecondPushRightAfterChangesNothingAndSendsNoRequest() throws Exception {
    write("src/app/__screenshots__/home.png", "png-bytes");
    write("src/testing/browser/freezes/fonts/a.woff2", "font");
    assertThat(push().code()).isEqualTo(ExitCode.OK);
    Path reference = root.resolve(".baselines/src/app/__screenshots__/home.png.ref");
    FileTime before = FileTime.fromMillis(1_000_000_000L);
    Files.setLastModifiedTime(reference, before);
    int requests = store.requests().size();

    Harness.Run again = push();

    assertThat(again.code()).isEqualTo(ExitCode.OK);
    assertThat(again.out().strip())
        .isEqualTo("2 files, 2 unchanged, 0 uploaded, 0 already stored, 0 references written, "
            + "0 references deleted");
    assertThat(store.requests()).as("a reference already naming the bytes is the proof (qits-3360)")
        .hasSize(requests);
    assertThat(Files.getLastModifiedTime(reference)).isEqualTo(before);
  }

  @Test
  void pushAsksTheStoreOnlyForTheFilesWhoseReferenceNamesOtherBytes() throws Exception {
    write("src/app/__screenshots__/same.png", "same");
    write("src/app/__screenshots__/changed.png", "old");
    assertThat(push().code()).isEqualTo(ExitCode.OK);
    write("src/app/__screenshots__/changed.png", "new");
    write("src/app/__screenshots__/added.png", "added");
    // Not a reference at all: the store is asked, as for a new file.
    write(".baselines/src/app/__screenshots__/garbled.png.ref", "not a reference\n");
    write("src/app/__screenshots__/garbled.png", "garbled");
    int requests = store.requests().size();

    Harness.Run run = push();

    assertThat(run.code()).as(run.err()).isEqualTo(ExitCode.OK);
    assertThat(run.out().strip())
        .isEqualTo("4 files, 1 unchanged, 3 uploaded, 0 already stored, 3 references written, "
            + "0 references deleted");
    assertThat(store.requests().subList(requests, store.requests().size()))
        .noneMatch(r -> r.path().endsWith(hex("same".getBytes(StandardCharsets.UTF_8))))
        .noneMatch(r -> r.method().equals("POST") && r.bodyText().equals("same"));
    assertThat(Files.readString(root.resolve(".baselines/src/app/__screenshots__/changed.png.ref")))
        .startsWith("sha256:" + hex("new".getBytes(StandardCharsets.UTF_8)));
    assertThat(Files.readString(root.resolve(".baselines/src/app/__screenshots__/garbled.png.ref")))
        .startsWith("sha256:" + hex("garbled".getBytes(StandardCharsets.UTF_8)));
  }

  @Test
  void pushWaitsOutAStoreThatIsBrieflyAway() throws Exception {
    write("src/app/__screenshots__/home.png", "png-bytes");
    AtomicInteger heads = new AtomicInteger();
    store.answer("HEAD", BLOBS + "/*", request -> heads.incrementAndGet() <= 2
        ? StubStore.Reply.of(503, "the identity provider could not be reached")
        : StubStore.Reply.of(blobs.containsKey(idOf(request.path())) ? 200 : 404, ""));

    Harness.Run run = push();

    assertThat(run.code()).as(run.err()).isEqualTo(ExitCode.OK);
    assertThat(heads.get()).isEqualTo(3);
    assertThat(root.resolve(".baselines/src/app/__screenshots__/home.png.ref")).exists();
  }

  @Test
  void aRefusalIsNotTriedAgain() throws Exception {
    write("src/app/__screenshots__/home.png", "png-bytes");
    AtomicInteger heads = new AtomicInteger();
    store.answer("HEAD", BLOBS + "/*", request -> {
      heads.incrementAndGet();
      return StubStore.Reply.of(403, "forbidden");
    });

    assertThat(push().code()).isEqualTo(ExitCode.POLICY);
    assertThat(heads.get()).isEqualTo(1);
  }

  @Test
  void pushDeletesTheReferencesWhoseFilesAreGoneAndTheDirectoriesThatLeavesEmpty() throws Exception {
    write("src/app/__screenshots__/home.png", "png-bytes");
    write("src/old/__screenshots__/gone.png", "old");
    assertThat(push().code()).isEqualTo(ExitCode.OK);
    Files.delete(root.resolve("src/old/__screenshots__/gone.png"));
    // A reference no include matches is not this run's to delete.
    write(".baselines/docs/other.png.ref", "sha256:" + "a".repeat(64) + " 1\n");

    Harness.Run run = push();

    assertThat(run.out().strip())
        .isEqualTo("1 files, 1 unchanged, 0 uploaded, 0 already stored, 0 references written, "
            + "1 references deleted");
    assertThat(root.resolve(".baselines/src/old")).doesNotExist();
    assertThat(root.resolve(".baselines/src/app/__screenshots__/home.png.ref")).exists();
    assertThat(root.resolve(".baselines/docs/other.png.ref")).exists();
  }

  @Test
  void keepMissingKeepsTheReferenceOfAFileTheRunDidNotRenderAndSendsNoRequest() throws Exception {
    write("src/app/__screenshots__/home.png", "png-bytes");
    write("src/app/__screenshots__/skipped.png", "skipped");
    write("src/testing/browser/freezes/home.html", "<html></html>");
    write("src/testing/browser/freezes/gone.html", "<html>gone</html>");
    assertThat(push().code()).isEqualTo(ExitCode.OK);
    // A checkout: references only. The run renders all but the skipped test's screenshot and the
    // freeze that no test writes any more.
    Files.delete(root.resolve("src/app/__screenshots__/skipped.png"));
    Files.delete(root.resolve("src/testing/browser/freezes/gone.html"));
    int requests = store.requests().size();

    Harness.Run run = cli.baselines("push", "--root", root.toString(), "--include", SCREENSHOTS,
        "--include", FREEZES, "--keep-missing", SCREENSHOTS);

    assertThat(run.code()).as(run.err()).isEqualTo(ExitCode.OK);
    assertThat(run.out().strip())
        .isEqualTo("2 files, 2 unchanged, 0 uploaded, 0 already stored, 0 references written, "
            + "1 references deleted");
    assertThat(root.resolve(".baselines/src/app/__screenshots__/skipped.png.ref")).exists();
    assertThat(root.resolve(".baselines/src/testing/browser/freezes/gone.html.ref")).doesNotExist();
    assertThat(store.requests()).as("an unchanged run asks the store nothing (qits-3418)").hasSize(requests);
  }

  @Test
  void pushUploadsGifBaselinesWithImageGifMediaType() throws Exception {
    write("tapes/recordings/work-cli.gif", "GIF89a-recording");

    Harness.Run run = cli.baselines("push", "--root", root.toString(), "--include", "tapes/recordings/**");

    assertThat(run.code()).as(run.err()).isEqualTo(ExitCode.OK);
    assertThat(Files.readString(root.resolve(".baselines/tapes/recordings/work-cli.gif.ref")))
        .isEqualTo("sha256:" + hex("GIF89a-recording".getBytes(StandardCharsets.UTF_8)) + " 16\n");
    StubStore.Request upload = store.requests().stream()
        .filter(r -> r.method().equals("POST")).findFirst().orElseThrow();
    assertThat(upload.header("Content-Type")).isEqualTo("image/gif");
    assertThat(upload.header("X-Artifacts-Meta-qits.path")).isEqualTo("tapes/recordings/work-cli.gif");
  }

  @Test
  void anExtensionTheStoreDoesNotTakeIsRefusedBeforeAnythingIsUploaded() throws Exception {
    write("src/app/__screenshots__/home.png", "png-bytes");
    write("src/app/__screenshots__/notes.txt", "text");

    Harness.Run run = push();

    assertThat(run.code()).isEqualTo(ExitCode.POLICY);
    assertThat(run.err()).contains("src/app/__screenshots__/notes.txt").contains(".png");
    assertThat(store.requests()).isEmpty();
    assertThat(root.resolve(".baselines")).doesNotExist();
  }

  @Test
  void aFailedUploadFailsTheCommandNamesTheFileAndWritesNoReference() throws Exception {
    write("src/app/__screenshots__/home.png", "png-bytes");
    store.answer("POST", BLOBS, request -> StubStore.Reply.of(400, "Missing required metadata key"));

    Harness.Run run = push();

    assertThat(run.code()).isEqualTo(ExitCode.POLICY);
    assertThat(run.err()).contains("src/app/__screenshots__/home.png").contains("400");
    assertThat(root.resolve(".baselines/src/app/__screenshots__/home.png.ref")).doesNotExist();
  }

  @Test
  void aStoreThatCannotAnswerAnUploadIsARetryableFailure() throws Exception {
    write("src/app/__screenshots__/home.png", "png-bytes");
    AtomicInteger posts = new AtomicInteger();
    store.answer("POST", BLOBS, request -> {
      posts.incrementAndGet();
      return StubStore.Reply.of(503, "busy");
    });

    Harness.Run run = push();

    assertThat(run.code()).isEqualTo(ExitCode.TRANSPORT);
    assertThat(posts.get()).as("the first try and one per wait").isEqualTo(BaselineStore.retryDelays.size() + 1);
    assertThat(root.resolve(".baselines/src/app/__screenshots__/home.png.ref")).doesNotExist();
  }

  @Test
  void theRefsDirectoryNodeModulesAndGitAreNeverWalked() throws Exception {
    write("node_modules/pkg/__screenshots__/x.png", "a");
    write(".git/objects/__screenshots__/y.png", "b");
    write("src/node_modules/__screenshots__/z.png", "c");
    write(".baselines/stale/__screenshots__/w.png", "d");
    write("web/__screenshots__/real.png", "e");

    Harness.Run run = push();

    assertThat(run.out()).startsWith("1 files, 0 unchanged, 1 uploaded");
    assertThat(root.resolve(".baselines/web/__screenshots__/real.png.ref")).exists();
  }

  @Test
  void theRepositoryComesFromTheFlagBeforeTheEnvironment() throws Exception {
    write("src/__screenshots__/a.png", "a");

    assertThat(cli.baselines("push", "--root", root.toString(), "--include", SCREENSHOTS,
        "--repository", "elsewhere").code()).isEqualTo(ExitCode.OK);

    assertThat(store.requests().stream().filter(r -> r.method().equals("POST")).findFirst().orElseThrow()
        .header("X-Artifacts-Meta-git.repository.name")).isEqualTo("elsewhere");
  }

  @Test
  void theRepositoryFallsBackToTheGitOriginsName() throws Exception {
    git("init", "-q");
    git("remote", "add", "origin", "https://githost.example/qits/qits-landing-app.git");

    assertThat(BaselinesPushCommand.repositoryOf(new Env(Map.of()), root)).isEqualTo("qits-landing-app");
    assertThat(BaselinesPushCommand.repositoryOf(new Env(Map.of("QITS_CI_REPO_NAME", "ci-named")), root))
        .isEqualTo("ci-named");
  }

  @Test
  void noRepositoryNameAtAllIsRefused() throws Exception {
    write("src/__screenshots__/a.png", "a");
    Harness bare = new Harness().store(store).with("QITS_PUBLISH_TOKEN", "t");

    Harness.Run run = bare.baselines("push", "--root", root.toString(), "--include", SCREENSHOTS);

    assertThat(run.code()).isEqualTo(ExitCode.POLICY);
    assertThat(run.err()).contains("--repository");
    assertThat(store.requests()).isEmpty();
  }

  @Test
  void aTokenCommandIsNotRunOncePerRequest(@TempDir Path bin) throws Exception {
    for (int i = 0; i < 5; i++) {
      write("src/__screenshots__/" + i + ".png", "png " + i);
    }
    Path runs = bin.resolve("runs");
    Path mint = bin.resolve("mint");
    Files.writeString(mint, "#!/bin/sh\necho run >> '" + runs + "'\necho minted-token\n");
    mint.toFile().setExecutable(true);
    Harness minting = new Harness().store(store).with("QITS_CI_REPO_NAME", "r")
        .with("QITS_PUBLISH_TOKEN_COMMAND", mint.toString());

    Harness.Run run = minting.baselines("push", "--root", root.toString(), "--include", SCREENSHOTS);

    assertThat(run.code()).as(run.err()).isEqualTo(ExitCode.OK);
    assertThat(store.requests()).hasSize(10)
        .allSatisfy(r -> assertThat(r.header("Authorization")).isEqualTo("Bearer minted-token"));
    assertThat(Files.readAllLines(runs)).hasSize(1);
  }

  @Test
  void anIncludeIsRequired() {
    assertThat(cli.baselines("push", "--root", root.toString()).code()).isNotZero();
  }

  // --- the globs -------------------------------------------------------------------------------

  @Test
  void theGlobsAreJavasGlobOverRootRelativePaths() {
    Baselines.Includes screenshots = Baselines.Includes.of(List.of(SCREENSHOTS));
    assertThat(screenshots.matches("src/app/__screenshots__/home.png")).isTrue();
    assertThat(screenshots.matches("src/app/__screenshots__/chromium/deep/home.png")).isTrue();
    assertThat(screenshots.matches("__screenshots__/home.png")).as("**/ needs a directory before it").isFalse();
    assertThat(screenshots.matches("src/app/screenshots/home.png")).isFalse();

    Baselines.Includes freezes = Baselines.Includes.of(List.of(FREEZES));
    assertThat(freezes.matches("src/testing/browser/freezes/manifest.json")).isTrue();
    assertThat(freezes.matches("src/testing/browser/freezes/home/fonts/inter.woff2")).isTrue();
    assertThat(freezes.matches("src/testing/browser/freezes")).isFalse();
    assertThat(freezes.matches("lib/src/testing/browser/freezes/x.html")).isFalse();
  }

  // --- pull ------------------------------------------------------------------------------------

  @Test
  void pullPutsTheReferencedFilesInPlace() throws Exception {
    reference("src/app/__screenshots__/home.png", "png-bytes", true);
    reference("src/testing/browser/freezes/index.html", "<html></html>", true);

    Harness.Run run = pull();

    assertThat(run.code()).as(run.err()).isEqualTo(ExitCode.OK);
    assertThat(run.out().strip()).isEqualTo("2 references, 2 downloaded, 0 already there");
    assertThat(Files.readString(root.resolve("src/app/__screenshots__/home.png"))).isEqualTo("png-bytes");
    assertThat(Files.readString(root.resolve("src/testing/browser/freezes/index.html"))).isEqualTo("<html></html>");
    assertThat(store.requests()).allSatisfy(r -> assertThat(r.header("Authorization"))
        .as("the caller's own credential").isEqualTo("Bearer workspace-token"));
    try (var leftovers = Files.list(root.resolve("src/app/__screenshots__"))) {
      assertThat(leftovers.map(p -> p.getFileName().toString())).containsExactly("home.png");
    }
  }

  @Test
  void pullSkipsAFileThatAlreadyHoldsTheBytesAndReplacesOneThatDiffers() throws Exception {
    reference("src/__screenshots__/same.png", "same", true);
    reference("src/__screenshots__/changed.png", "new", true);
    write("src/__screenshots__/same.png", "same");
    write("src/__screenshots__/changed.png", "old");
    write("src/__screenshots__/unreferenced.png", "kept");

    Harness.Run run = pull();

    assertThat(run.code()).isEqualTo(ExitCode.OK);
    assertThat(run.out().strip()).isEqualTo("2 references, 1 downloaded, 1 already there");
    assertThat(Files.readString(root.resolve("src/__screenshots__/changed.png"))).isEqualTo("new");
    assertThat(Files.readString(root.resolve("src/__screenshots__/unreferenced.png"))).isEqualTo("kept");
    assertThat(store.paths()).noneMatch(p -> p.endsWith(hex("same".getBytes(StandardCharsets.UTF_8))));
  }

  @Test
  void pullReportsAMissingBlobAndAMismatchByNameAndStillPullsTheRest() throws Exception {
    reference("src/__screenshots__/missing.png", "never uploaded", false);
    reference("src/__screenshots__/fine.png", "fine", true);
    // A blob whose bytes are not the ones its reference names.
    String claimed = hex("claimed".getBytes(StandardCharsets.UTF_8));
    write(".baselines/src/__screenshots__/wrong.png.ref", "sha256:" + claimed + " 7\n");
    blobs.put(claimed, "tampered");
    write(".baselines/src/__screenshots__/bad.png.ref", "sha256:nothex 1\n");

    Harness.Run run = pull();

    assertThat(run.code()).isEqualTo(ExitCode.POLICY);
    assertThat(run.out().strip()).isEqualTo("4 references, 1 downloaded, 0 already there");
    assertThat(run.err())
        .contains(".baselines/src/__screenshots__/missing.png.ref")
        .contains("404")
        .contains(".baselines/src/__screenshots__/wrong.png.ref")
        .contains(".baselines/src/__screenshots__/bad.png.ref");
    assertThat(root.resolve("src/__screenshots__/fine.png")).exists();
    assertThat(root.resolve("src/__screenshots__/missing.png")).doesNotExist();
    assertThat(root.resolve("src/__screenshots__/wrong.png")).doesNotExist();
    try (var leftovers = Files.list(root.resolve("src/__screenshots__"))) {
      assertThat(leftovers.map(p -> p.getFileName().toString())).containsExactly("fine.png");
    }
  }

  @Test
  void pullWaitsOutAStoreThatIsBrieflyAway() throws Exception {
    reference("src/app/__screenshots__/home.png", "png-bytes", true);
    AtomicInteger gets = new AtomicInteger();
    store.answer("GET", BLOBS + "/*", request -> gets.incrementAndGet() <= 2
        ? StubStore.Reply.of(gets.get() == 1 ? 502 : 504, "bad gateway")
        : StubStore.Reply.of(200, blobs.get(idOf(request.path()))));

    Harness.Run run = pull();

    assertThat(run.code()).as(run.err()).isEqualTo(ExitCode.OK);
    assertThat(gets.get()).isEqualTo(3);
    assertThat(Files.readString(root.resolve("src/app/__screenshots__/home.png"))).isEqualTo("png-bytes");
  }

  @Test
  void aRequestThatGotNoAnswerIsTriedAgainAndAFileThatCannotBeReadIsNot() {
    AtomicInteger tries = new AtomicInteger();
    Http.Response answered = BaselineStore.patiently(() -> {
      if (tries.incrementAndGet() == 1) {
        throw CliException.transport("HEAD https://registry.example/x failed: ConnectException: refused",
            new java.net.ConnectException("refused"));
      }
      return new Http.Response(200, "", Map.of());
    });
    assertThat(answered.status()).isEqualTo(200);
    assertThat(tries.get()).isEqualTo(2);

    AtomicInteger reads = new AtomicInteger();
    org.assertj.core.api.Assertions.assertThatThrownBy(() -> BaselineStore.patiently(() -> {
      reads.incrementAndGet();
      throw CliException.transport("cannot read home.png: gone", new IOException("gone"));
    })).hasMessageContaining("cannot read");
    assertThat(reads.get()).isEqualTo(1);
  }

  @Test
  void pullTakesOnlyWhatItsIncludesMatch() throws Exception {
    reference("src/__screenshots__/a.png", "a", true);
    reference("src/testing/browser/freezes/b.html", "b", true);

    Harness.Run run = cli.baselines("pull", "--root", root.toString(), "--include", FREEZES);

    assertThat(run.out().strip()).isEqualTo("1 references, 1 downloaded, 0 already there");
    assertThat(root.resolve("src/__screenshots__/a.png")).doesNotExist();
  }

  @Test
  void aReferenceThatClimbsOutOfTheRootIsRefused() {
    org.assertj.core.api.Assertions.assertThatThrownBy(() -> Baselines.under(root, "../escape.png", "r"))
        .isInstanceOf(CliException.class).hasMessageContaining("outside --root");
    assertThat(Baselines.under(root, "a/../b.png", "r")).isEqualTo(root.toAbsolutePath().normalize().resolve("b.png"));
  }

  @Test
  void aReferenceIsReadStrictly() {
    String good = "sha256:" + "a".repeat(64) + " 12\n";
    assertThat(Baselines.Reference.parse(good, "r")).isEqualTo(new Baselines.Reference("sha256:" + "a".repeat(64), 12));
    for (String bad : List.of(good.strip(), good + "\n", good.toUpperCase(), "sha256:" + "a".repeat(64) + " 012\n",
        "sha256:" + "a".repeat(63) + " 1\n", "sha256:" + "a".repeat(64) + "  1\n")) {
      org.assertj.core.api.Assertions.assertThatThrownBy(() -> Baselines.Reference.parse(bad, "the ref"))
          .isInstanceOf(CliException.class).hasMessageContaining("the ref");
    }
  }

  // --- helpers ---------------------------------------------------------------------------------

  private Harness.Run push() {
    return cli.baselines("push", "--root", root.toString(), "--include", SCREENSHOTS, "--include", FREEZES);
  }

  private Harness.Run pull() {
    return cli.baselines("pull", "--root", root.toString());
  }

  private int posts() {
    return (int) store.requests().stream().filter(r -> r.method().equals("POST")).count();
  }

  /** A committed reference to {@code content}, and the blob in the store when {@code stored}. */
  private void reference(String path, String content, boolean stored) throws IOException {
    byte[] bytes = content.getBytes(StandardCharsets.UTF_8);
    write(".baselines/" + path + ".ref", "sha256:" + hex(bytes) + " " + bytes.length + "\n");
    if (stored) {
      blobs.put(hex(bytes), content);
    }
  }

  private void write(String path, String content) throws IOException {
    Path file = root.resolve(path).normalize();
    Files.createDirectories(file.getParent());
    Files.writeString(file, content);
  }

  private void git(String... args) throws Exception {
    List<String> command = new java.util.ArrayList<>(List.of("git", "-C", root.toString()));
    command.addAll(List.of(args));
    Process process = new ProcessBuilder(command).redirectErrorStream(true).start();
    process.getInputStream().readAllBytes();
    assertThat(process.waitFor()).isZero();
  }

  private static String idOf(String path) {
    return path.substring(path.lastIndexOf('/') + 1);
  }

  private static String hex(byte[] bytes) {
    try {
      return HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(bytes));
    } catch (Exception e) {
      throw new IllegalStateException(e);
    }
  }
}
