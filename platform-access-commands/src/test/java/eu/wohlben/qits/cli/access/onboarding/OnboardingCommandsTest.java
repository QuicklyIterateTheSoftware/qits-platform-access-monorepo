package eu.wohlben.qits.cli.access.onboarding;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.cli.access.FakeIdp;
import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.FakeTime;
import eu.wohlben.qits.cli.access.TestCli;
import eu.wohlben.qits.cli.access.idp.TokenClient;
import eu.wohlben.qits.cli.access.networkaccess.NetworkAccessTestSeams;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CompanionProxy;
import eu.wohlben.qits.cli.access.session.Session;
import eu.wohlben.qits.cli.access.session.SessionFile;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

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
 * {@code qits onboarding} as a person types it (qits-4233): the join against a fake public redeem
 * and a fake {@code docker} first on PATH that records every argv, with no session at all; and the
 * admin's token commands against a fake qits-onboarding, signed in. The token is single-use, so the
 * order is the behaviour: nothing is redeemed before Docker, the companion's image and its key are
 * ready, and a refusal leaves nothing behind.
 */
class OnboardingCommandsTest {

    private static final Instant T0 = Instant.parse("2026-12-20T10:00:00Z");
    private static final String TOKEN = "qits_onb_d_AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8";
    private static final String KEY = "AAAAAgAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAc=";
    private static final String PEER_ID = "00000000-0000-4000-8000-000000000001";
    private static final String IMAGE = "registry.qits.wohlben.eu/qits/qits-network-access";
    private static final String REF = IMAGE + ":2026.1220.100000";
    private static final List<String> AS_COMPANION = List.of("--user", "65532:65532", "--entrypoint",
            "/work/companion/qits-access-companion", "-v", "qits-network-access-companion:/state", REF);
    private static final ObjectMapper JSON = new ObjectMapper();
    private static final String EDGE = """
            {"publicKey":"AAAAAQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAc=","publicAddress":"46.224.171.33",
             "listenPort":47812,"dnsAddress":"100.96.0.1","tunnelCidr":"100.96.0.0/24","mtu":1380,
             "domain":"wohlben.eu","routedCidrs":["10.231.0.0/20"]}""";
    private static final String REDEEMED = """
            {"kind":"DEVICE","peerId":"%s","tunnelIp":"100.96.0.10","edge":%s,
             "next":{"idp":"https://idp.qits.wohlben.eu/idp"}}""".formatted(PEER_ID, EDGE);

    /** Records argv (tab-separated) and answers each docker call the join makes. */
    private static final String FAKE_DOCKER = """
            #!/bin/sh
            line="$1"; shift
            for a in "$@"; do line="$line$(printf '\\t')$a"; done
            printf '%s\\n' "$line" >> "$FAKE_DOCKER_LOG"
            set -- $line
            last=""; for a in "$@"; do last="$a"; done
            case "$1" in
              version) exit "${FAKE_DOCKER_VERSION_EXIT:-0}" ;;
              image) if [ -z "$FAKE_DOCKER_IMAGE_PRESENT" ] && [ ! -f "$FAKE_DOCKER_LOADED" ]; then
                       echo "No such image: $3" >&2; exit 1; fi ;;
              load) if [ -n "$FAKE_DOCKER_LOAD_FAILS" ]; then echo "open /var/lib/docker/tmp: no space left on device" >&2; exit 1; fi
                    if [ -z "$FAKE_DOCKER_LOAD_UNTAGGED" ]; then cp "$3" "$FAKE_DOCKER_LOADED"; fi
                    echo "Loaded image: x" ;;
              pull) echo "Error response from daemon: dial tcp: i/o timeout" >&2; exit 1 ;;
              run) case "$last" in
                     keygen) echo "$FAKE_DOCKER_KEY" ;;
                     configure) cat > "$FAKE_DOCKER_STDIN" ;;
                     run) echo 0123456789ab ;;
                   esac ;;
              volume) echo qits-network-access-companion ;;
            esac
            exit 0
            """;

    @TempDir
    Path home;

    private FakeIdp idp;
    private FakePlatform platform;
    private FakeTime time;
    private Path log;
    private Path stdin;
    private Path loaded;
    private Path scratch;
    private final Map<String, String> env = new HashMap<>();

    record Result(int exit, String out, String err) {
    }

