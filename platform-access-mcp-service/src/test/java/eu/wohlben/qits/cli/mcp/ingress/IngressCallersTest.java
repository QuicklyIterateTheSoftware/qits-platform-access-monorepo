package eu.wohlben.qits.cli.mcp.ingress;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import io.quarkus.test.junit.QuarkusTest;
import io.quarkus.test.junit.TestProfile;
import io.vertx.core.http.HttpMethod;

import org.junit.jupiter.api.Test;

import java.nio.charset.StandardCharsets;
import java.util.Map;

/**
 * The MCP service's callers through the gate (qits-3260), on 8080 (where the private edge proxies)
 * and on 443 (where they land after the cutover). Every caller is an agent container's MCP client
 * ({@code qits-coding-agents}' MCP configuration, the projects daemon's agent containers), which
 * sends one credential, {@code Authorization: Bearer qits_tok_…}:
 *
 * <ul>
 *   <li>Through the edge: the edge has already made it a JWT, which the gate passes as it is.
 *   <li>Directly: the gate introspects the {@code qits_tok_} with this service's own idp client
 *       ({@code resources: idp:client}) and hands the route the JWT, which the tools read their
 *       claims from.
 *   <li>The deployer's probe: {@code /q/health/ready}, with no credential.
 * </ul>
 *
 * <p>An MCP {@code initialize} answered 200 with the server's instructions proves the request
 * reached the MCP route with an identity.
 */
@QuarkusTest
@TestProfile(DirectIngressProfile.class)
class IngressCallersTest extends IngressCallers {

    private static final byte[] INITIALIZE =
            ("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":"
                            + "{\"protocolVersion\":\"2025-06-18\",\"capabilities\":{},"
                            + "\"clientInfo\":{\"name\":\"test\",\"version\":\"1\"}}}")
                    .getBytes(StandardCharsets.UTF_8);

    private static Map<String, String> mcp(Map<String, String> headers) {
        return with(
                with(headers, "Content-Type", "application/json"),
                "Accept",
                "application/json, text/event-stream");
    }

    @Test
    void anAgentsCommissionedTokenIsIntrospectedAndServed() throws Exception {
        stubIntrospection("qits:agent");
        for (boolean ssl : PORTS) {
            Answer answer =
                    send(
                            ssl,
                            HttpMethod.POST,
                            "/mcp",
                            mcp(bearer("qits_tok_agent-0001")),
                            INITIALIZE);
            assertEquals(200, answer.status(), port(ssl) + ": " + answer.text());
            assertTrue(answer.text().contains("\"serverInfo\""), answer.text());
        }
    }

    @Test
    void theEdgesJwtPassesAsItIs() throws Exception {
        for (boolean ssl : PORTS) {
            Answer answer =
                    send(ssl, HttpMethod.POST, "/mcp", mcp(bearer(jwt("qits:agent"))), INITIALIZE);
            assertEquals(200, answer.status(), port(ssl) + ": " + answer.text());
        }
    }

    @Test
    void aDeletedTokenIsRefused() throws Exception {
        for (boolean ssl : PORTS) {
            // No introspection stubbed: idp does not know the token.
            Answer answer =
                    send(
                            ssl,
                            HttpMethod.POST,
                            "/mcp",
                            mcp(bearer("qits_tok_gone-0001")),
                            INITIALIZE);
            assertEquals(401, answer.status(), port(ssl));
        }
    }

    @Test
    void onlyHealthIsAnonymous() throws Exception {
        for (boolean ssl : PORTS) {
            assertEquals(
                    200,
                    send(ssl, HttpMethod.GET, "/q/health/ready", Map.of()).status(),
                    port(ssl));
            assertEquals(
                    401,
                    send(ssl, HttpMethod.POST, "/mcp", mcp(Map.of()), INITIALIZE).status(),
                    port(ssl));
        }
    }

    @Test
    void aTlsRequestForAnotherNameIs421() throws Exception {
        assertEquals(
                421,
                send(
                                true,
                                HttpMethod.GET,
                                "/q/health/ready",
                                Map.of(),
                                null,
                                "mirror.qits.example.test")
                        .status());
    }
}
