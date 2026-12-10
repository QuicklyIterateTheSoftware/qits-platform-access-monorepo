package eu.wohlben.qits.cli.access.dns;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;

import java.net.URI;

/**
 * The qits-dns API ({@code /dns/api}, qits-3268, epic qits-3256), read as JSON trees like every
 * platform answer: the records and the shadow report.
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
     * {@code {zoneMode, zone:{create, set, delete}, at}}; a zone change carries {@code expected} too when it is a known difference.
     */
    public JsonNode shadow() throws CliFailure, InterruptedException {
        return client.get(uri(API + "/shadow"));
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
}
