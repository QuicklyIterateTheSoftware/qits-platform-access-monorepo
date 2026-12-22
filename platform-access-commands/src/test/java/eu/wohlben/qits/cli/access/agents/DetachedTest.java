package eu.wohlben.qits.cli.access.agents;

import org.junit.jupiter.api.Test;

import java.nio.file.Path;
import java.util.Optional;

import static org.assertj.core.api.Assertions.assertThat;

/** Which file is the installed qits, when the Go qits started this one from an unpacked copy. */
class DetachedTest {

    private static final Optional<Path> SELF = Optional.of(Path.of("/opt/qits"));

    private static Optional<Path> installed(String said) {
        return Detached.installed(said, "42:", () -> SELF);
    }

    @Test
    void theGoProgramThatBecameThisProcessSaysWhereItIs() {
        assertThat(installed("42:/home/a b/bin/qits")).contains(Path.of("/home/a b/bin/qits"));
    }

    @Test
    void aValueOfAnotherProcessCountsForNothing() {
        assertThat(installed(null)).isEqualTo(SELF);
        assertThat(installed("/evil/qits")).isEqualTo(SELF);
        assertThat(installed("41:/evil/qits")).isEqualTo(SELF);
        assertThat(installed("142:/evil/qits")).isEqualTo(SELF);
    }

    @Test
    void aFileReplacedSinceTheStartIsNoPath() {
        assertThat(installed("42:")).isEmpty();
    }
}
