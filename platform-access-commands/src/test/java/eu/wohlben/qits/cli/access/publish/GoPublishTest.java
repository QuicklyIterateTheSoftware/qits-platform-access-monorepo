package eu.wohlben.qits.cli.access.publish;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import java.util.Optional;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

/**
 * {@code qits artifacts publish go}: the version mapping, the module zip, the decision and the two
 * PUTs. The module dir is no git work tree here, so most tests pack it with --all-files.
 */
class GoPublishTest {

  private static final String CALVER = "2026.1204.81632";
  private static final String V = "v0.20261204.81632";
  private static final String MODULE = "qits.example.test/qits-x-golib/outbox";
  private static final String AT_V = "/artifacts/content-hashes/go/" + MODULE + "/-/" + V;
  private static final String NEWEST = "/artifacts/content-hashes/go/" + MODULE + "/-/newest";
  private static final String MOD = "/artifacts/go/go/" + MODULE + "/@v/" + V + ".mod";
  private static final String ZIP = "/artifacts/go/go/" + MODULE + "/@v/" + V + ".zip";

  private StubStore store;
  private Harness cli;
  @TempDir Path work;
  private Path dir;
  private Path sbom;

  @BeforeEach
  void setUp() throws IOException {
    store = new StubStore();
    cli = new Harness().store(store).with("QITS_DOMAIN", "example.test");
    dir = work.resolve("outbox");
    Files.createDirectories(dir.resolve("internal"));
    Files.writeString(dir.resolve("go.mod"), "module " + MODULE + " // the outbox\n\ngo 1.24\n");
    Files.writeString(dir.resolve("outbox.go"), "package outbox\n");
    Files.writeString(dir.resolve("internal/store.go"), "package internal\n");
    Files.createDirectories(dir.resolve("nested"));
    Files.writeString(dir.resolve("nested/go.mod"), "module " + MODULE + "/nested\n");
    Files.writeString(dir.resolve("nested/n.go"), "package nested\n");
    Files.createDirectories(dir.resolve("vendor/example.com/y"));
    Files.writeString(dir.resolve("vendor/modules.txt"), "# example.com/y\n");
    Files.writeString(dir.resolve("vendor/example.com/y/y.go"), "package y\n");
    Files.createDirectories(dir.resolve(".git"));
    Files.writeString(dir.resolve(".git/HEAD"), "ref: refs/heads/main\n");
    Files.createDirectories(dir.resolve(".sbom"));
    sbom = dir.resolve(".sbom/sbom.json");
    Files.writeString(sbom, "{\"components\":[{\"name\":\"github.com/jackc/pgx/v5\",\"version\":\"v5.7.1\","
        + "\"purl\":\"pkg:golang/github.com/jackc/pgx/v5@v5.7.1\"}]}");
    store.on("PUT", MOD, StubStore.Reply.of(201, "stored\n"));
    store.on("PUT", ZIP, StubStore.Reply.of(201, "stored\n"));
  }

  @AfterEach
  void tearDown() {
    store.close();
    GoPublisher.GIT = eu.wohlben.qits.cli.access.report.Git::new;
  }

  private Harness.Run publish(String... extra) {
    List<String> argv = new java.util.ArrayList<>(List.of("go", "--name", "qits-x-golib/outbox", "--version",
        CALVER, "--path", dir.toString(), "--sbom", sbom.toString(), "--all-files"));
    argv.addAll(List.of(extra));
    return cli.run(argv.toArray(String[]::new));
  }

  private GoPublisher.Module module() {
    return GoPublisher.pack(dir, MODULE, V, sbom, true, new Console(System.out, System.err));
  }

  private String hash() {
    return new GoContentHash().of(BuiltPackage.go(module().zip()), Optional.of(sbom), List.of(), Reactor.NONE);
  }

  private static String stored(String version, String hash) {
    return "{\"ecosystem\":\"go\",\"name\":\"" + MODULE + "\",\"version\":\"" + version + "\",\"contentHash\":"
        + (hash == null ? "null" : "\"" + hash + "\"") + "}";
  }

  private StubStore.Request put(String path) {
    return store.requests().stream()
        .filter(r -> r.method().equals("PUT") && r.path().equals(path)).findFirst().orElseThrow();
  }

  // --- the version -------------------------------------------------------------------------------

  @Test
  void calverMapsToV0WithAnUnpaddedTime() {
    assertEquals("v0.20261204.81632", GoVersion.of("2026.1204.81632"));
    assertEquals("v0.20260906.1", GoVersion.of("2026.906.1"));
    assertEquals("v0.20261128.112701", GoVersion.of("2026.1128.112701"));
    assertEquals("v0.20261204.0", GoVersion.of("2026.1204.0"));
  }

