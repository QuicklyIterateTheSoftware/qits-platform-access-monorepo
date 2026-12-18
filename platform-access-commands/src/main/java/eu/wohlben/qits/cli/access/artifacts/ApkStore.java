package eu.wohlben.qits.cli.access.artifacts;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.nio.file.Path;

/**
 * The reads of qits-artifacts' apk store that {@code qits artifacts apk} makes ({@code listApks},
 * {@code listApkVersions}, {@code getApk}), with the command's own credential.
 */
public final class ApkStore {

    private final PlatformClient client;
    private final String root;

    public ApkStore(PlatformClient client, String root) {
        this.client = client;
        this.root = root;
    }

    public JsonNode apks() throws CliFailure, InterruptedException {
        return client.get(uri(root + "/artifacts/api/repositories/" + ApkCommand.REPOSITORY + "/apks"));
    }

    public JsonNode versions(String name) throws CliFailure, InterruptedException {
        return client.get(uri(root + "/artifacts/api/repositories/" + ApkCommand.REPOSITORY + "/apks/" + segment(name)
                + "/versions"));
    }

    public long download(String name, String version, Path target) throws CliFailure, InterruptedException {
        return client.download(uri(root + "/artifacts/apk/" + segment(name) + "/" + segment(version)), target);
    }

    private static String segment(String value) {
        return URLEncoder.encode(value, StandardCharsets.UTF_8);
    }

    private URI uri(String address) throws CliFailure {
        try {
            URI uri = URI.create(address);
            if (uri.getScheme() == null || uri.getHost() == null) {
                throw new IllegalArgumentException("no scheme or host");
            }
            return uri;
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + root + "' is not a usable registry address.", CliFailure.USAGE);
        }
    }
}
