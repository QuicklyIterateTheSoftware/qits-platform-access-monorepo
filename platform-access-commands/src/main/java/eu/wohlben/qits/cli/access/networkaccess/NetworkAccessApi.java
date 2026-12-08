package eu.wohlben.qits.cli.access.networkaccess;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;

/**
 * The qits-network-access doors {@code qits network-access} uses ({@code /network-access/api},
 * epic qits-1977), read as JSON trees like every platform answer. The writes take a person: the
 * service admits {@code qits:admin} and the desk's and system's roles, never an agent.
 * <p>
 * qits-network-access is a private app (qits-2740): a workstation reaches it only through a
 * companion that is already up. So a call nothing answered (refused, timed out, a host that does
 * not resolve; never an HTTP status) says, after its own cause, how to join without one ({@link
 * #UNREACHED}).
 */
public final class NetworkAccessApi {

    /** What a network-access call nothing answered adds to its cause. */
    public static final String UNREACHED = "network-access answers only through the private network; to join "
            + "without it, see the network-access README \"Joining by hand\"";

    private final PlatformClient client;
    private final String base;

    public NetworkAccessApi(PlatformClient client, String base) {
        this.client = client;
        this.base = base;
    }

    /** {@code {image, version, entrypoint, user}}: what the companion runs from, and as whom. */
    public JsonNode companion() throws CliFailure, InterruptedException {
        try {
            return client.get(uri("/network-access/api/companion"));
        } catch (CliFailure failed) {
            throw unreached(failed);
        }
    }

    /** {@code {id, kind, name, publicKey, tunnelIp, status, ...}}; 404 when there is no such peer. */
    public JsonNode peer(String peerId) throws CliFailure, InterruptedException {
        try {
            return client.get(uri("/network-access/api/peers/" + segment(peerId)));
        } catch (CliFailure failed) {
            throw unreached(failed);
        }
    }

    /**
     * The new DEVICE peer, owned by the caller (201), kept by {@code management} ({@code CLI} for the
     * companion). 409 for a key or a name already ACTIVE.
     */
    public JsonNode createPeer(String name, String publicKey, String management)
            throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        body.put("name", name);
        body.put("publicKey", publicKey);
        body.put("management", management);
        try {
            return client.post(uri("/network-access/api/peers"), body);
        } catch (CliFailure failed) {
            throw unreached(failed);
        }
    }

    /** {@code {peerId, tunnelIp, edge:{...}}}: the companion's {@code configure} input, as it is. */
    public JsonNode peerTunnel(String peerId) throws CliFailure, InterruptedException {
        try {
            return client.get(uri("/network-access/api/peers/" + segment(peerId) + "/tunnel"));
        } catch (CliFailure failed) {
            throw unreached(failed);
        }
    }

    /**
     * The caller's device, now a CLI connection (qits-3503); idempotent. 403 for another person's
     * device, 409 for a node or a revoked peer.
     */
    public JsonNode claimPeer(String peerId) throws CliFailure, InterruptedException {
        try {
            return client.post(uri("/network-access/api/peers/" + segment(peerId) + "/claim"));
        } catch (CliFailure failed) {
            throw unreached(failed);
        }
    }

    /** The peer, REVOKED; idempotent on a revoked one. */
    public JsonNode revokePeer(String peerId) throws CliFailure, InterruptedException {
        try {
            return client.post(uri("/network-access/api/peers/" + segment(peerId) + "/revoke"));
        } catch (CliFailure failed) {
            throw unreached(failed);
        }
    }

    /** {@code [{id, kind, name, publicKey, tunnelIp, ownerUserId, status, createdAt, ...}]}: every peer the caller may see. */
    public JsonNode peers() throws CliFailure, InterruptedException {
        try {
            return client.get(uri("/network-access/api/peers"));
        } catch (CliFailure failed) {
            throw unreached(failed);
        }
    }

    /** {@code [{targetId, name, lastJoinedAt, peer:{...}}]}: the execution targets joined to the private network. */
    public JsonNode nodes() throws CliFailure, InterruptedException {
        try {
            return client.get(uri("/network-access/api/nodes"));
        } catch (CliFailure failed) {
            throw unreached(failed);
        }
    }

    /** {@code {application, publicKey, publicAddress, listenPort, tunnelCidr, dnsAddress, mtu, domain, announcedAt}}. */
    public JsonNode privateEdge() throws CliFailure, InterruptedException {
        try {
            return client.get(uri("/network-access/api/private-edge"));
        } catch (CliFailure failed) {
            throw unreached(failed);
        }
    }

    /**
     * Deletes {@code application}'s private edge row (HTTP 204): configs and tunnel answers then
     * render against the row that remains. 404 for no such row, 400 for no DNS label.
     */
    public JsonNode deletePrivateEdge(String application) throws CliFailure, InterruptedException {
        try {
            return client.delete(uri("/network-access/api/private-edges/" + segment(application)));
        } catch (CliFailure failed) {
            throw unreached(failed);
        }
    }

    /**
     * A device peer's WireGuard config as text, for wg-quick on Linux, with {@code <PRIVATE_KEY>} where
     * the device's own key goes: the service never holds it.
     */
    public String peerConfig(String peerId) throws CliFailure, InterruptedException {
        try {
            return client.getText(uri("/network-access/api/peers/" + segment(peerId) + "/config")).body();
        } catch (CliFailure failed) {
            throw unreached(failed);
        }
    }

    /** {@link #peerConfig}'s form for the WireGuard apps (phone, Windows, macOS): plain DNS, no wg-quick hooks. */
    public String peerAppConfig(String peerId) throws CliFailure, InterruptedException {
        try {
            return client.getText(uri("/network-access/api/peers/" + segment(peerId) + "/app-config")).body();
        } catch (CliFailure failed) {
            throw unreached(failed);
        }
    }

    /** The failure with {@link #UNREACHED} after its cause when nothing answered; any other as it is. */
    private static CliFailure unreached(CliFailure failed) {
        if (!PlatformClient.nothingAnswered(failed)) {
            return failed;
        }
        return CliFailure.retryable(failed.getMessage() + System.lineSeparator() + UNREACHED);
    }

    private URI uri(String path) throws CliFailure {
        try {
            URI uri = URI.create(base + path);
            if (uri.getScheme() == null || uri.getHost() == null) {
                throw new IllegalArgumentException("no scheme or host");
            }
            return uri;
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + base + "' is not a usable network-access address.", CliFailure.USAGE);
        }
    }

    private static String segment(String value) {
        return URLEncoder.encode(value.strip(), StandardCharsets.UTF_8).replace("+", "%20");
    }
}
