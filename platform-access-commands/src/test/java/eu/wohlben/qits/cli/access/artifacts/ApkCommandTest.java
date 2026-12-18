package eu.wohlben.qits.cli.access.artifacts;

import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.TestCli;
import eu.wohlben.qits.cli.access.daemon.Sleeper;
import eu.wohlben.qits.cli.access.platform.CliContext;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.MessageDigest;
import java.time.Clock;
import java.util.HexFormat;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/** {@code qits artifacts apk list} and {@code download} against one fake edge standing for qits-artifacts. */
class ApkCommandTest {

    private static final String NAME = "qits-landing-kotlinapp";
    private static final byte[] OLD_BYTES = "old apk bytes".getBytes(StandardCharsets.UTF_8);
    private static final byte[] NEW_BYTES = "new apk bytes".getBytes(StandardCharsets.UTF_8);
    private static final String VERSIONS_DOOR = "/artifacts/api/repositories/apk/apks/" + NAME + "/versions";

    @TempDir
    Path tmp;

    private FakePlatform platform;

    record Result(int exit, String out, String err) {
    }

    @BeforeEach
    void start() throws IOException {
        platform = new FakePlatform();
    }

    @AfterEach
    void stop() {
        platform.close();
    }

    private static String sha(byte[] bytes) throws Exception {
        return "sha256:" + HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(bytes));
    }

    private static String version(String version, int code, String digest) {
        return """
                {"version":"%s","versionCode":%d,"digest":"%s","sizeBytes":13,
                 "certificateSha256":"0a0b","publishedAt":"2026-12-18T10:00:00Z","accessedAt":null}"""
                .formatted(version, code, digest);
    }

    private void twoVersions(String newDigest) throws Exception {
        platform.answer("GET", VERSIONS_DOOR, "{\"versions\":[" + version("2026.2.0", 2, newDigest) + ","
                + version("2026.1.0", 1, sha(OLD_BYTES)) + "]}");
        platform.file("/artifacts/apk/" + NAME + "/2026.2.0", NEW_BYTES);
        platform.file("/artifacts/apk/" + NAME + "/2026.1.0", OLD_BYTES);
    }

    private Result run(String... args) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        CliContext context = new CliContext(Map.of("QITS_TOKEN", "agent-token", "QITS_DOMAIN", "example.test",
                        "QITS_ARTIFACTS_URL", platform.url()),
                InputStream.nullInputStream(), new PrintStream(out, true, StandardCharsets.UTF_8),
                new PrintStream(err, true, StandardCharsets.UTF_8), Clock.systemUTC(), Sleeper.real(), name -> null,
                stop -> { });
        int exit = TestCli.execute(context, args);
        return new Result(exit, out.toString(StandardCharsets.UTF_8), err.toString(StandardCharsets.UTF_8));
    }

    @Test
    void listWithoutANameShowsEachApk() {
        platform.answer("GET", "/artifacts/api/repositories/apk/apks", """
                {"apks":[{"name":"%s","versionCount":2,"latestVersion":"2026.2.0","latestVersionCode":2,
                 "latestPublishedAt":"2026-12-18T10:00:00Z","sizeBytes":26}]}""".formatted(NAME));

        Result r = run("artifacts", "apk", "list");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out().lines().toList()).containsExactly("NAME                    LATEST    VERSION CODE  VERSIONS",
                NAME + "  2026.2.0  2             2");
        assertThat(platform.requests("GET", "/artifacts/api/repositories/apk/apks").getFirst().authorization())
                .isEqualTo("Bearer agent-token");
    }

    @Test
    void listOfAnEmptyStoreSaysSo() {
        platform.answer("GET", "/artifacts/api/repositories/apk/apks", "{\"apks\":[]}");

        Result r = run("artifacts", "apk", "list");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).isEqualTo("No apk is published yet.\n");
    }

    @Test
    void listWithANameShowsTheVersionsNewestFirst() throws Exception {
        twoVersions(sha(NEW_BYTES));

        Result r = run("artifacts", "apk", "list", "--name", NAME);

        assertThat(r.exit()).as(r.err()).isZero();
        var lines = r.out().lines().toList();
        assertThat(lines.getFirst()).startsWith("VERSION").contains("VERSION CODE", "SIZE", "CERTIFICATE SHA-256",
                "PUBLISHED");
        assertThat(lines.get(1)).startsWith("2026.2.0").contains("13 B", "0a0b");
        assertThat(lines.get(2)).startsWith("2026.1.0");
    }

    @Test
    void listAsJsonPrintsTheAnswer() throws Exception {
        twoVersions(sha(NEW_BYTES));

        Result r = run("artifacts", "apk", "list", "--name", NAME, "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("\"versions\"", "\"versionCode\" : 2", "\"certificateSha256\"");
    }

    @Test
    void downloadWritesTheNewestVersionByDefault() throws Exception {
        twoVersions(sha(NEW_BYTES));
        Path out = tmp.resolve("a").resolve("b");

        Result r = run("artifacts", "apk", "download", "--name", NAME, "--out", out.toString());

        assertThat(r.exit()).as(r.err()).isZero();
        Path file = out.resolve(NAME + "-2026.2.0.apk");
        assertThat(r.out()).isEqualTo(file + "\n");
        assertThat(Files.readAllBytes(file)).isEqualTo(NEW_BYTES);
        try (var listed = Files.list(out)) {
            assertThat(listed.map(p -> p.getFileName().toString())).as("no scratch file left")
                    .containsExactly(file.getFileName().toString());
        }
    }

    @Test
    void downloadOfANamedVersion() throws Exception {
        twoVersions(sha(NEW_BYTES));

        Result r = run("artifacts", "apk", "download", "--name", NAME, "--version", "2026.1.0", "--out",
                tmp.toString());

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(Files.readAllBytes(tmp.resolve(NAME + "-2026.1.0.apk"))).isEqualTo(OLD_BYTES);
        assertThat(platform.requests("GET", "/artifacts/apk/" + NAME + "/2026.2.0")).isEmpty();
    }

    @Test
    void aDigestThatDiffersWritesNothing() throws Exception {
        twoVersions("sha256:" + "0".repeat(64));

        Result r = run("artifacts", "apk", "download", "--name", NAME, "--out", tmp.toString());

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("not the sha256:" + "0".repeat(64));
        try (var listed = Files.list(tmp)) {
            assertThat(listed).isEmpty();
        }
    }

    @Test
    void anUnknownVersionFails() throws Exception {
        twoVersions(sha(NEW_BYTES));

        Result r = run("artifacts", "apk", "download", "--name", NAME, "--version", "1.0", "--out", tmp.toString());

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains(NAME + " has no version 1.0");
    }

    @Test
    void aNameThatIsNotAPlainSegmentIsRefused() {
        Result r = run("artifacts", "apk", "download", "--name", "../x", "--out", tmp.toString());

        assertThat(r.exit()).isEqualTo(2);
        assertThat(r.err()).contains("--name must be a plain name");
    }
}
