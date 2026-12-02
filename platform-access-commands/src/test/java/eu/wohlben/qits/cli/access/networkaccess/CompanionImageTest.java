package eu.wohlben.qits.cli.access.networkaccess;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.TestCompanion;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.io.ByteArrayOutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.Arrays;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Optional;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/**
 * The companion's image fetched over the registry API (qits-2810), against {@link FakeRegistry}:
 * the platform picked from the index, every blob checked as it streams, the token challenge
 * answered once with the session's bearer, and an archive {@code docker load} reads.
 */
class CompanionImageTest {

    private static final String IMAGE = "registry.qits.example.test/" + FakeRegistry.REPOSITORY;
    private static final String VERSION = "2026.1202.1";
    private static final String REF = IMAGE + ":" + VERSION;
    private static final String SESSION = "session-access-token";
    private static final ObjectMapper JSON = new ObjectMapper();

    @TempDir
    Path scratch;

    private FakeRegistry registry;
    private final ByteArrayOutputStream err = new ByteArrayOutputStream();

    @BeforeEach
    void start() throws Exception {
        registry = new FakeRegistry();
    }

    @AfterEach
    void stop() {
        registry.close();
    }

    private CompanionImage image() {
        return new CompanionImage(registry.registry("http://127.0.0.1:47813"), SESSION,
                new PrintStream(err, true, StandardCharsets.UTF_8));
    }

    @Test
    void theImageForTheDaemonsPlatformIsFetchedAndWrittenAsADockerSaveArchive() throws Exception {
        Path tar = image().save(IMAGE, VERSION, "linux/amd64", scratch);

        Map<String, byte[]> entries = untar(tar);
        String config = hex(registry.amd64Config);
        List<String> layers = registry.amd64Layers.stream().map(CompanionImageTest::hex).toList();
        assertThat(JSON.readTree(entries.get("manifest.json"))).isEqualTo(JSON.readTree("""
                [{"Config":"blobs/sha256/%s","RepoTags":["%s"],"Layers":["blobs/sha256/%s","blobs/sha256/%s"]}]"""
                .formatted(config, REF, layers.get(0), layers.get(1))));
        assertThat(JSON.readTree(entries.get("oci-layout")).path("imageLayoutVersion").asText()).isEqualTo("1.0.0");
        JsonNode index = JSON.readTree(entries.get("index.json"));
        JsonNode manifest = index.path("manifests").get(0);
        assertThat(manifest.path("digest").asText()).isEqualTo(registry.amd64Manifest);
        assertThat(manifest.path("mediaType").asText()).isEqualTo("application/vnd.oci.image.manifest.v1+json");
        assertThat(manifest.path("annotations").path("org.opencontainers.image.ref.name").asText()).isEqualTo(VERSION);
        assertThat(manifest.path("annotations").path("io.containerd.image.name").asText()).isEqualTo(REF);
        for (String digest : List.of(registry.amd64Manifest, registry.amd64Config, registry.amd64Layers.get(0),
                registry.amd64Layers.get(1))) {
            assertThat(entries.get("blobs/sha256/" + hex(digest))).as(digest).isEqualTo(registry.blobs.get(digest));
        }
        // The arm64 image is never fetched.
        assertThat(registry.requests).noneMatch(r -> r.path().contains(hex(registry.arm64Manifest)));
        assertThat(err.toString(StandardCharsets.UTF_8)).isEqualTo("fetching " + REF
                + " through the companion at http://127.0.0.1:47813: 2 layers, 0.2 MB" + System.lineSeparator());
    }

    @Test
    void theManifestRequestsAcceptIndexesAndManifestsAndCarryTheSessionsBearer() throws Exception {
        image().save(IMAGE, VERSION, "linux/amd64", scratch);

        FakeRegistry.Seen first = registry.requests.getFirst();
        assertThat(first.path()).isEqualTo("/v2/" + FakeRegistry.REPOSITORY + "/manifests/" + VERSION);
        assertThat(first.accept()).contains("application/vnd.oci.image.index.v1+json",
                "application/vnd.docker.distribution.manifest.list.v2+json",
                "application/vnd.oci.image.manifest.v1+json",
                "application/vnd.docker.distribution.manifest.v2+json");
        assertThat(registry.requests).allSatisfy(r -> assertThat(r.authorization()).isEqualTo("Bearer " + SESSION));
    }

    @Test
    void anArm64DaemonGetsTheV8Image() throws Exception {
        image().save(IMAGE, VERSION, "linux/arm64", scratch);

        assertThat(registry.requests).anyMatch(r -> r.path().endsWith("/manifests/" + registry.arm64Manifest));
        assertThat(registry.requests).noneMatch(r -> r.path().endsWith("/manifests/" + registry.amd64Manifest));
    }

    @Test
    void aPlatformTheIndexDoesNotOfferFailsNamingWhatItOffers() {
        assertThatThrownBy(() -> image().save(IMAGE, VERSION, "linux/s390x", scratch))
                .isInstanceOf(CliFailure.class)
                .hasMessageContaining("linux/amd64, linux/arm64/v8")
                .hasMessageContaining("this Docker's linux/s390x")
                .hasMessageNotContaining("unknown");
    }

    @Test
    void aBlobThatArrivesWithOtherBytesIsRefusedNamingItsDigest() {
        registry.corrupt = registry.amd64Layers.get(0);

        assertThatThrownBy(() -> image().save(IMAGE, VERSION, "linux/amd64", scratch))
                .isInstanceOf(CliFailure.class)
                .hasMessageContaining("Blob " + registry.amd64Layers.get(0))
                .hasMessageContaining("refused");
        assertThat(scratch.resolve("image.tar")).doesNotExist();
    }

