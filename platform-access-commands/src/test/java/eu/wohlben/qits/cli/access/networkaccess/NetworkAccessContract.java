package eu.wohlben.qits.cli.access.networkaccess;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.containers.driver.spec.HostRunSpec;
import eu.wohlben.qits.pact.consumer.GoldenMasters.Operation;

import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * <b>What {@code qits network-access} asks qits-network-access, and why</b> (epic qits-1977): the
 * companion's image for {@code up}, the saved peer it may keep, the device it registers, the tunnel
 * it hands the companion, the claim of an older device as a CLI connection (qits-3503), and {@code
 * down --revoke}'s revoke, through {@link NetworkAccessApi},
 * written to {@code pacts/qits-platform-access-monorepo_qits-network-access-service.json}.
 * <p>
 * The tunnel answer is piped to the companion's {@code configure} whole, so its row reads every
 * field the companion validates. The create row sends the recorded body ({@code {"name",
 * "publicKey"}}) through the client.
 */
public final class NetworkAccessContract {

    /** A private edge that announced itself: the companion, and a device to register. */
    static final String EDGE = "an announced private edge";
    /** A DEVICE peer of the operator, with its tunnel behind that edge. */
    static final String DEVICE = "a device peer behind an announced private edge";
    /** The same edge, where `up` registers its companion as a CLI connection (qits-3503). */
    static final String WORKSTATION = "a workstation to connect behind an announced private edge";

    private static final CliPact BASE = CliPact.of("qits-network-access-service", "qits-network-access");

    /**
     * What `up` and `status` read of a peer: whether to keep it, whether to claim it, whether its
     * config is current, and what to print.
     */
    static final List<String> PEER = List.of("id", "name", "publicKey", "tunnelIp", "status", "management",
            "configCurrent");

    @FunctionalInterface
    interface Call {
        void run(NetworkAccessApi api, Map<String, String> params, Operation recorded) throws Exception;
    }

    private static CliRow.Call api(Call call) {
        return (url, recorded) -> call.run(new NetworkAccessApi(new PlatformClient(Reached.CREDENTIAL), url),
                recorded.params(), recorded);
    }

    private static final Call COMPANION = (api, params, recorded) -> {
        NetworkAccessCommand.Companion companion = NetworkAccessCommand.Companion.of(api.companion());
        assertThat(companion.reference()).contains(":");
        // Through the driver's belts, as `up` renders it: the answer must be a companion it will run.
        assertThat(NetworkAccessCommand.companionRun("docker", HostRunSpec.removed(companion.reference()),
                companion, "keygen"))
                .containsSubsequence("--user", companion.user(), "--entrypoint", companion.entrypoint());
    };

    private static final Call PEER_READ = (api, params, recorded) -> {
        JsonNode peer = api.peer(params.get("peerId"));
        assertThat(peer.path("status").asText()).isEqualTo("ACTIVE");
        assertThat(peer.path("publicKey").asText()).hasSize(44);
    };

    private static final Call CREATE = (api, params, recorded) -> {
        JsonNode sent = CliRow.exampleBody(recorded);
        assertThat(sent.path("management").asText()).isEqualTo(NetworkAccessCommand.CLI);
        JsonNode peer = api.createPeer(sent.path("name").asText(), sent.path("publicKey").asText(),
                NetworkAccessCommand.CLI);
        assertThat(peer.path("id").asText()).isNotBlank();
        // network-access answers a qits client's peer as CLIENT since qits-2749, CLI before it.
        assertThat(peer.path("management").asText()).isIn(NetworkAccessCommand.CLI, NetworkAccessCommand.CLIENT);
    };

    private static final Call CLAIM = (api, params, recorded) ->
            assertThat(api.claimPeer(params.get("peerId")).path("management").asText())
                    .isIn(NetworkAccessCommand.CLI, NetworkAccessCommand.CLIENT);

    private static final Call TUNNEL = (api, params, recorded) -> {
        JsonNode tunnel = api.peerTunnel(params.get("peerId"));
        assertThat(tunnel.path("peerId").asText()).isEqualTo(params.get("peerId"));
        assertThat(tunnel.path("edge").path("listenPort").asInt()).isPositive();
    };

    private static final Call REVOKE = (api, params, recorded) ->
            assertThat(api.revokePeer(params.get("peerId")).path("status").asText()).isEqualTo("REVOKED");

    /** A target joined to the private network, for {@code nodes} (qits-3091). */
    static final String NODE = "a joined node";

    private static final Call PEERS = (api, params, recorded) ->
            assertThat(api.peers()).isNotEmpty().allSatisfy(p -> {
                assertThat(p.path("id").asText()).isNotBlank();
                assertThat(p.path("status").asText()).isNotBlank();
            });

