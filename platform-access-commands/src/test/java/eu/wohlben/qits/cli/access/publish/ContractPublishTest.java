package eu.wohlben.qits.cli.access.publish;

import static org.junit.jupiter.api.Assertions.assertArrayEquals;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.Base64;
import java.util.List;
import java.util.zip.ZipEntry;
import java.util.zip.ZipInputStream;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

/**
 * {@code publish contract} and {@code publish contract-docs}: the platform's deterministic contract
 * packagers, and the {@code @contracts/<application>} bundle that follows them.
 */
class ContractPublishTest {

  private static final String V = "2026.1002.1";
  private static final String GM = "eu.wohlben.qits:qits-projects-golden-masters";
  private static final String GM_JAR = "/artifacts/maven/maven/eu/wohlben/qits/qits-projects-golden-masters/" + V
      + "/qits-projects-golden-masters-" + V + ".jar";
  private static final String GM_POM = GM_JAR.replace(".jar", ".pom");
  private static final String NPM = "@qits/projects-golden-masters";
  private static final String DOCS = "/artifacts/docs/docs/@contracts/qits-projects/-/" + V;

  private StubStore store;
  private Harness cli;
  @TempDir Path work;
  private Path tree;

  @BeforeEach
  void setUp() throws IOException {
    store = new StubStore();
    cli = new Harness().store(store);
    tree = work.resolve("golden-masters");
    Files.createDirectories(tree.resolve("states"));
    Files.writeString(tree.resolve("index.json"), "{\"formatVersion\":1}\n");
    Files.writeString(tree.resolve("states/a.json"), "[]\n");
    store.on("PUT", GM_JAR, StubStore.Reply.of(201, ""));
    store.on("PUT", GM_POM, StubStore.Reply.of(201, ""));
    store.on("PUT", "/artifacts/npm/npm/" + NPM, StubStore.Reply.of(201, "{}"));
    store.on("PUT", DOCS, StubStore.Reply.of(201, "{\"fileCount\":3,\"totalBytes\":100}"));
  }

  @AfterEach
  void tearDown() {
    store.close();
  }

  private StubStore.Request put(String path) {
    return store.requests().stream().filter(r -> r.method().equals("PUT") && r.path().equals(path))
        .reduce((a, b) -> b).orElseThrow(() -> new AssertionError("no PUT " + path + " in " + store.paths()));
  }

  // --- the packagers -----------------------------------------------------------------------------

  @Test
  void theContractJarIsByteIdenticalAcrossBuildsAndCarriesItsDirectories() throws IOException {
    byte[] first = ContractPackager.jar(tree, ContractPackager.Kind.GOLDEN_MASTERS, null);
    byte[] second = ContractPackager.jar(tree, ContractPackager.Kind.GOLDEN_MASTERS, null);
    assertArrayEquals(first, second);

    List<String> names = new java.util.ArrayList<>();
    try (ZipInputStream in = new ZipInputStream(new java.io.ByteArrayInputStream(first))) {
      for (ZipEntry entry; (entry = in.getNextEntry()) != null; ) {
        names.add(entry.getName());
        assertEquals(ZipEntry.STORED, entry.getMethod(), entry.getName());
      }
    }
    assertEquals(List.of("META-INF/", "META-INF/MANIFEST.MF", "golden-masters/", "golden-masters/index.json",
        "golden-masters/states/", "golden-masters/states/a.json"), names);
  }

  @Test
  void aPactsJarHoldsOnlyItsProvidersPactsFromAFlatDirectory() throws IOException {
    Path pacts = Files.createDirectories(work.resolve("consumer-pacts"));
    Files.writeString(pacts.resolve("qits-landing-app_qits-projects-service.json"), "{}\n");
    Files.writeString(pacts.resolve("qits-landing-app_qits-githost-service.json"), "{}\n");
    Files.writeString(pacts.resolve("README.md"), "not a pact\n");

    List<String> names = Archives.readJar(
            ContractPackager.jar(pacts, ContractPackager.Kind.PACTS, "qits-projects-service"), "jar").stream()
        .map(Archives.Entry::name).toList();

    assertEquals(List.of("META-INF/", "META-INF/MANIFEST.MF", "pacts/",
        "pacts/qits-landing-app_qits-projects-service.json"), names);
  }