    @BeforeEach
    void start() throws Exception {
        idp = new FakeIdp();
        platform = new FakePlatform();
        time = new FakeTime(T0);
        Path bin = Files.createDirectories(home.resolve("bin"));
        Path docker = bin.resolve("docker");
        Files.writeString(docker, FAKE_DOCKER);
        Files.setPosixFilePermissions(docker, PosixFilePermissions.fromString("rwx------"));
        log = home.resolve("docker.log");
        stdin = home.resolve("configure.stdin");
        env.put("HOME", home.toString());
        env.put("XDG_CONFIG_HOME", home.resolve(".config").toString());
        env.put("PATH", bin + ":/usr/bin:/bin");
        env.put("FAKE_DOCKER_LOG", log.toString());
        env.put("FAKE_DOCKER_STDIN", stdin.toString());
        env.put("FAKE_DOCKER_KEY", KEY);
        env.put("FAKE_DOCKER_IMAGE_PRESENT", "1");
        loaded = home.resolve("loaded.tar");
        env.put("FAKE_DOCKER_LOADED", loaded.toString());
        scratch = Files.createDirectories(home.resolve("scratch"));
        env.put("QITS_ONBOARDING_PUBLIC_BASE", platform.url() + "/onboarding");
        env.put("QITS_ONBOARDING_URL", platform.url());
        env.put("GIT_CONFIG_GLOBAL", home.resolve("gitconfig").toString());
        // The healthz probe goes where this names the companion: the fake, here.
        env.put(CompanionProxy.VARIABLE, platform.url());
        platform.answer("GET", "/healthz", "{\"status\":\"ok\",\"peerId\":\"" + PEER_ID + "\"}");
        NetworkAccessTestSeams.quiet(scratch);
    }

    @AfterEach
    void stop() {
        NetworkAccessTestSeams.reset();
        OnboardingCommand.PROMPT = OnboardingCommand.DEFAULT_PROMPT;
        platform.close();
        idp.close();
    }

    private void signIn() throws Exception {
        new SessionFile(home.resolve(".config/qits")).write(new Session(idp.url(), "qits-cli",
                FakeIdp.SECRET + "access-0", T0.plus(Duration.ofMinutes(10)), idp.issueRefreshToken(),
                T0.plus(Duration.ofDays(30))));
    }

