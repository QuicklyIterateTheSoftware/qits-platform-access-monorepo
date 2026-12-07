package eu.wohlben.qits.cli.access.idp;

import static org.assertj.core.api.Assertions.assertThat;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.pact.consumer.GoldenMasters.Operation;
import eu.wohlben.qits.pact.consumer.Trigger;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.util.List;
import java.util.Map;

/**
 * The idp calls qits-ingress-core's gate makes in the MCP service (qits-3260), once it holds the
 * platform certificate ({@code tls: wildcard}). The MCP service has no session path, so these are
 * the two the gate makes there: a caller's Basic client id and secret spent at {@code POST
 * /idp/token}, and a {@code qits_tok_} introspected with the service's own idp client.
 *
 * <p>Each call is sent as the library's {@code IdpCalls} sends it: a POST with the {@code
 * Authorization} given, {@code Accept: application/json}, and a form body {@code
 * grant_type=client_credentials} (no audience) or a JSON body {@code {"token": …}}. The services
 * that hold a Quarkus test of their own make these rows with {@code IdpCalls} itself ({@code
 * IngressIdpPactTest}, against the same idp golden masters); this module has no Quarkus, so it
 * repeats the request.
 */
public final class IdpGateContract {

    /** The gate in the MCP service, on a request that carries the credential. */
    public static final Trigger GATE =
            Trigger.of("call", "call", "qits-ingress-core's gate").from("qits-platform-access-mcp-service");

    private static final ObjectMapper JSON = new ObjectMapper();

    static final List<CliRow> ROWS = List.of(
            CliRow.framework(GATE, "a service client with the system role", "issueToken", IdpGateContract::grant)
                    .header("Authorization", "{authorization}")
                    .consumes("access_token"),
            CliRow.framework(GATE, "a commissioned token", "introspectToken", IdpGateContract::introspect)
                    .header("Authorization", "{authorization}")
                    .consumes("accessToken", "expiresIn"),
            CliRow.framework(GATE, "a commissioned token that was deleted", "introspectToken",
                            IdpGateContract::refused)
                    .header("Authorization", "{authorization}"));

    private static void grant(String url, Operation recorded) throws Exception {
        HttpResponse<String> answer = post(url, recorded, "application/x-www-form-urlencoded",
                "grant_type=client_credentials");
        assertThat(answer.statusCode()).as(answer.body()).isEqualTo(200);
        assertThat(JSON.readTree(answer.body()).path("access_token").asText()).isNotBlank();
    }

    private static void introspect(String url, Operation recorded) throws Exception {
        HttpResponse<String> answer = post(url, recorded, "application/json", token(recorded.params()));
        assertThat(answer.statusCode()).as(answer.body()).isEqualTo(200);
        JsonNode body = JSON.readTree(answer.body());
        assertThat(body.path("accessToken").asText()).isNotBlank();
        assertThat(body.path("expiresIn").isNumber()).isTrue();
    }

    private static void refused(String url, Operation recorded) throws Exception {
        HttpResponse<String> answer = post(url, recorded, "application/json", token(recorded.params()));
        assertThat(answer.statusCode()).as(answer.body()).isEqualTo(404);
    }

    private static String token(Map<String, String> params) throws Exception {
        return JSON.writeValueAsString(Map.of("token", params.get("token")));
    }

    private static HttpResponse<String> post(String url, Operation recorded, String type, String body)
            throws Exception {
        return HttpClient.newHttpClient().send(
                HttpRequest.newBuilder(URI.create(url + recorded.path()))
                        .header("Authorization", recorded.params().get("authorization"))
                        .header("Content-Type", type)
                        .header("Accept", "application/json")
                        .POST(HttpRequest.BodyPublishers.ofString(body))
                        .build(),
                HttpResponse.BodyHandlers.ofString());
    }

    private IdpGateContract() {
    }
}
