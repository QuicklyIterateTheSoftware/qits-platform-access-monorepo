package eu.wohlben.qits.cli.access.networkaccess;

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;

import java.io.IOException;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.URI;
import java.net.http.HttpClient;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.HexFormat;
import java.util.List;
import java.util.Map;
import java.util.Random;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.CopyOnWriteArrayList;

/**
 * An OCI registry in the test's process: one repository with an index offering linux/amd64,
 * linux/arm64/v8 and an attestation manifest, each image a config and two layers. It can challenge
 * for a token at its own {@code /token} realm, redirect blobs to {@code /storage/}, and corrupt a
 * blob, so the checks on what arrives are exercised.
 */
final class FakeRegistry implements AutoCloseable {

    static final String REPOSITORY = "qits/qits-network-access";
    static final String REGISTRY_TOKEN = "registry-token-0";

    record Seen(String method, String path, String authorization, String accept) {
    }

    final List<Seen> requests = new CopyOnWriteArrayList<>();
    final Map<String, byte[]> blobs = new ConcurrentHashMap<>();
    final String amd64Manifest;
    final String arm64Manifest;
    final String amd64Config;
    final List<String> amd64Layers;
    final String index;

    /** The bearer /token takes; null: no challenge, every /v2 request answered to any bearer. */
    volatile String sessionBearer;
    /** A blob digest answered with other bytes of the same size. */
    volatile String corrupt;
    /** Blobs answered by a redirect to /storage/ on another host name instead of directly. */
    volatile boolean redirectBlobs;
    /** /v2 challenges even the token /token handed out. */
    volatile boolean tokenNotEnough;
    /** /token answers 403: the session may not pull. */
    volatile boolean tokenRefused;

    private final HttpServer server;

    FakeRegistry() throws IOException {
        Random random = new Random(42);
        amd64Config = put("{\"architecture\":\"amd64\",\"os\":\"linux\",\"rootfs\":{\"type\":\"layers\"}}"
                .getBytes(StandardCharsets.UTF_8));
        byte[] one = new byte[200_000];
        byte[] two = new byte[3_000];
        random.nextBytes(one);
        random.nextBytes(two);
        amd64Layers = List.of(put(one), put(two));
        amd64Manifest = put(manifest(amd64Config, amd64Layers).getBytes(StandardCharsets.UTF_8));
        String armConfig = put("{\"architecture\":\"arm64\",\"os\":\"linux\"}".getBytes(StandardCharsets.UTF_8));
        byte[] armLayer = new byte[1_000];
        random.nextBytes(armLayer);
        arm64Manifest = put(manifest(armConfig, List.of(put(armLayer))).getBytes(StandardCharsets.UTF_8));
        String attestation = put("{\"schemaVersion\":2}".getBytes(StandardCharsets.UTF_8));
        index = """
                {"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[
                 {"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"%s","size":%d,
                  "platform":{"architecture":"amd64","os":"linux"}},
                 {"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"%s","size":%d,
                  "platform":{"architecture":"arm64","os":"linux","variant":"v8"}},
                 {"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"%s","size":%d,
                  "platform":{"architecture":"unknown","os":"unknown"}}]}"""
                .formatted(amd64Manifest, blobs.get(amd64Manifest).length, arm64Manifest,
                        blobs.get(arm64Manifest).length, attestation, blobs.get(attestation).length);
        server = HttpServer.create(new InetSocketAddress(InetAddress.getLoopbackAddress(), 0), 0);
        server.createContext("/", this::handle);
        server.start();
    }

    private String manifest(String config, List<String> layers) {
        StringBuilder entries = new StringBuilder();
        for (String layer : layers) {
            entries.append(entries.isEmpty() ? "" : ",").append("{\"mediaType\":\"application/vnd.oci.image.layer.v1.tar+gzip\","
                    + "\"digest\":\"").append(layer).append("\",\"size\":").append(blobs.get(layer).length).append('}');
        }
        return "{\"schemaVersion\":2,\"mediaType\":\"application/vnd.oci.image.manifest.v1+json\",\"config\":{"
                + "\"mediaType\":\"application/vnd.oci.image.config.v1+json\",\"digest\":\"" + config + "\",\"size\":"
                + blobs.get(config).length + "},\"layers\":[" + entries + "]}";
    }