    private Result run(String... args) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        CliContext context = new CliContext(Map.copyOf(env), InputStream.nullInputStream(),
                new PrintStream(out, true, StandardCharsets.UTF_8), new PrintStream(err, true, StandardCharsets.UTF_8),
                time, time, TokenClient::new, s -> { });
        int exit = TestCli.execute(context, args);
        Result result = new Result(exit, out.toString(StandardCharsets.UTF_8), err.toString(StandardCharsets.UTF_8));
        assertThat(result.out() + result.err()).doesNotContain(FakeIdp.SECRET);
        return result;
    }

    private Result join(String... more) {
        List<String> args = new ArrayList<>(List.of("onboarding", "--name", "laptop", "--companion-image", REF));
        args.addAll(List.of(more));
        Result result = run(args.toArray(String[]::new));
        assertThat(result.out() + result.err()).as("the token is never shown").doesNotContain(TOKEN);
        return result;
    }

    private List<List<String>> dockerCalls() throws Exception {
        if (!Files.exists(log)) {
            return List.of();
        }
        return Files.readAllLines(log).stream().map(l -> Arrays.asList(l.split("\t"))).toList();
    }

    private static List<String> args(Object... parts) {
        List<String> all = new ArrayList<>();
        for (Object part : parts) {
            if (part instanceof List<?> list) {
                list.forEach(p -> all.add((String) p));
            } else {
                all.add((String) part);
            }
        }
        return all;
    }

    private Path accessJson() {
        return home.resolve(".config/qits/access.json");
    }

    @Test
    void joinRedeemsWithTheCompanionsKeyAndBringsTheCompanionUpWithNoSignIn() throws Exception {
        env.put("QITS_ONBOARDING_TOKEN", TOKEN);
        platform.answer("POST", "/onboarding/redeem", 201, REDEEMED);

        Result result = join();

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(dockerCalls()).containsExactly(
                List.of("version"),
                List.of("image", "inspect", REF),
                List.of("volume", "create", "qits-network-access-companion"),
                args("run", "--rm", AS_COMPANION, "keygen"),
                args("run", "--rm", "-i", AS_COMPANION, "configure"),
                List.of("rm", "-f", "qits-network-access-companion"),
                args("run", "-d", "--name", "qits-network-access-companion", "--restart", "unless-stopped",
                        "-p", "127.0.0.1:47813:47813", "-e", "QITS_COMPANION_LINK_MTU=1380", AS_COMPANION, "run"));
        FakePlatform.Request redeem = platform.requests("POST", "/onboarding/redeem").getFirst();
        assertThat(redeem.authorization()).as("the redeem carries no bearer").isNull();
        assertThat(JSON.readTree(redeem.body())).isEqualTo(JSON.readTree("""
                {"token":"%s","publicKey":"%s","name":"laptop","client":"qits-cli"}""".formatted(TOKEN, KEY)));
        // The companion's configure takes the tunnel as GET /peers/{id}/tunnel answers it: no kind, no next.
        assertThat(JSON.readTree(stdin.toFile())).isEqualTo(JSON.readTree("""
                {"peerId":"%s","tunnelIp":"100.96.0.10","edge":%s}""".formatted(PEER_ID, EDGE)));
        JsonNode access = JSON.readTree(accessJson().toFile());
        assertThat(access.path("peerId").asText()).isEqualTo(PEER_ID);
        assertThat(access.path("proxy").asText()).isEqualTo(platform.url());
        assertThat(access.path("image").asText()).isEqualTo(IMAGE);
        assertThat(access.path("domain").asText()).isEqualTo("wohlben.eu");
        assertThat(result.out()).contains("peer " + PEER_ID + " (laptop), tunnel IP 100.96.0.10")
                .contains("platform calls now go through the companion")
                .contains("Signed in? Run `qits login --idp-url https://idp.qits.wohlben.eu/idp` now.");
    }

    @Test
    void aRefusedTokenLeavesNothingInstalled() throws Exception {
        env.put("QITS_ONBOARDING_TOKEN", TOKEN);
        platform.answer("POST", "/onboarding/redeem", 403, "{\"error\":\"token-refused\"}");

        Result result = join();

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("The onboarding token was refused (HTTP 403, token-refused)")
                .contains("fresh one");
        assertThat(accessJson()).doesNotExist();
        List<List<String>> calls = dockerCalls();
        assertThat(calls.getLast()).isEqualTo(List.of("volume", "rm", "qits-network-access-companion"));
        assertThat(calls).noneMatch(c -> c.getFirst().equals("run") && c.getLast().equals("configure"));
    }

    @Test
    void aTakenNameAndABusyPlatformSayTheTokenIsUnused() {
        env.put("QITS_ONBOARDING_TOKEN", TOKEN);
        platform.answer("POST", "/onboarding/redeem", 409, "{\"error\":\"name-taken\"}");
        Result taken = join();
        assertThat(taken.exit()).isEqualTo(1);
        assertThat(taken.err()).contains("HTTP 409, name-taken").contains("The token was not used")
                .contains("--name");

        platform.answer("POST", "/onboarding/redeem", 503, "{\"error\":\"try-again\"}", "Retry-After", "5");
        Result busy = join();
        assertThat(busy.exit()).isEqualTo(1);
        assertThat(busy.err()).contains("HTTP 503, try-again").contains("The token was not used")
                .contains("try again in 5 s");

        platform.answer("POST", "/onboarding/redeem", 400,
                "{\"error\":\"bad-request\",\"detail\":\"name must be a DNS label\"}");
        Result bad = join();
        assertThat(bad.exit()).isEqualTo(1);
        assertThat(bad.err()).contains("HTTP 400, bad-request): name must be a DNS label");
        assertThat(accessJson()).doesNotExist();
    }

    @Test
    void noDockerFailsBeforeTheTokenIsSpent() throws Exception {
        env.put("QITS_ONBOARDING_TOKEN", TOKEN);
        env.put("FAKE_DOCKER_VERSION_EXIT", "1");

        Result result = join();

        assertThat(result.exit()).isEqualTo(3);
        assertThat(result.err()).contains("Docker does not answer");
        assertThat(platform.requests("POST", "/onboarding/redeem")).isEmpty();
    }

    /** The archive qits-artifacts serves, and its latest.json, on the fake public host. */
    private byte[] publish(byte[] archive, String sha256, long size) {
        platform.answer("GET", "/artifacts/public/companion/latest.json", 200, """
                {"name":"qits-network-access-goservice","image":"%s","version":"2026.1220.100000","reference":"%s",
                 "sha256":"%s","sizeBytes":%d,"url":"%s/artifacts/public/companion/latest"}"""
                .formatted(IMAGE, REF, sha256, size, platform.url()));
        platform.file("/artifacts/public/companion/latest", archive);
        return archive;
    }

    private static String sha256(byte[] bytes) throws Exception {
        return java.util.HexFormat.of().formatHex(java.security.MessageDigest.getInstance("SHA-256").digest(bytes));
    }

    private Result joinPublic() {
        Result result = run("onboarding", "--name", "laptop");
        assertThat(result.out() + result.err()).as("the token is never shown").doesNotContain(TOKEN);
        return result;
    }

    @Test
    void withNothingToAskTheCompanionIsDownloadedFromThePublicHostAndLoaded() throws Exception {
        env.put("QITS_ONBOARDING_TOKEN", TOKEN);
        env.remove("FAKE_DOCKER_IMAGE_PRESENT");
        byte[] archive = "a docker save archive".repeat(1000).getBytes(StandardCharsets.UTF_8);
        publish(archive, sha256(archive), archive.length);
        platform.answer("POST", "/onboarding/redeem", 201, REDEEMED);

        Result result = joinPublic();

        assertThat(result.exit()).as(result.err()).isZero();
        List<List<String>> calls = dockerCalls();
        assertThat(calls.subList(0, 2)).containsExactly(List.of("version"), List.of("image", "inspect", REF));
        assertThat(calls.get(2).subList(0, 2)).isEqualTo(List.of("load", "-i"));
        assertThat(calls.get(3)).isEqualTo(List.of("image", "inspect", REF));
        assertThat(calls.subList(4, calls.size())).containsExactly(
                List.of("image", "inspect", REF),
                List.of("volume", "create", "qits-network-access-companion"),
                args("run", "--rm", AS_COMPANION, "keygen"),
                args("run", "--rm", "-i", AS_COMPANION, "configure"),
                List.of("rm", "-f", "qits-network-access-companion"),
                args("run", "-d", "--name", "qits-network-access-companion", "--restart", "unless-stopped",
                        "-p", "127.0.0.1:47813:47813", "-e", "QITS_COMPANION_LINK_MTU=1380", AS_COMPANION, "run"));
        assertThat(Files.readAllBytes(loaded)).as("docker load got the archive as served").isEqualTo(archive);
        try (var left = Files.list(scratch)) {
            assertThat(left).as("the download is deleted").isEmpty();
        }
        assertThat(result.err()).contains("downloading the companion " + REF).contains("100%")
                .contains("loaded into Docker");
        assertThat(platform.requests("POST", "/onboarding/redeem")).hasSize(1);
    }

    @Test
    void aCompanionAlreadyInDockerIsNotDownloaded() throws Exception {
        env.put("QITS_ONBOARDING_TOKEN", TOKEN);
        publish(new byte[] {1, 2, 3}, "0".repeat(64), 3);
        platform.answer("POST", "/onboarding/redeem", 201, REDEEMED);

        Result result = joinPublic();

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(platform.requests("GET", "/artifacts/public/companion/latest.json")).hasSize(1);
        assertThat(platform.requests("GET", "/artifacts/public/companion/latest")).isEmpty();
        assertThat(dockerCalls()).noneMatch(c -> c.getFirst().equals("load"));
    }

    @Test
    void aDownloadThatDoesNotMatchItsSha256IsNeitherLoadedNorRedeemed() throws Exception {
        env.put("QITS_ONBOARDING_TOKEN", TOKEN);
        env.remove("FAKE_DOCKER_IMAGE_PRESENT");
        byte[] archive = "tampered".getBytes(StandardCharsets.UTF_8);
        publish(archive, "a".repeat(64), archive.length);

        Result result = joinPublic();

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("does not match its sha256").contains("the token is still unused");
        assertNothingLoadedNorRedeemed();
    }

    @Test
    void aDownloadOfAnotherSizeIsNeitherLoadedNorRedeemed() throws Exception {
        env.put("QITS_ONBOARDING_TOKEN", TOKEN);
        env.remove("FAKE_DOCKER_IMAGE_PRESENT");
        byte[] archive = "short".getBytes(StandardCharsets.UTF_8);
        publish(archive, sha256(archive), archive.length + 10);
        Result shorter = joinPublic();
        assertThat(shorter.exit()).isEqualTo(1);
        assertThat(shorter.err()).contains("not the announced").contains("the token is still unused");

        publish(archive, sha256(archive), archive.length - 1);
        Result longer = joinPublic();
        assertThat(longer.exit()).isEqualTo(1);
        assertThat(longer.err()).contains("larger than its announced");
        assertNothingLoadedNorRedeemed();
    }

    @Test
    void aLoadThatFailsOrCarriesNoTagStopsBeforeTheRedeem() throws Exception {
        env.put("QITS_ONBOARDING_TOKEN", TOKEN);
        env.remove("FAKE_DOCKER_IMAGE_PRESENT");
        byte[] archive = "archive".getBytes(StandardCharsets.UTF_8);
        publish(archive, sha256(archive), archive.length);

        env.put("FAKE_DOCKER_LOAD_FAILS", "1");
        Result failed = joinPublic();
        assertThat(failed.exit()).isEqualTo(1);
        assertThat(failed.err()).contains("no space left on device").contains("the token is still unused");

        env.remove("FAKE_DOCKER_LOAD_FAILS");
        env.put("FAKE_DOCKER_LOAD_UNTAGGED", "1");
        Result untagged = joinPublic();
        assertThat(untagged.exit()).isEqualTo(1);
        assertThat(untagged.err()).contains("does not find " + REF);

        assertThat(platform.requests("POST", "/onboarding/redeem")).isEmpty();
        assertThat(accessJson()).doesNotExist();
        try (var left = Files.list(scratch)) {
            assertThat(left).as("the download is deleted").isEmpty();
        }
    }

    @Test
    void noPublicCompanionMeansNothingIsRedeemed() throws Exception {
        env.put("QITS_ONBOARDING_TOKEN", TOKEN);

        Result result = joinPublic();

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("/artifacts/public/companion/latest.json answered HTTP 404")
                .contains("the token is still unused");
        assertThat(platform.requests("POST", "/onboarding/redeem")).isEmpty();
        assertThat(dockerCalls()).containsExactly(List.of("version"));
    }

    private void assertNothingLoadedNorRedeemed() throws Exception {
        assertThat(dockerCalls()).noneMatch(c -> c.getFirst().equals("load"));
        assertThat(platform.requests("POST", "/onboarding/redeem")).isEmpty();
        assertThat(accessJson()).doesNotExist();
        try (var left = Files.list(scratch)) {
            assertThat(left).as("the download is deleted").isEmpty();
        }
    }

    @Test
    void anImageThatIsNotThereFailsBeforeTheRedeem() throws Exception {
        env.put("QITS_ONBOARDING_TOKEN", TOKEN);
        env.remove("FAKE_DOCKER_IMAGE_PRESENT");

        Result result = join();

        assertThat(result.exit()).isEqualTo(1);
        assertThat(platform.requests("POST", "/onboarding/redeem")).isEmpty();
        assertThat(accessJson()).doesNotExist();
    }

    @Test
    void aTargetTokenAndNoTokenAreRefusedWithoutTouchingAnything() throws Exception {
        env.put("QITS_ONBOARDING_TOKEN", TOKEN.replace("qits_onb_d_", "qits_onb_t_"));
        Result target = join();
        assertThat(target.exit()).isEqualTo(2);
        assertThat(target.err()).contains("a target joins with its install line");

        env.remove("QITS_ONBOARDING_TOKEN");
        Result none = join();
        assertThat(none.exit()).isEqualTo(2);
        assertThat(none.err()).contains("No onboarding token");

        env.put("QITS_ONBOARDING_TOKEN", "qits_onb_d_short");
        Result notOne = join();
        assertThat(notOne.exit()).isEqualTo(2);
        assertThat(notOne.err()).contains("not an onboarding token").doesNotContain("qits_onb_d_short");

        assertThat(dockerCalls()).isEmpty();
        assertThat(platform.requests("POST", "/onboarding/redeem")).isEmpty();
    }

    @Test
    void theTokenFlagWinsAndTheEnvironmentNeedsNoFlag() {
        platform.answer("POST", "/onboarding/redeem", 201, REDEEMED);
        Result result = join("--token", TOKEN);
        assertThat(result.exit()).as(result.err()).isZero();
    }

    @Test
    void aJoinedWorkstationIsNotJoinedTwice() throws Exception {
        env.put("QITS_ONBOARDING_TOKEN", TOKEN);
        Files.createDirectories(accessJson().getParent());
        Files.writeString(accessJson(), "{\"peerId\":\"" + PEER_ID + "\",\"image\":\"x\",\"version\":\"y\"}");

        Result result = join();

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("has joined already").contains("The token was not used");
        assertThat(dockerCalls()).isEmpty();
    }

    @Test
    void noPublicAddressNamesTheFlag() {
        env.put("QITS_ONBOARDING_TOKEN", TOKEN);
        env.remove("QITS_ONBOARDING_PUBLIC_BASE");
        Result result = join();
        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("--public-url");
    }

    @Test
    void mintPrintsTheTokenItsPageAndItsLineOnStdoutOnce() throws Exception {
        signIn();
        platform.answer("POST", "/onboarding/api/tokens", 201, """
                {"id":"t-1","kind":"DEVICE","label":"laptop","state":"ACTIVE","expiresAt":"2026-12-21T10:00:00Z",
                 "token":"%s","pageUrl":"https://public.qits.wohlben.eu/onboarding/#t=%s",
                 "redeemUrl":"https://public.qits.wohlben.eu/onboarding/redeem",
                 "line":"curl -fsSL https://public.qits.wohlben.eu/onboarding | sh"}""".formatted(TOKEN, TOKEN));

        Result result = run("onboarding", "tokens", "mint", "--kind", "device", "--label", "laptop", "--ttl", "24h");

        assertThat(result.exit()).as(result.err()).isZero();
        FakePlatform.Request minted = platform.requests("POST", "/onboarding/api/tokens").getFirst();
        assertThat(JSON.readTree(minted.body())).isEqualTo(JSON.readTree(
                "{\"kind\":\"DEVICE\",\"label\":\"laptop\",\"ttl\":\"24h\"}"));
        assertThat(minted.authorization()).startsWith("Bearer " + FakeIdp.SECRET);
        assertThat(result.out()).contains("token    " + TOKEN).contains("#t=" + TOKEN)
                .contains("curl -fsSL https://public.qits.wohlben.eu/onboarding | sh");
        assertThat(result.err()).doesNotContain(TOKEN).contains("t-1");
    }

    @Test
    void mintChecksATargetHasItsTarget() throws Exception {
        signIn();
        Result result = run("onboarding", "tokens", "mint", "--kind", "target", "--label", "lab");
        assertThat(result.exit()).isEqualTo(2);
        assertThat(platform.requests("POST", "/onboarding/api/tokens")).isEmpty();
    }

    @Test
    void listRevokeAndAuditReadTheService() throws Exception {
        signIn();
        platform.answer("GET", "/onboarding/api/tokens", """
                {"tokens":[{"id":"t-1","kind":"DEVICE","label":"laptop","state":"ACTIVE","mintedBy":"jan",
                 "mintedAt":"2026-12-20T09:00:00Z","expiresAt":"2026-12-21T09:00:00Z","redeemedAt":null,
                 "peerId":null,"peerName":null}]}""");
        Result list = run("onboarding", "tokens", "list", "--state", "active", "--kind", "device");
        assertThat(list.exit()).as(list.err()).isZero();
        assertThat(list.out()).contains("ID").contains("laptop").contains("ACTIVE").contains("jan");
        assertThat(platform.requests("GET", "/onboarding/api/tokens").getFirst().query())
                .isEqualTo("state=ACTIVE&kind=DEVICE");

        platform.answer("DELETE", "/onboarding/api/tokens/t-1", 409,
                "{\"error\":\"not-active\",\"detail\":\"only an ACTIVE token can be revoked\"}");
        Result revoke = run("onboarding", "tokens", "revoke", "t-1");
        assertThat(revoke.exit()).isEqualTo(1);
        assertThat(revoke.err()).contains("Onboarding token t-1 is not active");

        platform.answer("GET", "/onboarding/api/audit", """
                {"entries":[{"id":"a-1","at":"2026-12-20T09:00:00Z","actor":"jan","roles":["qits:admin"],
                 "operation":"MINT","tokenId":"t-1","tokenHint":"ab3ea7a5b0cc","kind":"DEVICE","outcome":"OK",
                 "reason":null,"peerId":null,"detail":null}]}""");
        Result audit = run("onboarding", "audit", "--token-id", "t-1", "-o", "json");
        assertThat(audit.exit()).as(audit.err()).isZero();
        assertThat(JSON.readTree(audit.out()).path("entries").get(0).path("operation").asText()).isEqualTo("MINT");
        assertThat(platform.requests("GET", "/onboarding/api/audit").getFirst().query()).isEqualTo("tokenId=t-1");
    }
}
