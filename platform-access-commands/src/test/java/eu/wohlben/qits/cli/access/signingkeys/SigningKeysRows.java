package eu.wohlben.qits.cli.access.signingkeys;

import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.platform.PlatformClient;

import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * <b>What {@code qits signing-keys} asks qits-release-service</b> (epic qits-2397), rows of {@code
 * release/ReleaseContract}: the three doors {@link SigningKeysApi} calls. The states are the provider's
 * ({@code a generated android signing key}, {@code no signing key}); a pin of
 * the provider's golden masters that does not record them leaves these rows skipped and out of the
 * pact file until a newer pin does, as with {@code ApkRows}. {@code importSigningKey} has no
 * command, so it has no row.
 */
public final class SigningKeysRows {

    static final String STORED = "a generated android signing key";
    static final String NONE = "no signing key";

    public static final Class<?> CLIENT = SigningKeysApi.class;

    public static final String[] DOORS = {"get", "create", "export"};

    private static SigningKeysApi api(String url) {
        return new SigningKeysApi(new PlatformClient(Reached.CREDENTIAL), url);
    }

    public static final List<CliRow> ROWS = List.of(
            CliRow.of("qits signing-keys show", STORED, "getSigningKey", "SigningKeysApi#get", (url, recorded) ->
                            assertThat(api(url).get().path("certificateSha256").asText()).isNotBlank())
                    .consumes("certificateSha256", "source", "createdAt", "createdBy")
                    .request("GET /release/api/signing-keys/android"),
            CliRow.of("qits signing-keys generate", NONE, "createSigningKey", "SigningKeysApi#create", (url, recorded) ->
                            assertThat(api(url).create().path("certificateSha256").asText()).isNotBlank())
                    .consumes("certificateSha256", "source", "createdAt", "createdBy")
                    .request("POST /release/api/signing-keys/android"),
            CliRow.of("qits signing-keys export", STORED, "exportSigningKey", "SigningKeysApi#export", (url, recorded) ->
                            assertThat(api(url).export(CliRow.exampleBody(recorded).path("confirm").asText())
                                    .path("keystore").asText()).isNotBlank())
                    .consumes("keystore", "password", "alias", "certificateSha256")
                    .request("POST /release/api/signing-keys/android/export"));

    private SigningKeysRows() {
    }
}
