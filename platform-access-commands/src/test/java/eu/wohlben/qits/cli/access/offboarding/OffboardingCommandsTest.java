package eu.wohlben.qits.cli.access.offboarding;

import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.cli.access.FakeIdp;
import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.FakeTime;
import eu.wohlben.qits.cli.access.TestCli;
import eu.wohlben.qits.cli.access.idp.TokenClient;
import eu.wohlben.qits.cli.access.networkaccess.NetworkAccessTestSeams;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CompanionProxy;
import eu.wohlben.qits.cli.access.registry.RegistryLogins;
import eu.wohlben.qits.cli.access.registry.RegistryState;
import eu.wohlben.qits.cli.access.registry.RegistryTestSeams;
import eu.wohlben.qits.cli.access.session.Session;
import eu.wohlben.qits.cli.access.session.SessionFile;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.PosixFilePermissions;
import java.time.Duration;
import java.time.Instant;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * {@code qits offboarding} as a person types it (epic qits-2749), against a fake qits-network-access
 * and a fake {@code docker} first on PATH that records every argv. The order is the behaviour: the
 * device is revoked through the companion before the companion goes, a refused revoke removes
 * nothing (unless --force), and only then is the sign-in removed.
 */
class OffboardingCommandsTest {

    private static final Instant T0 = Instant.parse("2026-12-21T10:00:00Z");
    private static final String PEER_ID = "00000000-0000-4000-8000-000000000001";
    private static final String REVOKE = "/network-access/api/peers/" + PEER_ID + "/revoke";
    private static final String PEER = """
            {"id":"%s","kind":"DEVICE","management":"CLI","name":"laptop","status":"REVOKED"}""".formatted(PEER_ID);
    private static final ObjectMapper JSON = new ObjectMapper();

    /** Records argv (tab-separated); every call succeeds. */
    private static final String FAKE_DOCKER = """
            #!/bin/sh
            line="$1"; shift
            for a in "$@"; do line="$line$(printf '\\t')$a"; done
            printf '%s\\n' "$line" >> "$FAKE_DOCKER_LOG"
            exit 0
            """;

    @TempDir
    Path home;

    private FakeIdp idp;
    private FakePlatform platform;
    private FakeTime time;
    private Path bin;
    private Path log;
    private Path config;
    private final Map<String, String> env = new HashMap<>();
    private final List<List<String>> systemctl = new ArrayList<>();
    private String stdin = "";

    record Result(int exit, String out, String err) {
    }

    @BeforeEach
    void start() throws Exception {
        idp = new FakeIdp();
        platform = new FakePlatform();
        time = new FakeTime(T0);
        bin = Files.createDirectories(home.resolve("bin"));
        Path docker = bin.resolve("docker");
        Files.writeString(docker, FAKE_DOCKER);
        Files.setPosixFilePermissions(docker, PosixFilePermissions.fromString("rwx------"));
        log = home.resolve("docker.log");
        config = home.resolve(".config/qits");
        env.put("HOME", home.toString());
        env.put("XDG_CONFIG_HOME", home.resolve(".config").toString());
        env.put("PATH", bin + ":/usr/bin:/bin");
        env.put("FAKE_DOCKER_LOG", log.toString());
        env.put("QITS_NETWORK_ACCESS_URL", platform.url());
        env.put("GIT_CONFIG_GLOBAL", home.resolve("gitconfig").toString());
        env.put("QITS_GIT_HOST_URL", "https://githost.qits.example.test/git/qits");
        env.put(CompanionProxy.VARIABLE, platform.url());
        platform.answer("POST", REVOKE, PEER);
        NetworkAccessTestSeams.quiet();
        RegistryTestSeams.recordSystemctl(systemctl);
    }

    @AfterEach
    void stop() {
        NetworkAccessTestSeams.reset();
        RegistryTestSeams.reset();
        OffboardingCommand.TERMINAL = CliContext::stdinIsTerminal;
        platform.close();
        idp.close();
    }