    private static final Call NODES = (api, params, recorded) ->
            assertThat(api.nodes()).isNotEmpty().allSatisfy(n -> {
                assertThat(n.path("name").asText()).isNotBlank();
                assertThat(n.path("peer").path("tunnelIp").asText()).isNotBlank();
            });

    private static final Call EDGE_READ = (api, params, recorded) ->
            assertThat(api.privateEdge().path("listenPort").asInt()).isPositive();

    // A config is text/plain, which the provider records as a JSON string and qits-pact-consumer binds
    // only JSON bodies: these two rows hold the door and its status, not the text the command prints.
    private static final Call CONFIG = (api, params, recorded) -> api.peerConfig(params.get("peerId"));

    private static final Call APP_CONFIG = (api, params, recorded) -> api.peerAppConfig(params.get("peerId"));

    /** A device peer behind qits-gateway: the state whose delete removes the gateway's row (qits-3259). */
    static final String GATEWAY = "a device peer behind a gateway that routes the overlay";

    private static final Call DELETE_EDGE = (api, params, recorded) -> api.deletePrivateEdge("qits-gateway");

    static final List<CliRow> ROWS = List.of(
            row("qits network-access up", EDGE, "getCompanion", "companion", COMPANION)
                    .consumes(BASE.held(EDGE, "getCompanion", List.of("image", "version", "entrypoint", "user")))
                    .request("GET /network-access/api/companion"),
            row("qits network-access up", DEVICE, "getPeer", "peer", PEER_READ)
                    .consumes(BASE.held(DEVICE, "getPeer", PEER))
                    .request("GET /network-access/api/peers/{peerId}"),
            row("qits network-access up", WORKSTATION, "createPeer", "createPeer", CREATE)
                    .consumes(BASE.held(WORKSTATION, "createPeer", PEER))
                    .request("POST /network-access/api/peers"),
            row("qits network-access up", DEVICE, "claimPeer", "claimPeer", CLAIM)
                    .consumes(BASE.held(DEVICE, "claimPeer", PEER))
                    .request("POST /network-access/api/peers/{peerId}/claim"),
            row("qits network-access up", DEVICE, "getPeerTunnel", "peerTunnel", TUNNEL)
                    .consumes(BASE.held(DEVICE, "getPeerTunnel", List.of("peerId", "tunnelIp",
                            "edge.publicKey", "edge.publicAddress", "edge.listenPort", "edge.dnsAddress",
                            "edge.tunnelCidr", "edge.mtu", "edge.domain")))
                    .request("GET /network-access/api/peers/{peerId}/tunnel"),
            row("qits network-access down", DEVICE, "revokePeer", "revokePeer", REVOKE)
                    .consumes(BASE.held(DEVICE, "revokePeer", List.of("status")))
                    .request("POST /network-access/api/peers/{peerId}/revoke"),
            row("qits network-access peers", DEVICE, "getPeers", "peers", PEERS)
                    .consumes(BASE.held(DEVICE, "getPeers", List.of("[].id", "[].kind", "[].management",
                            "[].name", "[].tunnelIp", "[].ownerUserId", "[].status", "[].configCurrent"))),
            row("qits network-access nodes", NODE, "getNodes", "nodes", NODES)
                    .consumes(BASE.held(NODE, "getNodes", List.of("[].targetId", "[].name", "[].lastJoinedAt",
                            "[].peer.tunnelIp"))),
            row("qits network-access edge", EDGE, "getPrivateEdge", "privateEdge", EDGE_READ)
                    .consumes(BASE.held(EDGE, "getPrivateEdge", List.of("application", "publicAddress",
                            "listenPort", "publicKey", "tunnelAddress", "tunnelCidr", "dnsAddress", "mtu", "domain",
                            "announcedAt"))),
            row("qits network-access config", DEVICE, "getPeerConfig", "peerConfig", CONFIG),
            row("qits network-access config", DEVICE, "getPeerAppConfig", "peerAppConfig", APP_CONFIG),
            row("qits network-access delete-edge", GATEWAY, "deletePrivateEdge", "deletePrivateEdge", DELETE_EDGE)
                    .request("DELETE /network-access/api/private-edges/{application}"));

    public static final CliPact CONTRACT = BASE.client(NetworkAccessApi.class).rows(ROWS);

    private static CliRow row(String command, String state, String operationId, String method, Call call) {
        return CliRow.of(command, state, operationId, "NetworkAccessApi#" + method, api(call));
    }

    private NetworkAccessContract() {
    }
}
