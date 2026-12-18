package eu.wohlben.qits.cli.access.signingkeys;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;

import java.net.URI;

/**
 * The Android signing key's doors of qits-release-service ({@code getSigningKey}, {@code
 * createSigningKey}, {@code exportSigningKey}; epic qits-2397, qits-4180), read as JSON trees.
 */
public final class SigningKeysApi {

    public static final String ANDROID = "/release/api/signing-keys/android";

    private static final ObjectMapper JSON = new ObjectMapper();

    private final PlatformClient client;
    private final String base;

    public SigningKeysApi(PlatformClient client, String base) {
        this.client = client;
        this.base = base;
    }

    public static SigningKeysApi connect(CliContext context, String releaseUrl)
            throws CliFailure, InterruptedException {
        return new SigningKeysApi(new PlatformClient(context.credential()),
                PlatformUrls.release(releaseUrl, context.env(), context.idpUrl()));
    }

    /** {@code {kind, certificateSha256, source, createdAt, createdBy}}; a 404 when none is stored. */
    public JsonNode get() throws CliFailure, InterruptedException {
        return client.get(uri(ANDROID));
    }

    /** The same shape, for the key just generated. A key is never replaced: a 409 when one is stored. */
    public JsonNode create() throws CliFailure, InterruptedException {
        return client.post(uri(ANDROID));
    }

    /**
     * {@code {keystore (base64), password, alias, certificateSha256}}: the key itself. {@code confirm}
     * must be the stored certificate's SHA-256.
     */
    public JsonNode export(String confirm) throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        body.put("confirm", confirm);
        return client.post(uri(ANDROID + "/export"), body);
    }

    private URI uri(String path) throws CliFailure {
        try {
            return URI.create(base + path);
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + base + "' is not a usable release service address.", CliFailure.USAGE);
        }
    }
}
