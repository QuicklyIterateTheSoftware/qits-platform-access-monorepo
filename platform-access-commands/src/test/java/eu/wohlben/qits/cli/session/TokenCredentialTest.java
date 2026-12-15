package eu.wohlben.qits.cli.session;

import eu.wohlben.qits.cli.access.platform.CliFailure;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.PosixFilePermissions;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.junit.jupiter.api.Assumptions.assumeFalse;

/** The token home's bearer: from {@code QITS_TOKEN}, or from the file {@code QITS_TOKEN_FILE} names. */
class TokenCredentialTest {

    @TempDir
    Path dir;

    private Path tokenFile(String name, String content) throws IOException {
        return Files.writeString(dir.resolve(name), content);
    }

    @Test
    void theEnvironmentTokenIsSentAsItIs() throws CliFailure {
        assertThat(new TokenCredential(Map.of(Mode.TOKEN, " qits_tok_env\n")).bearer()).isEqualTo("qits_tok_env");
    }

    @Test
    void aFileAloneIsReadAndStrippedOfItsTrailingNewline() throws Exception {
        Path file = tokenFile("QITS_TOKEN", "qits_tok_file\n");
        assertThat(new TokenCredential(Map.of(Mode.TOKEN_FILE, file.toString())).bearer()).isEqualTo("qits_tok_file");
    }

    @Test
    void theFileIsUsedWhenTheEnvironmentTokenIsBlank() throws Exception {
        Path file = tokenFile("QITS_TOKEN", "qits_tok_file");
        assertThat(new TokenCredential(Map.of(Mode.TOKEN, "", Mode.TOKEN_FILE, file.toString())).bearer())
                .isEqualTo("qits_tok_file");
    }

    @Test
    void theEnvironmentTokenWinsOverTheFile() throws Exception {
        Path file = tokenFile("QITS_TOKEN", "qits_tok_file\n");
        assertThat(new TokenCredential(Map.of(Mode.TOKEN, "qits_tok_env", Mode.TOKEN_FILE, file.toString())).bearer())
                .isEqualTo("qits_tok_env");
        Path missing = dir.resolve("absent");
        assertThat(new TokenCredential(Map.of(Mode.TOKEN, "qits_tok_env", Mode.TOKEN_FILE, missing.toString())).bearer())
                .as("the file is not even read when the environment holds the token").isEqualTo("qits_tok_env");
    }

    @Test
    void theFileIsReadOnceAndHeldInMemory() throws Exception {
        Path file = tokenFile("held", "qits_tok_first\n");
        assertThat(new TokenCredential(Map.of(Mode.TOKEN_FILE, file.toString())).bearer()).isEqualTo("qits_tok_first");
        Files.delete(file);
        assertThat(new TokenCredential(Map.of(Mode.TOKEN_FILE, file.toString())).bearer())
                .as("a second credential in the same process does not read it again").isEqualTo("qits_tok_first");
    }

    @Test
    void anEmptyFileIsAnErrorNamingThePath() throws Exception {
        Path file = tokenFile("empty", "\n");
        assertThatThrownBy(() -> new TokenCredential(Map.of(Mode.TOKEN_FILE, file.toString())).bearer())
                .isInstanceOfSatisfying(CliFailure.class,
                        failure -> assertThat(failure.exitCode()).isEqualTo(CliFailure.USAGE))
                .hasMessageContaining(file.toString())
                .hasMessageContaining("empty");
    }

    @Test
    void aMissingFileIsAnErrorNamingThePath() {
        Path missing = dir.resolve("absent");
        assertThatThrownBy(() -> new TokenCredential(Map.of(Mode.TOKEN_FILE, missing.toString())).bearer())
                .isInstanceOf(CliFailure.class)
                .hasMessageContaining(missing.toString())
                .hasMessageContaining(Mode.TOKEN_FILE)
                .hasMessageContaining("no such file");
    }

    @Test
    void anUnreadableFileIsAnErrorNamingThePathAndNeverItsContent() throws Exception {
        assumeFalse("root".equals(System.getProperty("user.name")), "root reads a 0000 file");
        Path file = tokenFile("locked", "qits_tok_secret\n");
        Files.setPosixFilePermissions(file, PosixFilePermissions.fromString("---------"));
        assertThatThrownBy(() -> new TokenCredential(Map.of(Mode.TOKEN_FILE, file.toString())).bearer())
                .isInstanceOf(CliFailure.class)
                .hasMessageContaining(file.toString())
                .hasMessageNotContaining("qits_tok_secret");
    }

    @Test
    void neitherIsTheOldNoTokenError() {
        assertThatThrownBy(() -> new TokenCredential(Map.of()).bearer())
                .isInstanceOf(CliFailure.class)
                .hasMessageContaining(Mode.TOKEN)
                .hasMessageContaining(Mode.TOKEN_FILE);
    }
}