  @Test
  void aVersionThatIsNotCalverIsRefused() {
    for (String bad : List.of("v0.20261204.81632", "2026.1204.081632", "2026.1304.1", "2026.1200.1", "1.2.3",
        "2026.0904.1")) {
      try {
        GoVersion.of(bad);
        throw new AssertionError(bad + " was accepted");
      } catch (CliException refused) {
        assertEquals(ExitCode.POLICY, refused.code(), bad);
      }
    }
  }

  // --- the decision ------------------------------------------------------------------------------

  @Test
  void firstPublishPutsTheModThenTheZipWithTheHash() {
    Harness.Run run = publish("--if-changed");

    assertEquals(ExitCode.OK, run.code(), run.err());
    assertEquals("published " + V + "\n", run.out());
    List<String> puts = store.paths().stream().filter(p -> p.startsWith("PUT ")).toList();
    assertEquals(List.of("PUT " + MOD, "PUT " + ZIP), puts);
    assertEquals(hash(), put(ZIP).header("X-Artifacts-Content-Hash"));
    assertEquals("module " + MODULE + " // the outbox\n\ngo 1.24\n", put(MOD).bodyText());
  }

  @Test
  void unchanged() {
    store.on("GET", NEWEST, StubStore.Reply.of(200, stored("v0.20261201.90000", hash())));

    Harness.Run run = publish("--if-changed");

    assertEquals(ExitCode.OK, run.code(), run.err());
    assertEquals("unchanged since v0.20261201.90000\n", run.out());
    assertFalse(store.paths().stream().anyMatch(p -> p.startsWith("PUT ")));
  }

  @Test
  void theSameContentAtAnotherVersionHashesTheSame() {
    String now = hash();
    String other = new GoContentHash().of(
        BuiltPackage.go(GoPublisher.pack(dir, MODULE, "v0.20261201.90000", sbom, true,
            new Console(System.out, System.err)).zip()), Optional.of(sbom), List.of(), Reactor.NONE);
    assertEquals(now, other);
  }

  @Test
  void changedAsADryRunUploadsNothing() {
    store.on("GET", NEWEST, StubStore.Reply.of(200, stored("v0.20261201.90000", "v1:sha256:" + "0".repeat(64))));

    Harness.Run run = publish("--if-changed", "--dry-run");

    assertEquals(ExitCode.OK, run.code(), run.err());
    assertEquals("changed\n", run.out());
    assertFalse(store.paths().stream().anyMatch(p -> p.startsWith("PUT ")));
  }

  @Test
  void aReRunWithTheSameHashIsPublishedWithoutAnUpload() {
    store.on("GET", AT_V, StubStore.Reply.of(200, stored(V, hash())));

    Harness.Run run = publish("--if-changed");

    assertEquals("published " + V + "\n", run.out());
    assertFalse(store.paths().stream().anyMatch(p -> p.startsWith("PUT ")));
  }

