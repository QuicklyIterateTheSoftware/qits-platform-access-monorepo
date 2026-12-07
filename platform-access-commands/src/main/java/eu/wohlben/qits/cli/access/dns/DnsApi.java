package eu.wohlben.qits.cli.access.dns;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;

/**
 * The qits-dns API ({@code /dns/api}, qits-3268, epic qits-3256), read as JSON trees like every
 * platform answer: the records, the shadow report, and the override of a private name's target.
 * qits-dns is a private app, so a workstation reaches it through the network-access companion, as
 * every call is routed.
 */
public final class DnsApi {

    static final String API = "/dns/api";

    private final PlatformClient client;
    private final String base;

    public DnsApi(PlatformClient client, String base) {
        this.client = client;
        this.base = base;
    }

    /**
     * {@code [{name, fqdn, exposure, environment, application, target, source, answers:{zone, tunnel,
     * overlay}}]}, sorted by name. HTTP 503 until the service has read its projection.
     */
    public JsonNode records() throws CliFailure, InterruptedException {
        return client.get(uri(API + "/records"));
    }

    /**
     * {@code {zoneMode, zone:{create, set, delete}, answers:[{name, view, dns, edge, expected?}], at,
     * answersAt}}; a zone change carries {@code expected} too when it is a known difference.
     */
    public JsonNode shadow() throws CliFailure, InterruptedException {
        return client.get(uri(API + "/shadow"));
    }

    /**
     * Sets the override of an application's private names: {@code {environment?, target, reason}},
     * HTTP 204. {@code environment} is left out when null, which is every environment.
     */
    public JsonNode setTarget(String application, String environment, String target, String reason)
            throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        if (environment != null) {
            body.put("environment", environment);
        }
        body.put("target", target);
        body.put("reason", reason);
        return client.put(uri(targetPath(application)), body);
    }

    /** Clears an override, HTTP 204 also when there was none. A null environment is the every-environment one. */
    public JsonNode clearTarget(String application, String environment) throws CliFailure, InterruptedException {
        String query = environment == null ? "" : "?environment=" + segment(environment);
        return client.delete(uri(targetPath(application) + query));
    }

    private static String targetPath(String application) {
        return API + "/targets/" + segment(application);
    }

    private URI uri(String path) throws CliFailure {
        try {
            URI uri = URI.create(base + path);
            if (uri.getScheme() == null || uri.getHost() == null) {
                throw new IllegalArgumentException("no scheme or host");
            }
            return uri;
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + base + "' is not a usable dns address.", CliFailure.USAGE);
        }
    }

    private static String segment(String value) {
        return URLEncoder.encode(value, StandardCharsets.UTF_8).replace("+", "%20");
    }
}