    private String put(byte[] bytes) {
        try {
            String digest = "sha256:" + HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(bytes));
            blobs.put(digest, bytes);
            return digest;
        } catch (Exception e) {
            throw new IllegalStateException(e);
        }
    }

    String url() {
        return "http://127.0.0.1:" + server.getAddress().getPort();
    }

    /** The registry as {@code up} would reach it through a companion at {@code via}. */
    CompanionImage.Registry registry(String via) {
        return new CompanionImage.Registry(HttpClient.newBuilder().followRedirects(HttpClient.Redirect.NEVER).build(),
                URI.create(url()), via);
    }

    List<Seen> requests(String pathPrefix) {
        return requests.stream().filter(r -> r.path().startsWith(pathPrefix)).toList();
    }

    private void handle(HttpExchange exchange) throws IOException {
        try (exchange) {
            String path = exchange.getRequestURI().getPath();
            String authorization = exchange.getRequestHeaders().getFirst("Authorization");
            requests.add(new Seen(exchange.getRequestMethod(), exchange.getRequestURI().toString(), authorization,
                    exchange.getRequestHeaders().getFirst("Accept")));
            if (path.equals("/token")) {
                if (tokenRefused || !("Bearer " + sessionBearer).equals(authorization)) {
                    send(exchange, 403, "application/json", "{\"errors\":[{\"code\":\"DENIED\"}]}".getBytes());
                    return;
                }
                send(exchange, 200, "application/json", ("{\"token\":\"" + REGISTRY_TOKEN + "\"}").getBytes());
                return;
            }
            if (path.startsWith("/storage/")) {
                blob(exchange, path.substring("/storage/".length()));
                return;
            }
            if (sessionBearer != null && (tokenNotEnough || !("Bearer " + REGISTRY_TOKEN).equals(authorization))) {
                exchange.getResponseHeaders().add("WWW-Authenticate", "Bearer realm=\"" + url()
                        + "/token\",service=\"registry\",scope=\"repository:" + REPOSITORY + ":pull\"");
                send(exchange, 401, "application/json", "{\"errors\":[{\"code\":\"UNAUTHORIZED\"}]}".getBytes());
                return;
            }
            String manifests = "/v2/" + REPOSITORY + "/manifests/";
            String blobsPath = "/v2/" + REPOSITORY + "/blobs/";
            if (path.startsWith(manifests)) {
                String reference = path.substring(manifests.length());
                if (reference.startsWith("sha256:") && blobs.containsKey(reference)) {
                    send(exchange, 200, "application/vnd.oci.image.manifest.v1+json", blobs.get(reference));
                } else if (!reference.startsWith("sha256:")) {
                    send(exchange, 200, "application/vnd.oci.image.index.v1+json",
                            index.getBytes(StandardCharsets.UTF_8));
                } else {
                    send(exchange, 404, "application/json", "{}".getBytes());
                }
                return;
            }
            if (path.startsWith(blobsPath)) {
                String digest = path.substring(blobsPath.length());
                if (redirectBlobs) {
                    // Another host name for the same server: the bearer must not follow it there.
                    exchange.getResponseHeaders().add("Location", "http://localhost:"
                            + server.getAddress().getPort() + "/storage/" + digest);
                    send(exchange, 307, "text/plain", new byte[0]);
                    return;
                }
                blob(exchange, digest);
                return;
            }
            send(exchange, 404, "application/json", "{}".getBytes());
        }
    }

    private void blob(HttpExchange exchange, String digest) throws IOException {
        byte[] bytes = blobs.get(digest);
        if (bytes == null) {
            send(exchange, 404, "application/json", "{}".getBytes());
            return;
        }
        if (digest.equals(corrupt)) {
            bytes = bytes.clone();
            bytes[0] ^= 1;
        }
        send(exchange, 200, "application/octet-stream", bytes);
    }

    private static void send(HttpExchange exchange, int status, String type, byte[] body) throws IOException {
        exchange.getResponseHeaders().set("Content-Type", type);
        exchange.sendResponseHeaders(status, body.length == 0 ? -1 : body.length);
        if (body.length > 0) {
            try (OutputStream out = exchange.getResponseBody()) {
                out.write(body);
            }
        }
    }

    @Override
    public void close() {
        server.stop(0);
    }
}