    @Test
    void aTokenChallengeIsAnsweredOnceWithTheSessionsBearerAndTheRequestRetried() throws Exception {
        registry.sessionBearer = SESSION;

        image().save(IMAGE, VERSION, "linux/amd64", scratch);

        List<FakeRegistry.Seen> tokens = registry.requests("/token");
        assertThat(tokens).hasSize(1);
        assertThat(tokens.getFirst().authorization()).isEqualTo("Bearer " + SESSION);
        assertThat(tokens.getFirst().path()).contains("service=registry")
                .contains("scope=repository%3A" + FakeRegistry.REPOSITORY.replace("/", "%2F") + "%3Apull");
        List<FakeRegistry.Seen> manifests = registry.requests("/v2/" + FakeRegistry.REPOSITORY + "/manifests/");
        assertThat(manifests.get(0).authorization()).isEqualTo("Bearer " + SESSION);
        assertThat(manifests.get(1).authorization()).isEqualTo("Bearer " + FakeRegistry.REGISTRY_TOKEN);
        assertThat(registry.requests("/v2/" + FakeRegistry.REPOSITORY + "/blobs/"))
                .allSatisfy(r -> assertThat(r.authorization()).isEqualTo("Bearer " + FakeRegistry.REGISTRY_TOKEN));
    }

    @Test
    void aRealmThatRefusesTheSessionIsTheRegistryRefusing() {
        registry.sessionBearer = SESSION;
        registry.tokenRefused = true;

        assertThatThrownBy(() -> image().save(IMAGE, VERSION, "linux/amd64", scratch))
                .isInstanceOf(CliFailure.class)
                .hasMessageContaining("The registry refused " + REF + " to your qits session (HTTP 403)")
                .hasMessageContaining("qits login")
                .satisfies(e -> assertThat(((CliFailure) e).exitCode()).isEqualTo(Docker.NOT_READY));
    }

    @Test
    void aChallengeThatComesBackAfterTheTokenIsTheRegistryRefusing() {
        registry.sessionBearer = SESSION;
        registry.tokenNotEnough = true;

        assertThatThrownBy(() -> image().save(IMAGE, VERSION, "linux/amd64", scratch))
                .isInstanceOf(CliFailure.class)
                .hasMessageContaining("The registry refused " + REF + " to your qits session (HTTP 401)");
        assertThat(registry.requests("/token")).hasSize(1);
        assertThat(registry.requests("/v2/")).hasSize(2);
    }

    @Test
    void aBlobRedirectedToAnotherHostIsFollowedWithoutTheBearer() throws Exception {
        registry.redirectBlobs = true;

        Path tar = image().save(IMAGE, VERSION, "linux/amd64", scratch);

        assertThat(untar(tar)).containsKey("blobs/sha256/" + hex(registry.amd64Layers.get(0)));
        assertThat(registry.requests("/storage/")).hasSize(3)
                .allSatisfy(r -> assertThat(r.authorization()).isNull());
    }

    @Test
    void theRouteGoesThroughAnAnsweringCompanionForThePlatformsHostsOnly() {
        TestCompanion.answeringAt(47999, ".qits.example.test");
        try {
            Optional<CompanionImage.Registry> through = CompanionImage.throughCompanion("registry.qits.example.test");
            assertThat(through).isPresent();
            assertThat(through.get().via()).isEqualTo("http://127.0.0.1:47999");
            assertThat(through.get().base().toString()).isEqualTo("https://registry.qits.example.test");
            assertThat(CompanionImage.throughCompanion("registry-1.docker.io")).isEmpty();
        } finally {
            TestCompanion.clear();
        }
    }

    @Test
    void theImageNamesItsHostAndRepository() {
        assertThat(CompanionImage.host(IMAGE)).isEqualTo("registry.qits.example.test");
        assertThat(CompanionImage.repository(IMAGE)).isEqualTo(FakeRegistry.REPOSITORY);
    }

    private static String hex(String digest) {
        return digest.substring("sha256:".length());
    }

    /** The archive's regular files by name, every header's checksum checked: a reader as strict as tar's. */
    static Map<String, byte[]> untar(Path tar) throws Exception {
        byte[] bytes = Files.readAllBytes(tar);
        assertThat(bytes.length % 512).isZero();
        Map<String, byte[]> files = new LinkedHashMap<>();
        int at = 0;
        while (true) {
            byte[] header = Arrays.copyOfRange(bytes, at, at + 512);
            if (isZero(header)) {
                assertThat(isZero(Arrays.copyOfRange(bytes, at + 512, at + 1024))).isTrue();
                return files;
            }
            assertThat(new String(header, 257, 5, StandardCharsets.US_ASCII)).isEqualTo("ustar");
            long sum = 0;
            for (int i = 0; i < 512; i++) {
                sum += i >= 148 && i < 156 ? ' ' : header[i] & 0xff;
            }
            assertThat(Long.parseLong(new String(header, 148, 6, StandardCharsets.US_ASCII), 8)).isEqualTo(sum);
            String name = new String(header, 0, 100, StandardCharsets.UTF_8).replace("\0", "");
            int size = Integer.parseInt(new String(header, 124, 11, StandardCharsets.US_ASCII), 8);
            at += 512;
            if (header[156] == '0') {
                files.put(name, Arrays.copyOfRange(bytes, at, at + size));
            }
            at += (size + 511) / 512 * 512;
        }
    }

    private static boolean isZero(byte[] block) {
        for (byte b : block) {
            if (b != 0) {
                return false;
            }
        }
        return true;
    }
}