    private Result run(String... args) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        InputStream in = new ByteArrayInputStream(stdin.getBytes(StandardCharsets.UTF_8));
        CliContext context = new CliContext(Map.copyOf(env), in,
                new PrintStream(out, true, StandardCharsets.UTF_8), new PrintStream(err, true, StandardCharsets.UTF_8),
                time, time, TokenClient::new, s -> { });
        int exit = TestCli.execute(context, args);
        Result result = new Result(exit, out.toString(StandardCharsets.UTF_8), err.toString(StandardCharsets.UTF_8));
        assertThat(result.out() + result.err()).doesNotContain(FakeIdp.SECRET);
        return result;
    }

    private List<List<String>> dockerCalls() throws Exception {
        if (!Files.exists(log)) {
            return List.of();
        }
        return Files.readAllLines(log).stream().map(l -> Arrays.asList(l.split("\t"))).toList();
    }

    private void signedIn() throws Exception {
        new SessionFile(config).write(new Session(idp.url(), "qits-cli", FakeIdp.SECRET + "access-0",
                T0.plus(Duration.ofMinutes(10)), idp.issueRefreshToken(), T0.plus(Duration.ofDays(30))));
    }

    private void joined() throws Exception {
        Files.createDirectories(config);
        Files.writeString(config.resolve("access.json"), """
                {"peerId":"%s","proxy":"%s","image":"registry.qits.wohlben.eu/qits/qits-network-access",
                 "version":"2026.1110.191501","cli":"2026.1208.100000","domain":"wohlben.eu"}""".formatted(PEER_ID,
                platform.url()));
    }

    private Path npmrc() {
        return home.resolve(".npmrc");
    }

    private Path settings() {
        return home.resolve(".m2/settings.xml");
    }

    private Path dockerConfig() {
        return home.resolve(".docker/config.json");
    }

    /** What `qits git-login` and `qits registry-login --configure` leave: git.json, registries.json and the blocks. */
    private void everythingSetUp() throws Exception {
        signedIn();
        joined();
        Files.writeString(config.resolve("git.json"), "{\"credentials\":{}}");
        Files.writeString(npmrc(), "registry=https://registry.npmjs.org/\n");
        Files.createDirectories(dockerConfig().getParent());
        Files.writeString(dockerConfig(), """
                {
                	"credHelpers": {
                		"ghcr.io": "gcloud",
                		"registry.qits.example.test": "qits"
                	}
                }
                """);
        RegistryLogins logins = new RegistryLogins(config);
        RegistryState state = new RegistryState(npmrc().toString(), settings().toString(),
                List.of("//registry.qits.example.test/artifacts/npm/npm/"),
                "https://registry.qits.example.test/artifacts/maven/maven", dockerConfig().toString());
        logins.saveState(state);
        logins.apply(state, FakeIdp.SECRET + "access-0", false, false);
    }

    private void assertNothingRemoved() throws Exception {
        assertThat(dockerCalls()).isEmpty();
        assertThat(config.resolve("access.json")).exists();
        assertThat(config.resolve("t.json")).exists();
        assertThat(config.resolve("git.json")).exists();
        assertThat(config.resolve("registries.json")).exists();
        assertThat(Files.readString(npmrc())).contains(FakeIdp.SECRET);
    }

    @Test
    void itRevokesThenRemovesTheCompanionThenSignsThisMachineOut() throws Exception {
        everythingSetUp();

        Result result = run("offboarding", "--yes");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(platform.requests("POST", REVOKE)).hasSize(1)
                .allSatisfy(r -> assertThat(r.authorization()).startsWith("Bearer " + FakeIdp.SECRET));
        assertThat(dockerCalls()).containsExactly(
                List.of("rm", "-f", "qits-network-access-companion"),
                List.of("volume", "rm", "qits-network-access-companion"));
        assertThat(config.resolve("access.json")).doesNotExist();
        assertThat(config.resolve("t.json")).doesNotExist();
        assertThat(config.resolve("git.json")).doesNotExist();
        assertThat(config.resolve("registries.json")).doesNotExist();
        // The token is out of the files, and what was there before the block stays.
        assertThat(Files.readString(npmrc())).isEqualTo("registry=https://registry.npmjs.org/\n");
        assertThat(Files.readString(settings())).doesNotContain(FakeIdp.SECRET).doesNotContain("qits-maven");
        assertThat(JSON.readTree(dockerConfig().toFile()).path("credHelpers"))
                .isEqualTo(JSON.readTree("{\"ghcr.io\":\"gcloud\"}"));
        assertThat(result.out()).contains("peer " + PEER_ID + " revoked")
                .contains("deleted " + config.resolve("t.json"))
                .contains("This workstation has left the platform.")
                .contains("  curl -fsSL https://public.qits.wohlben.eu/onboarding | QITS_ONBOARDING_TOKEN=<token> sh");
    }

    @Test
    void aSecondRunFindsNothingToLeave() throws Exception {
        everythingSetUp();
        assertThat(run("offboarding", "--yes").exit()).isZero();
        Files.delete(log);

        Result again = run("offboarding", "--yes");

        assertThat(again.exit()).as(again.err()).isZero();
        assertThat(again.out()).startsWith("Nothing to leave");
        assertThat(dockerCalls()).isEmpty();
        assertThat(platform.requests("POST", REVOKE)).hasSize(1);
    }

    @Test
    void aMachineThatNeverJoinedHasNothingToLeave() throws Exception {
        Result result = run("offboarding");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(result.out()).startsWith("Nothing to leave");
        assertThat(dockerCalls()).isEmpty();
        assertThat(platform.requests).isEmpty();
    }

    @Test
    void aRefusedRevokeRemovesNothing() throws Exception {
        everythingSetUp();
        platform.answer("POST", REVOKE, 403, "{\"message\":\"forbidden\"}");

        Result result = run("offboarding", "--yes");

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("Nothing was removed").contains("--force");
        assertNothingRemoved();
    }

    @Test
    void notSignedInWithADeviceToRevokeRemovesNothing() throws Exception {
        everythingSetUp();
        Files.delete(config.resolve("t.json"));

        Result result = run("offboarding", "--yes");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("Not signed in").contains("Nothing was removed");
        assertThat(platform.requests("POST", REVOKE)).isEmpty();
        assertThat(dockerCalls()).isEmpty();
        assertThat(config.resolve("access.json")).exists();
        assertThat(config.resolve("registries.json")).exists();
    }

    @Test
    void forceRemovesThisMachinesSideAndSaysTheDeviceIsStillActive() throws Exception {
        everythingSetUp();
        platform.answer("POST", REVOKE, 403, "{\"message\":\"forbidden\"}");

        Result result = run("offboarding", "--yes", "--force");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(dockerCalls()).containsExactly(
                List.of("rm", "-f", "qits-network-access-companion"),
                List.of("volume", "rm", "qits-network-access-companion"));
        assertThat(config.resolve("access.json")).doesNotExist();
        assertThat(config.resolve("t.json")).doesNotExist();
        assertThat(result.err()).contains("could not be revoked");
        assertThat(result.out()).contains("device " + PEER_ID + " is STILL ACTIVE: revoke it on the network-access page");
    }

    @Test
    void aDeviceNetworkAccessNoLongerKnowsIsGoneAlready() throws Exception {
        everythingSetUp();
        platform.answer("POST", REVOKE, 404, "{\"message\":\"no such peer\"}");

        Result result = run("offboarding", "--yes");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(result.out()).contains("peer " + PEER_ID + " is gone already")
                .contains("This workstation has left the platform.");
        assertThat(config.resolve("access.json")).doesNotExist();
    }

    @Test
    void withoutDockerItStopsBeforeTheRevokeUnlessForced() throws Exception {
        everythingSetUp();
        env.put("PATH", Files.createDirectories(home.resolve("empty")).toString());

        Result result = run("offboarding", "--yes");

        assertThat(result.exit()).isEqualTo(3);
        assertThat(result.err()).contains("There is no docker on PATH").contains("Nothing was removed");
        assertThat(platform.requests("POST", REVOKE)).isEmpty();
        assertThat(config.resolve("access.json")).exists();
        assertThat(config.resolve("t.json")).exists();

        Result forced = run("offboarding", "--yes", "--force");

        assertThat(forced.exit()).as(forced.err()).isZero();
        assertThat(platform.requests("POST", REVOKE)).hasSize(1);
        assertThat(forced.err()).contains("docker rm -f qits-network-access-companion");
        assertThat(config.resolve("access.json")).doesNotExist();
        assertThat(config.resolve("t.json")).doesNotExist();
        assertThat(forced.out()).contains("This workstation has left the platform.");
        assertThat(dockerCalls()).isEmpty();
    }

    @Test
    void aDryRunListsWhatItWouldDoAndDoesNothing() throws Exception {
        everythingSetUp();

        Result result = run("offboarding", "--dry-run");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(result.out()).startsWith("dry run: nothing ran; offboarding would, in order:")
                .contains("- revoke the device " + PEER_ID)
                .contains("- run docker rm -f qits-network-access-companion")
                .contains("- run docker volume rm qits-network-access-companion")
                .contains("- take the qits block out of " + npmrc())
                .contains("- delete " + config.resolve("t.json"));
        assertThat(platform.requests).isEmpty();
        assertNothingRemoved();
    }

    @Test
    void withoutATerminalAndWithoutYesItRefuses() throws Exception {
        everythingSetUp();

        Result result = run("offboarding");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("pass --yes");
        assertThat(platform.requests).isEmpty();
        assertNothingRemoved();
    }

    @Test
    void onATerminalItAsksAndOnlyAYesLeaves() throws Exception {
        everythingSetUp();
        OffboardingCommand.TERMINAL = context -> true;

        stdin = "no\n";
        Result declined = run("offboarding");
        assertThat(declined.exit()).isEqualTo(1);
        assertThat(declined.out()).contains("Type yes to leave: ");
        assertThat(declined.err()).contains("Nothing was removed.");
        assertNothingRemoved();

        stdin = "yes\n";
        Result accepted = run("offboarding");
        assertThat(accepted.exit()).as(accepted.err()).isZero();
        assertThat(config.resolve("t.json")).doesNotExist();
    }

    @Test
    void theSessionDaemonsUserServiceIsStoppedAndDisabled() throws Exception {
        signedIn();
        Path unit = RegistryTestSeams.unitPath(env);
        Files.createDirectories(unit.getParent());
        Files.writeString(unit, "[Service]\nExecStart=qits session-daemon\n");

        Result result = run("offboarding", "--yes");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(systemctl).containsExactly(List.of("systemctl", "--user", "disable", "--now", "qits-session-daemon"));
        assertThat(result.out()).contains("stopped and disabled the qits-session-daemon user service");
        assertThat(config.resolve("t.json")).doesNotExist();
        // Never joined: nothing to revoke, no docker, and the domain comes from the session's idp.
        assertThat(platform.requests).isEmpty();
        assertThat(dockerCalls()).isEmpty();
    }

    @Test
    void signedInOnlyItSignsOutWithoutTouchingDocker() throws Exception {
        signedIn();

        Result result = run("offboarding", "--yes");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(config.resolve("t.json")).doesNotExist();
        assertThat(dockerCalls()).isEmpty();
        assertThat(systemctl).isEmpty();
    }

    @Test
    void theTokenHomeAndInPlatformRefuseWithExit2() throws Exception {
        for (String[] other : List.of(new String[]{"QITS_TOKEN", "a-token"}, new String[]{"QITS_PLATFORM", "true"})) {
            Map<String, String> saved = Map.copyOf(env);
            env.put(other[0], other[1]);
            env.put("QITS_DOMAIN", "wohlben.eu");
            for (String[] argv : List.of(new String[]{"offboarding", "--yes"}, new String[]{"offboarding", "--dry-run"})) {
                Result result = run(argv);
                assertThat(result.exit()).as(String.join(" ", argv)).isEqualTo(2);
                assertThat(result.err()).contains("qits offboarding is for a workstation");
            }
            env.clear();
            env.putAll(saved);
        }
        assertThat(dockerCalls()).isEmpty();
        assertThat(platform.requests).isEmpty();
    }
}