  @Test
  void aPactsPackageWithNoFileForItsProviderIsRefused() throws IOException {
    Path pacts = Files.createDirectories(work.resolve("consumer-pacts"));
    Files.writeString(pacts.resolve("qits-landing-app_qits-githost-service.json"), "{}\n");

    Harness.Run run = cli.run("contract", "--kind", "pacts", "--ecosystem", "maven", "--name",
        "eu.wohlben.qits:qits-landing-app-pacts-qits-projects-service", "--application", "qits-landing",
        "--provider", "qits-projects-service", "--from", pacts.toString(), "--version", V);

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains("holds no *_qits-projects-service.json"), run.err());
  }

  @Test
  void anEmptyTreeIsRefused() throws IOException {
    Path empty = Files.createDirectories(work.resolve("empty/sub"));

    Harness.Run run = cli.run("contract", "--kind", "golden-masters", "--ecosystem", "maven", "--name", GM,
        "--application", "qits-projects", "--from", empty.getParent().toString(), "--version", V);

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains("holds no file"), run.err());
  }

  // --- contract ----------------------------------------------------------------------------------

  @Test
  void aMavenContractIsPublishedWithTheF1Hash() throws Exception {
    Harness.Run run = cli.run("contract", "--kind", "golden-masters", "--ecosystem", "maven", "--name", GM,
        "--application", "qits-projects", "--from", tree.toString(), "--version", V);

    assertEquals(ExitCode.OK, run.code(), run.err());
    assertEquals("published " + V + "\n", run.out());
    // The same tree as fixture F1, so the same value: the packager adds nothing the hash counts.
    assertEquals("v1:sha256:f8e47f30eefda8d066196888451be0ec1d08d9e53afed8b30cf71ba36ddb77c3",
        put(GM_POM).header("X-Artifacts-Content-Hash"));
    String pom = put(GM_POM).bodyText();
    assertTrue(pom.contains("<description>qits-projects golden masters (contracts)</description>"), pom);
    assertFalse(pom.contains("<parent>"), pom);
    assertFalse(pom.contains("<dependencies>"), pom);
  }

  @Test
  void aContractIsAlwaysIfChanged() {
    store.on("GET", "/artifacts/content-hashes/maven/" + GM + "/-/newest", StubStore.Reply.of(200,
        "{\"version\":\"2026.930.1\",\"contentHash\":\"v1:sha256:f8e47f30eefda8d066196888451be0ec1d08d9e53afed8b30cf71ba36ddb77c3\"}"));
    store.on("GET", StubStore.RELEASE_ORIGINS,
        StubStore.Reply.of(200, StubStore.origin("maven", GM, "2026.930.1", "qits-projects-service")));

    Harness.Run run = cli.with("QITS_CI_REPO_NAME", "qits-projects-service").run("contract", "--kind", "golden-masters", "--ecosystem", "maven", "--name", GM,
        "--application", "qits-projects", "--from", tree.toString(), "--version", V);

    assertEquals("unchanged since 2026.930.1\n", run.out());
    assertFalse(store.paths().stream().anyMatch(p -> p.startsWith("PUT")));
  }

  /**
   * qits-3746, exactly: golden masters whose coordinates another repository released last, with the
   * same recordings (qits-egress-service, then qits-egress-goservice). This release uploads its own.
   */
  @Test
  void aContractWhoseSameContentAnotherRepositoryReleasedIsUploaded() {
    store.on("GET", "/artifacts/content-hashes/maven/" + GM + "/-/newest", StubStore.Reply.of(200,
        "{\"version\":\"2026.930.1\",\"contentHash\":\"v1:sha256:f8e47f30eefda8d066196888451be0ec1d08d9e53afed8b30cf71ba36ddb77c3\"}"));
    store.on("GET", StubStore.RELEASE_ORIGINS,
        StubStore.Reply.of(200, StubStore.origin("maven", GM, "2026.930.1", "qits-projects-retired-service")));

    Harness.Run run = cli.with("QITS_CI_REPO_NAME", "qits-projects-goservice").run("contract", "--kind",
        "golden-masters", "--ecosystem", "maven", "--name", GM, "--application", "qits-projects", "--from",
        tree.toString(), "--version", V);

    assertEquals(ExitCode.OK, run.code(), run.err());
    assertEquals("published " + V + "\n", run.out());
    assertTrue(store.paths().contains("PUT " + GM_JAR), store.paths().toString());
    assertTrue(run.errContains("qits-projects-retired-service released it, not qits-projects-goservice"),
        run.err());
  }

  @Test
  void anNpmContractCarriesAGeneratedManifestAndTheTree() throws Exception {
    Harness.Run run = cli.run("contract", "--kind", "golden-masters", "--ecosystem", "npm", "--name", NPM,
        "--application", "qits-projects", "--from", tree.toString(), "--version", V);

    assertEquals(ExitCode.OK, run.code(), run.err());
    assertEquals("published " + V + "\n", run.out());
    JsonNode document = new ObjectMapper().readTree(put("/artifacts/npm/npm/" + NPM).body());
    byte[] tarball = Base64.getDecoder().decode(
        document.path("_attachments").path(NPM + "-" + V + ".tgz").path("data").asText());
    List<Archives.Entry> entries = Archives.readTarGz(tarball, "t");
    assertEquals(List.of("package/golden-masters/index.json", "package/golden-masters/states/a.json",
        "package/package.json"), entries.stream().map(Archives.Entry::name).toList());
    JsonNode manifest = new ObjectMapper().readTree(entries.get(2).bytes());
    assertEquals(NPM, manifest.path("name").asText());
    assertEquals(V, manifest.path("version").asText());
    assertEquals("golden-masters/", manifest.path("files").get(0).asText());
    assertFalse(store.paths().stream().anyMatch(p -> p.contains("dist-tags")), "a contract moves no main tag");
  }

  @Test
  void aPactNeedsItsProvider() {
    Harness.Run run = cli.run("contract", "--kind", "pacts", "--ecosystem", "maven", "--name",
        "eu.wohlben.qits:qits-workspaces-pacts-qits-projects", "--application", "qits-workspaces", "--from",
        tree.toString(), "--version", V);

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains("--provider is required"), run.err());
  }

  // --- go (qits-3182) ----------------------------------------------------------------------------

  private static final String GO_MODULE = "qits.example.test/qits-projects-golden-masters";
  private static final String GO_V = "v0.20261002.1";
  private static final String GO_ZIP = "/artifacts/go/go/" + GO_MODULE + "/@v/" + GO_V + ".zip";
  private static final String GO_MOD = "/artifacts/go/go/" + GO_MODULE + "/@v/" + GO_V + ".mod";

  private static List<Archives.Entry> unzip(byte[] zip) throws IOException {
    List<Archives.Entry> entries = new java.util.ArrayList<>();
    try (ZipInputStream in = new ZipInputStream(new java.io.ByteArrayInputStream(zip))) {
      for (ZipEntry entry; (entry = in.getNextEntry()) != null; ) {
        entries.add(new Archives.Entry(entry.getName(), in.readAllBytes()));
      }
    }
    return entries;
  }

  @Test
  void aGoContractIsAModuleThatEmbedsTheTree() throws Exception {
    store.on("PUT", GO_ZIP, StubStore.Reply.of(201, "stored\n"));
    store.on("PUT", GO_MOD, StubStore.Reply.of(201, "stored\n"));

    Harness.Run run = cli.with("QITS_DOMAIN", "example.test").run("contract", "--kind", "golden-masters",
        "--ecosystem", "go", "--name", "qits-projects-golden-masters", "--application", "qits-projects",
        "--from", tree.toString(), "--version", V);

    assertEquals(ExitCode.OK, run.code(), run.err());
    assertEquals("published " + GO_V + "\n", run.out());
    String goMod = "module " + GO_MODULE + "\n\ngo 1.18\n";
    assertEquals(goMod, put(GO_MOD).bodyText());
    List<Archives.Entry> entries = unzip(put(GO_ZIP).body());
    String at = GO_MODULE + "@" + GO_V + "/";
    assertEquals(List.of(at + "go.mod", at + "golden-masters/index.json", at + "golden-masters/states/a.json",
        at + "goldenmasters.go"), entries.stream().map(Archives.Entry::name).toList());
    assertEquals(goMod, new String(entries.get(0).bytes(), StandardCharsets.UTF_8));
    String source = new String(entries.get(3).bytes(), StandardCharsets.UTF_8);
    assertTrue(source.contains("package goldenmasters\n"), source);
    assertTrue(source.contains("//go:embed all:golden-masters\nvar FS embed.FS\n"), source);
    assertTrue(put(GO_ZIP).header("X-Artifacts-Content-Hash").startsWith("v1:sha256:"));
  }

  @Test
  void aGoContractIsByteIdenticalAcrossBuilds() {
    GoPublisher.Module first = ContractPackager.go(tree, ContractPackager.Kind.GOLDEN_MASTERS, null, GO_MODULE,
        GO_V, "d");
    GoPublisher.Module second = ContractPackager.go(tree, ContractPackager.Kind.GOLDEN_MASTERS, null, GO_MODULE,
        GO_V, "d");
    assertArrayEquals(first.zip(), second.zip());
  }

  @Test
  void aGoPactsModuleHoldsOnlyItsProvidersPacts() throws IOException {
    Path pacts = Files.createDirectories(work.resolve("consumer-pacts"));
    Files.writeString(pacts.resolve("qits-x_qits-projects-service.json"), "{}\n");
    Files.writeString(pacts.resolve("qits-x_qits-githost-service.json"), "{}\n");
    String module = "qits.example.test/qits-x-pacts-qits-projects-service";

    List<String> names = unzip(ContractPackager.go(pacts, ContractPackager.Kind.PACTS, "qits-projects-service",
        module, GO_V, "d").zip()).stream().map(Archives.Entry::name).toList();

    String at = module + "@" + GO_V + "/";
    assertEquals(List.of(at + "go.mod", at + "pacts.go", at + "pacts/qits-x_qits-projects-service.json"), names);
  }

  @Test
  void aGoContractNameHoldsNoDomain() {
    Harness.Run run = cli.with("QITS_DOMAIN", "example.test").run("contract", "--kind", "golden-masters",
        "--ecosystem", "go", "--name", GO_MODULE, "--application", "qits-projects", "--from", tree.toString(),
        "--version", V);

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains("without the domain"), run.err());
  }

  @Test
  void contractDocsReadAGoPackageByItsModulePathAndGoVersion() throws Exception {
    newest("maven", GM, "2026.930.1");
    newest("go", GO_MODULE, GO_V);

    Harness.Run run = cli.with("QITS_DOMAIN", "example.test").run("contract-docs", "--application",
        "qits-projects", "--from", tree.toString(), "--package", "maven=" + GM, "--package",
        "go=qits-projects-golden-masters", "--version", V);

    assertEquals(ExitCode.OK, run.code(), run.err());
    assertEquals("published " + V + "\n", run.out());
    JsonNode contracts = new ObjectMapper().readTree(Archives.readTarGz(put(DOCS).body(), "bundle").get(0).bytes());
    JsonNode go = contracts.path("packages").get(1);
    assertEquals("go", go.path("ecosystem").asText());
    assertEquals("qits-projects-golden-masters", go.path("coordinate").asText());
    assertEquals(GO_V, go.path("version").asText());
    assertTrue(go.path("published").asBoolean());
  }

  // --- contract-docs -----------------------------------------------------------------------------

  private void newest(String type, String name, String version) {
    store.on("GET", "/artifacts/content-hashes/" + type + "/" + name + "/-/newest",
        StubStore.Reply.of(200, "{\"version\":\"" + version + "\",\"contentHash\":null}"));
  }

  private Harness.Run contractDocs() {
    return cli.run("contract-docs", "--application", "qits-projects", "--from", tree.toString(), "--package",
        "maven=" + GM, "--package", "npm=" + NPM, "--version", V, "--meta", "git.commit.hash=deadbeef");
  }

  @Test
  void contractDocsPublishWhenOnePackageIsAtTheReleaseVersion() throws Exception {
    newest("maven", GM, "2026.930.1");
    newest("npm", NPM, V);

    Harness.Run run = contractDocs();

    assertEquals(ExitCode.OK, run.code(), run.err());
    assertEquals("published " + V + "\n", run.out());
    StubStore.Request docs = put(DOCS);
    assertEquals("deadbeef", docs.header("X-Artifacts-Meta-git.commit.hash"));
    List<Archives.Entry> entries = Archives.readTarGz(docs.body(), "bundle");
    assertEquals(List.of("contracts.json", "golden-masters/index.json", "golden-masters/states/a.json"),
        entries.stream().map(Archives.Entry::name).toList());
    JsonNode contracts = new ObjectMapper().readTree(entries.get(0).bytes());
    assertEquals(1, contracts.path("formatVersion").asInt());
    assertEquals("qits-projects", contracts.path("application").asText());
    assertEquals(V, contracts.path("version").asText());
    JsonNode maven = contracts.path("packages").get(0);
    assertEquals("maven", maven.path("ecosystem").asText());
    assertEquals(GM, maven.path("coordinate").asText());
    assertEquals("2026.930.1", maven.path("version").asText());
    assertFalse(maven.path("published").asBoolean());
    assertTrue(contracts.path("packages").get(1).path("published").asBoolean());
  }

  @Test
  void contractDocsSubmitNothingWhenNoPackageMoved() {
    newest("maven", GM, "2026.930.1");
    newest("npm", NPM, "2026.930.1");

    Harness.Run run = contractDocs();

    assertEquals(ExitCode.OK, run.code(), run.err());
    assertEquals("unchanged\n", run.out());
    assertFalse(store.paths().contains("PUT " + DOCS));
  }

  @Test
  void contractDocsRefuseAPackageWithNoVersionAtAll() {
    newest("maven", GM, V);

    Harness.Run run = contractDocs();

    assertEquals(ExitCode.POLICY, run.code());
    assertFalse(store.paths().contains("PUT " + DOCS));
  }

  @Test
  void contractDocsStopOnA5xx() {
    newest("maven", GM, V);
    store.on("GET", "/artifacts/content-hashes/npm/" + NPM + "/-/newest", StubStore.Reply.of(503, "down"));

    Harness.Run run = contractDocs();

    assertEquals(ExitCode.TRANSPORT, run.code());
    assertFalse(store.paths().contains("PUT " + DOCS));
  }

  @Test
  void contractDocsWithEntitiesPublishesEvenWhenNoPackageMoved() throws Exception {
    newest("maven", GM, "2026.930.1");
    newest("npm", NPM, "2026.930.1");
    Path entities = work.resolve("entities.json");
    Files.writeString(entities, "{\"qits-projects.Foo\":{\"technical\":true}}\n");

    Harness.Run run = cli.run("contract-docs", "--application", "qits-projects", "--from", tree.toString(),
        "--package", "maven=" + GM, "--package", "npm=" + NPM, "--version", V, "--meta",
        "git.commit.hash=deadbeef", "--entities", entities.toString());

    assertEquals(ExitCode.OK, run.code(), run.err());
    assertEquals("published " + V + "\n", run.out());
    StubStore.Request docs = put(DOCS);
    List<Archives.Entry> entries = Archives.readTarGz(docs.body(), "bundle");
    assertEquals(List.of("contracts.json", "entities.json", "golden-masters/index.json",
        "golden-masters/states/a.json"), entries.stream().map(Archives.Entry::name).toList());
    Archives.Entry entitiesEntry = entries.stream().filter(e -> e.name().equals("entities.json")).findFirst()
        .orElseThrow();
    assertArrayEquals(Files.readAllBytes(entities), entitiesEntry.bytes());
    JsonNode contracts = new ObjectMapper().readTree(
        entries.stream().filter(e -> e.name().equals("contracts.json")).findFirst().orElseThrow().bytes());
    assertFalse(contracts.path("packages").get(0).path("published").asBoolean());
    assertFalse(contracts.path("packages").get(1).path("published").asBoolean());
  }

  @Test
  void contractDocsWithAMissingEntitiesFileIsRefused() {
    newest("maven", GM, "2026.930.1");
    newest("npm", NPM, "2026.930.1");
    Path missing = work.resolve("no-such-entities.json");

    Harness.Run run = cli.run("contract-docs", "--application", "qits-projects", "--from", tree.toString(),
        "--package", "maven=" + GM, "--package", "npm=" + NPM, "--version", V, "--entities", missing.toString());

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains(missing.toString()), run.err());
    assertFalse(store.paths().contains("PUT " + DOCS));
  }

  private static final String DIAGRAM = "<!-- Generated by `qits database diagram` (jpa). Do not edit: the "
      + "entity-diagram automation rewrites this file on every release request fold. -->\n"
      + "# Persistence unit `epics`\n\n"
      + "Datasource `epics` \u00b7 2 entities\n\n"
      + "```mermaid\n"
      + "erDiagram\n"
      + "  %% epic: eu.wohlben.qits.entities.entity.Epic (entities)\n"
      + "  epic {\n"
      + "    string id PK \"not null\"\n"
      + "  }\n"
      + "  %% AuditEntry: eu.wohlben.qits.entities.entity.AuditEntry (entities)\n"
      + "  AuditEntry {\n"
      + "    string id PK \"not null\"\n"
      + "  }\n"
      + "  epic_labels {\n"
      + "    string epic_id FK \"not null\"\n"
      + "  }\n"
      + "```\n";

  private Path database() throws IOException {
    Path database = Files.createDirectories(work.resolve("database"));
    Files.writeString(database.resolve("epics.md"), DIAGRAM);
    Files.writeString(database.resolve("default.md"), DIAGRAM.replace("`epics`", "`<default>`")
        .replace("eu.wohlben.qits.entities.entity.Epic", "eu.wohlben.qits.Other"));
    return database;
  }

  private Harness.Run contractDocsWithDatabase(Path database) {
    return cli.run("contract-docs", "--application", "qits-projects", "--from", tree.toString(), "--package",
        "maven=" + GM, "--package", "npm=" + NPM, "--version", V, "--database", database.toString());
  }

  @Test
  void contractDocsWithDatabaseBundleTheDiagramsAndTheirIndex() throws Exception {
    newest("maven", GM, "2026.930.1");
    newest("npm", NPM, V);
    Path database = database();

    Harness.Run run = contractDocsWithDatabase(database);

    assertEquals(ExitCode.OK, run.code(), run.err());
    List<Archives.Entry> entries = Archives.readTarGz(put(DOCS).body(), "bundle");
    assertEquals(List.of("contracts.json", "database/default.md", "database/epics.md", "database/index.json",
        "golden-masters/index.json", "golden-masters/states/a.json"),
        entries.stream().map(Archives.Entry::name).toList());
    assertArrayEquals(Files.readAllBytes(database.resolve("epics.md")), entries.get(2).bytes());
    assertEquals("""
        {
          "formatVersion" : 1,
          "units" : [ {
            "unit" : "<default>",
            "file" : "default.md",
            "entities" : [ {
              "entity" : "eu.wohlben.qits.Other",
              "table" : "epic"
            }, {
              "entity" : "eu.wohlben.qits.entities.entity.AuditEntry",
              "table" : "AuditEntry"
            } ]
          }, {
            "unit" : "epics",
            "file" : "epics.md",
            "entities" : [ {
              "entity" : "eu.wohlben.qits.entities.entity.AuditEntry",
              "table" : "AuditEntry"
            }, {
              "entity" : "eu.wohlben.qits.entities.entity.Epic",
              "table" : "epic"
            } ]
          } ]
        }""", new String(entries.get(3).bytes(), StandardCharsets.UTF_8).replace("\r\n", "\n"));
  }

  @Test
  void contractDocsWithDatabaseSkipAMarkdownFileTheGeneratorDidNotWrite() throws Exception {
    newest("maven", GM, V);
    newest("npm", NPM, V);
    Path database = database();
    Files.writeString(database.resolve("README.md"), "# Notes\n");
    Files.writeString(database.resolve("notes.txt"), DIAGRAM);

    Harness.Run run = contractDocsWithDatabase(database);

    assertEquals(ExitCode.OK, run.code(), run.err());
    List<String> names = Archives.readTarGz(put(DOCS).body(), "bundle").stream().map(Archives.Entry::name)
        .toList();
    assertEquals(List.of("database/default.md", "database/epics.md", "database/index.json"),
        names.stream().filter(n -> n.startsWith("database/")).toList());
  }

  @Test
  void contractDocsWithDatabasePublishEvenWhenNoPackageMoved() throws Exception {
    newest("maven", GM, "2026.930.1");
    newest("npm", NPM, "2026.930.1");

    Harness.Run run = contractDocsWithDatabase(database());

    assertEquals(ExitCode.OK, run.code(), run.err());
    assertEquals("published " + V + "\n", run.out());
    assertTrue(store.paths().contains("PUT " + DOCS), store.paths().toString());
  }

  @Test
  void contractDocsWithADatabaseThatIsNoDirectoryAreRefused() throws IOException {
    newest("maven", GM, "2026.930.1");
    newest("npm", NPM, "2026.930.1");
    Path file = Files.writeString(work.resolve("epics.md"), DIAGRAM);

    Harness.Run run = contractDocsWithDatabase(file);

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains("no such directory: " + file), run.err());
    assertFalse(store.paths().contains("PUT " + DOCS));
  }

  // --- docs submit --openapi ---------------------------------------------------------------------

  @Test
  void docsSubmitOpenapiPublishesAOneEntryBundle() throws IOException {
    Path openapi = work.resolve("openapi.yaml");
    Files.writeString(openapi, "openapi: 3.0.3\n");
    String path = "/artifacts/docs/docs/@apidocs/qits-projects/-/" + V;
    store.on("PUT", path, StubStore.Reply.of(201, "{\"fileCount\":1,\"totalBytes\":15}"));

    Harness.Run run = cli.run("docs", "submit", "--site", "@apidocs/qits-projects", "--version", V, "--openapi",
        openapi.toString());

    assertEquals(ExitCode.OK, run.code(), run.err());
    List<Archives.Entry> entries = Archives.readTarGz(put(path).body(), "bundle");
    assertEquals(1, entries.size());
    assertEquals("openapi.yml", entries.get(0).name());
    assertEquals("openapi: 3.0.3\n", new String(entries.get(0).bytes(), StandardCharsets.UTF_8));
  }

  @Test
  void docsSubmitOpenapiAndArchiveAreExclusive() throws IOException {
    Path openapi = Files.writeString(work.resolve("openapi.json"), "{}");

    Harness.Run run = cli.run("docs", "submit", "--site", "@apidocs/qits-projects", "--version", V, "--openapi",
        openapi.toString(), "--archive", openapi.toString());

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains("exclusive"), run.err());
  }

  @Test
  void docsSubmitOpenapiRefusesAnEmptyFile() throws IOException {
    Path openapi = Files.writeString(work.resolve("openapi.json"), "");

    Harness.Run run = cli.run("docs", "submit", "--site", "@apidocs/qits-projects", "--version", V, "--openapi",
        openapi.toString());

    assertEquals(ExitCode.POLICY, run.code());
    assertTrue(run.errContains("is empty"), run.err());
  }
}