  @Test
  void anImmutableRefusalIsExit1() {
    store.on("PUT", MOD, StubStore.Reply.of(403, "a published version is immutable"));

    Harness.Run run = publish();

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains("answered HTTP 403"), run.err());
    assertFalse(store.paths().contains("PUT " + ZIP));
  }

  @Test
  void a5xxOnTheZipIsExit2() {
    store.on("PUT", ZIP, StubStore.Reply.of(502, "bad gateway"));

    assertEquals(ExitCode.TRANSPORT, publish().code());
  }

  // --- the arguments -----------------------------------------------------------------------------

  @Test
  void theDomainIsNeverInTheName() {
    Harness.Run run = cli.run("go", "--name", "qits.example.test/qits-x-golib/outbox", "--version", CALVER,
        "--path", dir.toString());

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains("without the domain"), run.err());
  }

  @Test
  void aGoModForAnotherModuleIsRefused() {
    Harness.Run run = cli.run("go", "--name", "qits-y-golib", "--version", CALVER, "--path", dir.toString());

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains("declares module " + MODULE + ", not qits.example.test/qits-y-golib"), run.err());
  }

  @Test
  void withoutQitsDomainItRefusesWithExit2() {
    Harness.Run run = new Harness().store(store).run("go", "--name", "qits-x-golib/outbox", "--version", CALVER,
        "--path", dir.toString());

    assertEquals(ExitCode.TRANSPORT, run.code());
    assertTrue(run.errContains("QITS_DOMAIN"), run.err());
  }

  @Test
  void ifChangedNeedsAnSbom() {
    Harness.Run run = cli.run("go", "--name", "qits-x-golib/outbox", "--version", CALVER, "--path",
        dir.toString(), "--if-changed");

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains("--if-changed needs --sbom"), run.err());
  }

  // --- the zip -----------------------------------------------------------------------------------

  @Test
  void theZipHasGosLayoutAndLeavesOutWhatCreateFromDirLeavesOut() {
    List<String> names = Archives.readJar(module().zip(), "zip").stream().map(Archives.Entry::name).toList();

    String root = MODULE + "@" + V + "/";
    assertEquals(List.of(root + "go.mod", root + "internal/store.go", root + "outbox.go",
        root + "vendor/modules.txt"), names);
  }

  @Test
  void theZipIsTheSameBytesEveryTime() throws IOException {
    byte[] first = module().zip();
    Files.setLastModifiedTime(dir.resolve("outbox.go"), java.nio.file.attribute.FileTime.fromMillis(0));
    assertTrue(java.util.Arrays.equals(first, module().zip()));
  }

  @Test
  void inAGitWorkTreeOnlyTrackedFilesArePacked() throws Exception {
    Files.delete(dir.resolve(".git/HEAD"));
    Files.delete(dir.resolve(".git"));
    git(work, "init", "-q");
    Files.writeString(dir.resolve("build.out"), "untracked\n", StandardCharsets.UTF_8);
    git(work, "add", "outbox/go.mod", "outbox/outbox.go");

    List<String> names = Archives.readJar(module().zip(), "zip").stream().map(Archives.Entry::name).toList();

    String root = MODULE + "@" + V + "/";
    assertEquals(List.of(root + "go.mod", root + "outbox.go"), names);
  }

  // --- failing closed ----------------------------------------------------------------------------

  @Test
  void outsideAWorkTreeWithoutAllFilesItRefusesAndUploadsNothing() {
    Harness.Run run = cli.run("go", "--name", "qits-x-golib/outbox", "--version", CALVER, "--path",
        dir.toString());

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains("is not in a git work tree"), run.err());
    assertTrue(run.errContains("--all-files"), run.err());
    assertFalse(store.paths().stream().anyMatch(p -> p.startsWith("PUT ")));
  }

  @Test
  void withoutGitItRefusesEvenWithAllFiles() {
    GoPublisher.GIT = path -> new eu.wohlben.qits.cli.access.report.Git(path, "/nonexistent/git",
        java.time.Duration.ofSeconds(5));

    Harness.Run run = publish();

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains("cannot ask git which files"), run.err());
    assertFalse(store.paths().stream().anyMatch(p -> p.startsWith("PUT ")));
  }

  @Test
  void aFailingGitIsARefusalNotAFallback() throws IOException {
    Path fake = work.resolve("fake-git");
    Files.writeString(fake, "#!/bin/sh\necho 'fatal: something broke' >&2\nexit 128\n");
    fake.toFile().setExecutable(true);
    GoPublisher.GIT = path -> new eu.wohlben.qits.cli.access.report.Git(path, fake.toString(),
        java.time.Duration.ofSeconds(5));

    Harness.Run run = publish();

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains("git cannot tell whether"), run.err());
    assertFalse(store.paths().stream().anyMatch(p -> p.startsWith("PUT ")));
  }

  @Test
  void anAllFilesWalkLeavesCredentialFilesOut() throws IOException {
    for (String file : List.of(".netrc", ".npmrc", ".env", ".env.local", "settings.xml", "server.pem",
        "tls/server.key", "id_rsa", "id_ed25519.pub", ".qits-reports/go-unit.xml", ".ssh/config",
        ".docker/config.json", ".git-credentials")) {
      Path path = dir.resolve(file);
      Files.createDirectories(path.getParent());
      Files.writeString(path, "secret\n");
    }

    List<String> names = Archives.readJar(module().zip(), "zip").stream().map(Archives.Entry::name).toList();

    String root = MODULE + "@" + V + "/";
    assertEquals(List.of(root + "go.mod", root + "internal/store.go", root + "outbox.go",
        root + "vendor/modules.txt"), names);
  }

  @Test
  void theSkipListMatchesByNameExtensionAndDirectory() {
    for (String secret : List.of(".netrc", "a/.npmrc", ".env.production", "conf/settings.xml", "k.P12",
        ".aws/credentials", ".kube/config", "id_ecdsa", ".SSH/config", ".Aws/x", "a/.DOCKER/b.json",
        ".QITS-REPORTS/go-unit.xml", ".htpasswd", "web/.HTPASSWD", "prod.tfvars", "infra/Secrets.TFVARS")) {
      assertTrue(GoPublisher.secret(secret), secret);
    }
    for (String plain : List.of("go.mod", "env.go", "settings.go", "keys/keys.go", "testdata/x.json",
        "SSH/config.go", "tfvars.go")) {
      assertFalse(GoPublisher.secret(plain), plain);
    }
  }

  private static void git(Path in, String... args) throws Exception {
    List<String> command = new java.util.ArrayList<>(List.of("git", "-c", "init.defaultBranch=main"));
    command.addAll(List.of(args));
    Process process = new ProcessBuilder(command).directory(in.toFile()).redirectErrorStream(true).start();
    String said = new String(process.getInputStream().readAllBytes(), StandardCharsets.UTF_8);
    assertEquals(0, process.waitFor(), said);
  }
}
