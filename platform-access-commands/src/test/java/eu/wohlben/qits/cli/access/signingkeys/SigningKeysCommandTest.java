package eu.wohlben.qits.cli.access.signingkeys;

import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.TestCli;
import eu.wohlben.qits.cli.access.daemon.Sleeper;
import eu.wohlben.qits.cli.access.platform.CliContext;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.PosixFilePermissions;
import java.time.Clock;
import java.util.Base64;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/** {@code qits signing-keys show, generate and export} against one fake edge standing for qits-release. */
class SigningKeysCommandTest {

    private static final String DOOR = "/release/api/signing-keys/android";
    private static final String PRINT = "17:AF:43:3B:41:B1:4F:15:DF:99:08:75:3B:6E:7F:A4:18:7E:09:DE:E8:E9:63:5A:25:3F:0F:1B:C5:0B:DF:34";
    private static final String KEY = """
            {"kind":"android","certificateSha256":"%s","source":"generated","createdAt":"2026-12-18T10:00:00Z",
             "createdBy":"alice"}""".formatted(PRINT);
    private static final byte[] KEYSTORE = {1, 2, 3, 4, 5};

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

    private Result run(String stdin, String... args) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        CliContext context = new CliContext(Map.of("QITS_TOKEN", "admin-token", "QITS_DOMAIN", "example.test",
                        "QITS_RELEASE_URL", platform.url()),
                new ByteArrayInputStream(stdin.getBytes(StandardCharsets.UTF_8)),
                new PrintStream(out, true, StandardCharsets.UTF_8), new PrintStream(err, true, StandardCharsets.UTF_8),
                Clock.systemUTC(), Sleeper.real(), name -> null, stop -> { });
        int exit = TestCli.execute(context, args);
        return new Result(exit, out.toString(StandardCharsets.UTF_8), err.toString(StandardCharsets.UTF_8));
    }

    private void exportAnswers() {
        platform.answer("GET", DOOR, KEY);
        platform.answer("POST", DOOR + "/export", """
                {"keystore":"%s","password":"s3cret","alias":"qits-release","certificateSha256":"%s"}"""
                .formatted(Base64.getEncoder().encodeToString(KEYSTORE), PRINT));
    }

    @Test
    void showPrintsTheFingerprintTheSourceAndWhoMadeIt() {
        platform.answer("GET", DOOR, KEY);

        Result r = run("", "signing-keys", "show");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains(PRINT, "generated", "alice");
        assertThat(platform.requests("GET", DOOR).getFirst().authorization()).isEqualTo("Bearer admin-token");
    }

    @Test
    void showAsJsonPrintsTheAnswer() {
        platform.answer("GET", DOOR, KEY);

        Result r = run("", "signing-keys", "show", "-o", "json");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("\"certificateSha256\"", "\"createdBy\" : \"alice\"");
    }

    @Test
    void showSaysSoWhenNoKeyIsStored() {
        platform.answer("GET", DOOR, 404, "{\"message\":\"none\",\"code\":\"no-signing-key\"}");

        Result r = run("", "signing-keys", "show");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("No Android signing key is stored yet", "qits signing-keys generate");
    }

    @Test
    void generateWithYesPostsAndPrintsTheFingerprint() {
        platform.answer("POST", DOOR, 201, KEY);

        Result r = run("", "signing-keys", "generate", "--yes");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("Generated", PRINT);
        assertThat(platform.requests("POST", DOOR)).hasSize(1);
    }

    @Test
    void generateAsksFirstAndAYesGoesThrough() {
        platform.answer("POST", DOOR, 201, KEY);

        Result r = run("yes\n", "signing-keys", "generate");

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("Type yes", PRINT);
        assertThat(platform.requests("POST", DOOR)).hasSize(1);
    }

    @Test
    void generateWithAnythingButYesSendsNothing() {
        Result r = run("no\n", "signing-keys", "generate");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("Nothing was generated");
        assertThat(platform.requests("POST", DOOR)).isEmpty();
    }

    @Test
    void generateWithNoAnswerAtAllSendsNothing() {
        Result r = run("", "signing-keys", "generate");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(platform.requests("POST", DOOR)).isEmpty();
    }

    @Test
    void generateRefusedBecauseAKeyIsStoredSaysWhy() {
        platform.answer("POST", DOOR, 409, "{\"message\":\"a signing key is stored\",\"code\":\"signing-key-exists\"}");

        Result r = run("", "signing-keys", "generate", "--yes");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("HTTP 409", "a signing key is stored");
    }

    @Test
    void exportWithConfirmWritesBothFilesReadableByTheOwnerOnly() throws Exception {
        exportAnswers();
        Path out = tmp.resolve("keys");

        Result r = run("", "signing-keys", "export", "--out", out.toString(), "--confirm", PRINT);

        assertThat(r.exit()).as(r.err()).isZero();
        Path p12 = out.resolve("qits-android-signing.p12");
        Path password = out.resolve("qits-android-signing.password");
        assertThat(Files.readAllBytes(p12)).isEqualTo(KEYSTORE);
        assertThat(Files.readString(password).strip()).isEqualTo("s3cret");
        assertThat(PosixFilePermissions.toString(Files.getPosixFilePermissions(p12))).isEqualTo("rw-------");
        assertThat(PosixFilePermissions.toString(Files.getPosixFilePermissions(password))).isEqualTo("rw-------");
        assertThat(r.out().lines().toList()).containsExactly(p12.toString(), password.toString());
        assertThat(platform.requests("POST", DOOR + "/export").getFirst().body()).contains(PRINT);
        assertThat(platform.requests("GET", DOOR)).as("--confirm needs no look at the key").isEmpty();
    }

    @Test
    void exportWithoutConfirmAsksForTheFingerprintAndTakesItTyped() throws Exception {
        exportAnswers();

        Result r = run(PRINT + "\n", "signing-keys", "export", "--out", tmp.toString());

        assertThat(r.exit()).as(r.err()).isZero();
        assertThat(r.out()).contains("Type it to export the key");
        assertThat(tmp.resolve("qits-android-signing.p12")).exists();
        assertThat(platform.requests("POST", DOOR + "/export").getFirst().body()).contains(PRINT);
    }

    @Test
    void exportWithNothingTypedExportsNothing() {
        exportAnswers();

        Result r = run("\n", "signing-keys", "export", "--out", tmp.toString());

        assertThat(r.exit()).isEqualTo(1);
        assertThat(platform.requests("POST", DOOR + "/export")).isEmpty();
        assertThat(tmp.resolve("qits-android-signing.p12")).doesNotExist();
    }

    @Test
    void aWrongFingerprintWritesNothing() {
        platform.answer("POST", DOOR + "/export", 400,
                "{\"message\":\"that is not the fingerprint\",\"code\":\"confirm-mismatch\"}");

        Result r = run("", "signing-keys", "export", "--out", tmp.toString(), "--confirm", "00:11");

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("HTTP 400", "that is not the fingerprint");
        assertThat(tmp.resolve("qits-android-signing.p12")).doesNotExist();
        assertThat(tmp.resolve("qits-android-signing.password")).doesNotExist();
    }

    @Test
    void exportRefusesToOverwriteAndAsksTheServiceForNothing() throws Exception {
        exportAnswers();
        Path existing = tmp.resolve("qits-android-signing.password");
        Files.writeString(existing, "mine");

        Result r = run("", "signing-keys", "export", "--out", tmp.toString(), "--confirm", PRINT);

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("exists already");
        assertThat(Files.readString(existing)).isEqualTo("mine");
        assertThat(platform.requests("POST", DOOR + "/export")).isEmpty();
        assertThat(tmp.resolve("qits-android-signing.p12")).doesNotExist();
    }

    @Test
    void exportOfAMissingKeySaysThereIsNothingToExport() {
        platform.answer("GET", DOOR, 404, "{\"message\":\"none\",\"code\":\"no-signing-key\"}");

        Result r = run("", "signing-keys", "export", "--out", tmp.toString());

        assertThat(r.exit()).isEqualTo(1);
        assertThat(r.err()).contains("nothing to export");
    }
}
