package eu.wohlben.qits.cli.access.onboarding;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;

/**
 * qits-onboarding's private doors ({@code /onboarding/api} on {@code onboarding.qits.<domain>},
 * qits-4233, epic qits-2749), with the caller's bearer, read as JSON trees. Minting and revoking take
 * qits:admin (or qits:system); the list takes qits:agent as well. The public redeem is {@link
 * OnboardingPublicApi}'s: it carries no bearer.
 */
public final class OnboardingApi {

    static final String TOKENS = "/onboarding/api/tokens";
    static final String AUDIT = "/onboarding/api/audit";

    private final PlatformClient client;
    private final String base;

    public OnboardingApi(PlatformClient client, String base) {
        this.client = client;
        this.base = base;
    }

    /**
     * {@code {id, kind, label, state, expiresAt, token, pageUrl, redeemUrl, line}}: a fresh token, in
     * this answer and nowhere else. {@code ttl}, {@code targetId} and {@code ownerUserId} are sent only
     * when given.
     */
    public JsonNode mint(String kind, String label, String ttl, String targetId, String ownerUserId)
            throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        body.put("kind", kind);
        body.put("label", label);
        if (ttl != null) {
            body.put("ttl", ttl);
        }
        if (targetId != null) {
            body.put("targetId", targetId);
        }
        if (ownerUserId != null) {
            body.put("ownerUserId", ownerUserId);
        }
        return client.post(uri(TOKENS), body);
    }

    /** {@code {tokens:[{id, kind, label, state, ownerUserId, targetId, mintedBy, mintedAt, ...}]}}, newest first. */
    public JsonNode tokens(String state, String kind, Integer limit) throws CliFailure, InterruptedException {
        List<String> query = new ArrayList<>();
        add(query, "state", state);
        add(query, "kind", kind);
        add(query, "limit", limit == null ? null : limit.toString());
        return client.get(uri(TOKENS + (query.isEmpty() ? "" : "?" + String.join("&", query))));
    }

    /** The token as it now is, REVOKED. 404 for no such token, 409 {@code not-active} for one not ACTIVE. */
    public JsonNode revoke(String id) throws CliFailure, InterruptedException {
        return client.delete(uri(TOKENS + "/" + segment(id)));
    }

    /** {@code {entries:[{id, at, actor, roles, operation, tokenId, tokenHint, kind, outcome, reason, peerId, detail}]}}, newest first. */
    public JsonNode audit(String tokenId, Integer limit) throws CliFailure, InterruptedException {
        List<String> query = new ArrayList<>();
        add(query, "tokenId", tokenId);
        add(query, "limit", limit == null ? null : limit.toString());
        return client.get(uri(AUDIT + (query.isEmpty() ? "" : "?" + String.join("&", query))));
    }

    private static void add(List<String> query, String name, String value) {
        if (value != null && !value.isBlank()) {
            query.add(name + "=" + segment(value));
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
            throw new CliFailure("'" + base + "' is not a usable onboarding address.", CliFailure.USAGE);
        }
    }

    private static String segment(String value) {
        return URLEncoder.encode(value.strip(), StandardCharsets.UTF_8).replace("+", "%20");
    }
}
