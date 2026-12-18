package eu.wohlben.qits.cli.access.artifacts;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.platform.PlatformClient;

import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * <b>What {@code qits artifacts apk} asks qits-artifacts</b> (epic qits-2397), rows of {@code
 * publish/ArtifactsContract}: the store's two lists and one apk, made by {@link ApkStore}. The state
 * is the provider's {@code an apk with two versions}; a pin of the provider's golden masters that
 * does not record it leaves these rows skipped and out of the pact file until a newer pin does.
 */
public final class ApkRows {

    static final String AN_APK = "an apk with two versions";

    public static final Class<?> CLIENT = ApkStore.class;

    public static final String[] DOORS = {"apks", "versions", "download"};

    private static ApkStore store(String url) {
        return new ApkStore(new PlatformClient(Reached.CREDENTIAL), url);
    }

    public static final List<CliRow> ROWS = List.of(
            CliRow.of("qits artifacts apk list", AN_APK, "listApks", "ApkStore#apks", (url, recorded) -> {
                        JsonNode apks = store(url).apks().path("apks");
                        assertThat(apks).isNotEmpty();
                        assertThat(apks.path(0).path("name").asText()).isEqualTo(recorded.params().get("apk"));
                    })
                    .consumes("apks[].name", "apks[].latestVersion", "apks[].latestVersionCode",
                            "apks[].versionCount")
                    .request("GET /artifacts/api/repositories/{repository}/apks"),
            CliRow.of("qits artifacts apk list", AN_APK, "listApkVersions", "ApkStore#versions", (url, recorded) -> {
                        JsonNode versions = store(url).versions(recorded.params().get("apk")).path("versions");
                        assertThat(versions).hasSize(2);
                        assertThat(versions.path(0).path("version").asText()).isEqualTo("2026.2.0");
                    })
                    .consumes("versions[].version", "versions[].versionCode", "versions[].digest",
                            "versions[].sizeBytes", "versions[].certificateSha256", "versions[].publishedAt")
                    .request("GET /artifacts/api/repositories/{repository}/apks/{apk}/versions"),
            CliRow.of("qits artifacts apk download", AN_APK, "getApk", "ApkStore#download", (url, recorded) -> {
                        Path target = Files.createTempFile("pact-apk-", ".apk");
                        target.toFile().deleteOnExit();
                        store(url).download(recorded.params().get("apk"), recorded.params().get("version"), target);
                        // The recording keeps the status, not the bytes: the digest check is ApkCommandTest's.
                        assertThat(target).exists();
                    })
                    .request("GET /artifacts/apk/{apk}/{version}"));

    private ApkRows() {
    }
}
