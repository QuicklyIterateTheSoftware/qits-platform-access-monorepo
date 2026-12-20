package eu.wohlben.qits.cli.access.onboarding;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.CompanionProxy;

import java.io.IOException;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.Arrays;

/**
 * qits-onboarding's public redeem, {@code POST <public base>/redeem} on qits-public ({@code
 * https://public.qits.<domain>/onboarding}, qits-4233). Anonymous: the one-time token in the body is
 * the credential, and the machine redeeming it has no session and no tunnel yet, so it is sent with
 * no Authorization header at all.
 * <p>
 * <b>No message here holds the token.</b> A refusal names the status and the service's {@code
 * error} and {@code detail}, which never echo it; the request body is never quoted.
 */
public final class OnboardingPublicApi {

    /** The program redeeming, as the redeem's {@code client} names this CLI: its peer is kept by a qits client. */
    static final String CLIENT = "qits-cli";

    private static final ObjectMapper JSON = new ObjectMapper();
    private static final Duration CONNECT_TIMEOUT = Duration.ofSeconds(10);
    /** The redeem enrolls the peer at network-access in the same request, so it may take a while. */
    private static final Duration REQUEST_TIMEOUT = Duration.ofSeconds(60);
    private static final int REFUSAL_BODY_LIMIT = 4 * 1024;

    /** The public base with its path prefix: {@code https://public.qits.<domain>/onboarding}. */
    private final String base;

    public OnboardingPublicApi(String base) {
        this.base = base;
    }

    /**
     * {@code {kind, peerId, tunnelIp, edge:{...}, next:{...}}} (201): the token spent on a peer with
     * {@code publicKey} named {@code name}. {@code client} is sent as it is.
     */
    public JsonNode redeem(String token, String publicKey, String name, String client)
            throws CliFailure, InterruptedException {
        URI uri = uri("/redeem");
        ObjectNode body = JSON.createObjectNode();
        body.put("token", token);
        body.put("publicKey", publicKey);
        body.put("name", name);
        if (client != null) {
            body.put("client", client);
        }
        String json;
        try {
            json = JSON.writeValueAsString(body);
        } catch (JsonProcessingException impossible) {
            throw new CliFailure("cannot write the request body", CliFailure.FAILED);
        }
        HttpRequest request = HttpRequest.newBuilder(uri)
                .timeout(REQUEST_TIMEOUT)
                .header("Content-Type", "application/json")
                .header("Accept", "application/json")
                .POST(HttpRequest.BodyPublishers.ofString(json, StandardCharsets.UTF_8))
                .build();
        HttpResponse<byte[]> response;
        try (HttpClient http = HttpClient.newBuilder()
                .version(HttpClient.Version.HTTP_1_1)
                .connectTimeout(CONNECT_TIMEOUT)
                .proxy(CompanionProxy.selector())
                .build()) {
            response = http.send(request, HttpResponse.BodyHandlers.ofByteArray());
        } catch (IOException e) {
            throw CliFailure.retryable("Cannot reach " + uri + ": " + e.getClass().getSimpleName()
                    + ". Nothing was redeemed: the token is still unused.");
        }
        int status = response.statusCode();
        if (status < 200 || status >= 300) {
            throw refused(uri, status, response.headers().firstValue("Retry-After").orElse(""), response.body());
        }
        JsonNode answer;
        try {
            answer = JSON.readTree(response.body());
        } catch (IOException notJson) {
            answer = null;
        }
        if (answer == null || !answer.isObject() || answer.path("peerId").asText("").isBlank()
                || !answer.path("edge").isObject()) {
            throw new CliFailure("The redeem answered HTTP " + status + " without a tunnel this command can read "
                    + "(POST " + uri + ").", CliFailure.FAILED);
        }
        return answer;
    }

    /** What each refusal means for the person holding the token: whether it is spent, and what to do. */
    static CliFailure refused(URI uri, int status, String retryAfter, byte[] bytes) {
        String error = said(bytes, "error");
        String detail = said(bytes, "detail");
        return switch (status) {
            case 403 -> CliFailure.refused("The onboarding token was refused (HTTP 403" + named(error) + "): it is "
                    + "unknown, already used, expired or revoked. Ask whoever gave it to you for a fresh one.", status);
            case 409 -> CliFailure.refused("The name, or this companion's key, is already an active device (HTTP 409"
                    + named(error) + "). The token was not used: pass another --name and run this again.", status);
            case 503 -> CliFailure.refused("The platform cannot enroll a device right now (HTTP 503" + named(error)
                    + "): no gateway has reported yet, or a service it needs is down. The token was not used: try "
                    + "again " + (retryAfter.matches("\\d{1,5}") ? "in " + retryAfter + " s" : "in a minute") + ".",
                    status);
            case 400 -> CliFailure.refused("The redeem was refused (HTTP 400" + named(error) + ")"
                    + (detail.isEmpty() ? "" : ": " + detail) + ". The token was not used.", status);
            default -> CliFailure.refused("POST " + uri + " answered HTTP " + status + named(error)
                    + (detail.isEmpty() ? "" : ": " + detail) + ".", status);
        };
    }

    private static String named(String error) {
        return error.isEmpty() ? "" : ", " + error;
    }

    /** One member of a refusal's JSON, one line, terminal-safe; empty when absent or not JSON. */
    private static String said(byte[] bytes, String field) {
        try {
            byte[] head = bytes == null ? new byte[0]
                    : bytes.length <= REFUSAL_BODY_LIMIT ? bytes : Arrays.copyOf(bytes, REFUSAL_BODY_LIMIT);
            JsonNode node = head.length == 0 ? null : JSON.readTree(head);
            if (node == null || !node.isObject() || !node.path(field).isTextual()) {
                return "";
            }
            return SafeText.line(node.path(field).asText()).strip();
        } catch (IOException notJson) {
            return "";
        }
    }

    private URI uri(String path) throws CliFailure {
        try {
            URI uri = URI.create(base + path);
            if (uri.getScheme() == null || uri.getHost() == null) {
                throw new IllegalArgumentException("no scheme or host");
            }
            return uri;
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + base + "' is not a usable onboarding public address.", CliFailure.USAGE);
        }
    }
}
