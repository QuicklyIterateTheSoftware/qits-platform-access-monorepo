package eu.wohlben.qits.cli.access.networkaccess;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ArrayNode;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.CompanionProxy;
import eu.wohlben.qits.containers.driver.docker.DockerArgv;

import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.io.PrintStream;
import java.net.InetSocketAddress;
import java.net.Proxy;
import java.net.ProxySelector;
import java.net.URI;
import java.net.URLEncoder;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.net.http.HttpTimeoutException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.PosixFilePermissions;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.time.Duration;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashSet;
import java.util.HexFormat;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Optional;
import java.util.Set;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.FutureTask;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import java.util.stream.Stream;

/**
 * <b>The companion's image, fetched by this CLI through the running companion</b> (qits-2810). The
 * registry is a private app ({@code registry.qits.<domain>} answers on the private edge only,
 * qits-2747), and {@code docker pull} is done by the Docker <em>daemon</em>, which never goes through
 * the companion. So when a companion answers, {@code up} fetches the new image itself, over the
 * registry's HTTP API with an {@code HttpClient} on {@link CompanionProxy}'s selector, writes it as
 * a {@code docker save} archive and hands that to {@code docker load}: the daemon never dials the
 * registry at all.
 * <p>
 * <b>The bearer is the session's.</b> The private registry takes the session's access token on
 * {@code /v2/}; when it answers 401 with a {@code Bearer realm=…} challenge, the realm is asked for
 * a registry token with that same bearer, once. A realm on another host than the registry's is
 * refused rather than handed the session's token, and a redirect to another host is followed
 * without the {@code Authorization} header.
 * <p>
 * <b>Nothing is held in memory but manifests.</b> Each blob is streamed to a file in a private
 * scratch directory, its sha256 and its size checked as it streams; the archive is then written from
 * those files. Layers stay as the registry stored them (compressed): {@code docker load} unpacks
 * them. The archive carries both {@code docker save}'s {@code manifest.json} and an OCI image layout
 * ({@code oci-layout}, {@code index.json}, the manifest among the blobs), so older and newer daemons
 * read it alike.
 * <p>
 * JSON is read as {@link JsonNode}, as {@code Companion.of} does, so the native image needs no
 * reflection for it; and no {@code HttpClient} is built before a call needs one.
 */
final class CompanionImage {

    /** A registry reached over HTTP: the client, the base address ({@code https://<host>}) and the companion it goes through. */
    record Registry(HttpClient client, URI base, String via) {
    }

    /** Where {@code up} reaches the registry for an image host; a test hands its own fake registry. */
    @FunctionalInterface
    interface Route {
        /** The registry for {@code host}, when a companion answers for it; empty means the daemon must pull. */
        Optional<Registry> to(String host);
    }

    /** The real route: through the companion when this process's selector proxies the host, which also means it answers. */
    static final Route COMPANION = CompanionImage::throughCompanion;

    /** The scratch directory's parent: java.io.tmpdir, unless a test names its own. */
    static Path SCRATCH = null;

    static final List<String> ACCEPT = List.of(
            "application/vnd.oci.image.index.v1+json",
            "application/vnd.docker.distribution.manifest.list.v2+json",
            "application/vnd.oci.image.manifest.v1+json",
            "application/vnd.docker.distribution.manifest.v2+json");

    private static final String OCI_INDEX = "application/vnd.oci.image.index.v1+json";
    private static final String OCI_MANIFEST = "application/vnd.oci.image.manifest.v1+json";
    private static final Pattern DIGEST = Pattern.compile("sha256:([0-9a-f]{64})");
    private static final Pattern CHALLENGE_PARAM = Pattern.compile("(\\w+)=\"([^\"]*)\"");
    private static final Duration CONNECT_TIMEOUT = Duration.ofSeconds(15);
    /** A manifest is a page of JSON; anything bigger is not one. */
    private static final int MANIFEST_LIMIT = 4 * 1024 * 1024;
    /** What one ustar header's eleven octal digits can say. */
    private static final long TAR_LIMIT = 077777777777L;
    private static final int MAX_REDIRECTS = 5;
    private static final ObjectMapper JSON = new ObjectMapper();

    private final Registry registry;
    private final String sessionBearer;
    private final PrintStream err;
    /** The bearer every request carries: the session's until a realm hands out a registry token. */
    private String bearer;
    private final Set<String> challengesAnswered = new HashSet<>();

    CompanionImage(Registry registry, String sessionBearer, PrintStream err) {
        this.registry = registry;
        this.sessionBearer = sessionBearer;
        this.bearer = sessionBearer;
        this.err = err;
    }

    /**
     * The registry for {@code host} through the companion: present only when {@link
     * CompanionProxy#selector()} proxies {@code https://<host>/} — a workstation whose access.json (or
     * QITS_NETWORK_ACCESS_PROXY) names a companion that answers a TCP connect, and a host under the
     * platform's domain. The token and in-platform homes never get one.
     */
    static Optional<Registry> throughCompanion(String host) {
        ProxySelector selector = CompanionProxy.selector();
        URI base = URI.create("https://" + host);
        List<Proxy> proxies = selector.select(URI.create("https://" + host + "/"));
        if (proxies.isEmpty() || proxies.getFirst().type() == Proxy.Type.DIRECT) {
            return Optional.empty();
        }
        String via = proxies.getFirst().address() instanceof InetSocketAddress address
                ? "http://" + address.getHostString() + ":" + address.getPort() : String.valueOf(proxies.getFirst().address());
        HttpClient client = HttpClient.newBuilder().connectTimeout(CONNECT_TIMEOUT)
                .followRedirects(HttpClient.Redirect.NEVER).proxy(selector).build();
        return Optional.of(new Registry(client, base, via));
    }

    /** {@code registry.qits.<d>} of {@code registry.qits.<d>/qits/qits-network-access}. */
    static String host(String image) {
        int slash = image.indexOf('/');
        return slash < 0 ? image : image.substring(0, slash);
    }

    /** {@code qits/qits-network-access} of {@code registry.qits.<d>/qits/qits-network-access}. */
    static String repository(String image) {
        int slash = image.indexOf('/');
        return slash < 0 ? image : image.substring(slash + 1);
    }

    /**
     * The whole path: fetch {@code image:version} for the daemon's {@code platform} ({@code os/arch}
     * from {@code docker version}) into a fresh private scratch directory, bounded by {@code within};
     * {@code docker load} the archive; and require {@code docker image inspect} to find it. The
     * scratch directory is deleted whatever happens.
     */
    void load(Docker docker, String image, String version, String platform, Duration within)
            throws CliFailure, InterruptedException {
        String ref = image + ":" + version;
        Path scratch;
        try {
            Path parent = SCRATCH != null ? SCRATCH : Path.of(System.getProperty("java.io.tmpdir"));
            scratch = Files.createTempDirectory(parent, "qits-companion-image-",
                    PosixFilePermissions.asFileAttribute(PosixFilePermissions.fromString("rwx------")));
        } catch (IOException | UnsupportedOperationException e) {
            throw new CliFailure("Cannot make a scratch directory to fetch " + ref + " into: " + e.getMessage(),
                    CliFailure.FAILED);
        }
        try {
            Path archive = bounded(() -> save(image, version, platform, scratch), ref, within);
            List<String> load = DockerArgv.load(docker.bin(),
                    archive.toString());
            Docker.Result loaded = docker.run(load, null, within);
            if (!loaded.ok()) {
                throw new CliFailure("`" + Docker.line(load) + "` failed (exit code " + loaded.exit() + ")"
                        + (loaded.said().isEmpty() ? "" : ": " + SafeText.line(loaded.said())), CliFailure.FAILED);
            }
            List<String> inspect = DockerArgv.imageInspect(docker.bin(), ref);
            if (!docker.run(inspect, null, NetworkAccessCommand.DOCKER_WITHIN).ok()) {
                throw new CliFailure("`docker load` took the archive fetched through the companion, yet `"
                        + Docker.line(inspect) + "` does not find " + ref + ".", CliFailure.FAILED);
            }
        } finally {
            deleteTree(scratch);
        }
    }

    /** One fetch, run on a worker so a stalled read is interrupted at the deadline instead of hanging {@code up}. */
    private static Path bounded(Fetch fetch, String ref, Duration within) throws CliFailure, InterruptedException {
        FutureTask<Path> task = new FutureTask<>(fetch::run);
        Thread worker = new Thread(task, "qits-companion-image");
        worker.setDaemon(true);
        worker.start();
        try {
            return task.get(within.toMillis(), TimeUnit.MILLISECONDS);
        } catch (TimeoutException late) {
            task.cancel(true);
            // Let it notice and close its files before the scratch directory goes.
            worker.join(10_000);
            throw new CliFailure("Fetching " + ref + " through the companion did not finish within "
                    + within.toSeconds() + " s and was stopped.", CliFailure.FAILED);
        } catch (InterruptedException interrupted) {
            task.cancel(true);
            worker.join(10_000);
            throw interrupted;
        } catch (ExecutionException failed) {
            Throwable cause = failed.getCause();
            if (cause instanceof CliFailure failure) {
                throw failure;
            }
            if (cause instanceof InterruptedException interrupted) {
                throw interrupted;
            }
            throw new CliFailure("Fetching " + ref + " through the companion failed: "
                    + SafeText.line(String.valueOf(cause)), CliFailure.FAILED);
        }
    }

    @FunctionalInterface
    private interface Fetch {
        Path run() throws CliFailure, InterruptedException;
    }

    /**
     * {@code image:version} for {@code platform}, fetched into {@code directory} and written as {@code
     * directory/image.tar}, which is returned; the blobs stay beside it under {@code blobs/sha256/}.
     */
    Path save(String image, String version, String platform, Path directory) throws CliFailure, InterruptedException {
        String ref = image + ":" + version;
        String repository = repository(image);
        Manifest top = manifest(repository, version, null, ref);
        Manifest chosen = top;
        if (top.json().has("manifests")) {
            JsonNode entry = choose(top.json().path("manifests"), platform, ref);
            chosen = manifest(repository, entry.path("digest").asText(), entry.path("mediaType").asText(null), ref);
            if (chosen.json().has("manifests")) {
                throw new CliFailure("The registry answered an index inside an index for " + ref + ".", CliFailure.FAILED);
            }
        }
        JsonNode config = chosen.json().path("config");
        JsonNode layers = chosen.json().path("layers");
        if (!config.isObject() || !layers.isArray() || layers.isEmpty()) {
            throw new CliFailure("The registry answered no usable image manifest for " + ref
                    + " (a config and its layers).", CliFailure.FAILED);
        }
        long total = config.path("size").asLong(0);
        for (JsonNode layer : layers) {
            total += layer.path("size").asLong(0);
        }
        err.println("fetching " + ref + " through the companion at " + registry.via() + ": " + layers.size()
                + (layers.size() == 1 ? " layer, " : " layers, ") + megabytes(total));
        err.flush();

        Path blobs = directory.resolve("blobs").resolve("sha256");
        try {
            Files.createDirectories(blobs);
        } catch (IOException e) {
            throw new CliFailure("Cannot write " + blobs + ": " + e.getMessage(), CliFailure.FAILED);
        }
        String configHex = blob(repository, config, blobs, ref);
        List<String> layerHexes = new ArrayList<>();
        for (JsonNode layer : layers) {
            layerHexes.add(blob(repository, layer, blobs, ref));
        }
        String manifestHex = hex(chosen.digest());
        try {
            Files.write(blobs.resolve(manifestHex), chosen.bytes());
        } catch (IOException e) {
            throw new CliFailure("Cannot write " + blobs.resolve(manifestHex) + ": " + e.getMessage(), CliFailure.FAILED);
        }
        return archive(directory, ref, version, chosen, configHex, layerHexes);
    }

    /** A manifest as fetched: its bytes, its sha256 digest, its media type and its JSON. */
    record Manifest(byte[] bytes, String digest, String mediaType, JsonNode json) {
    }

    private Manifest manifest(String repository, String reference, String expectedType, String ref)
            throws CliFailure, InterruptedException {
        URI uri = registry.base().resolve("/v2/" + repository + "/manifests/" + reference);
        HttpResponse<InputStream> response = get(uri, String.join(", ", ACCEPT), ref);
        byte[] bytes;
        try (InputStream body = response.body()) {
            bytes = body.readNBytes(MANIFEST_LIMIT + 1);
        } catch (IOException e) {
            throw transport(uri, e);
        }
        if (bytes.length > MANIFEST_LIMIT) {
            throw new CliFailure("The registry answered a manifest for " + ref + " larger than "
                    + MANIFEST_LIMIT + " bytes.", CliFailure.FAILED);
        }
        String digest = "sha256:" + HexFormat.of().formatHex(sha256().digest(bytes));
        if (reference.startsWith("sha256:") && !reference.equals(digest)) {
            throw new CliFailure("The registry answered manifest " + SafeText.line(reference) + " of " + ref
                    + " with other content (sha256 " + digest + "); refused.", CliFailure.FAILED);
        }
        JsonNode json;
        try {
            json = JSON.readTree(bytes);
        } catch (IOException e) {
            json = null;
        }
        if (json == null || !json.isObject()) {
            throw new CliFailure("The registry answered a manifest for " + ref + " that is not JSON.", CliFailure.FAILED);
        }
        String type = json.path("mediaType").asText("");
        if (type.isEmpty()) {
            type = response.headers().firstValue("Content-Type").map(t -> t.split(";")[0].strip())
                    .orElse(expectedType == null ? "" : expectedType);
        }
        if (type.isEmpty()) {
            type = json.has("manifests") ? OCI_INDEX : OCI_MANIFEST;
        }
        if (json.path("schemaVersion").asInt(0) != 2) {
            throw new CliFailure("The registry answered a manifest for " + ref + " of schema "
                    + json.path("schemaVersion").asText("?") + "; only schema 2 is read.", CliFailure.FAILED);
        }
        return new Manifest(bytes, digest, type, json);
    }

    /**
     * The index entry for the daemon's {@code os/arch}: exactly that pair, and among several the one
     * whose variant is the arch's usual one (arm64: v8, arm: v7) or none. None fits: a failure naming
     * what the index offers.
     */
    static JsonNode choose(JsonNode manifests, String platform, String ref) throws CliFailure {
        String[] parts = platform.strip().toLowerCase(Locale.ROOT).split("/");
        String os = parts.length > 0 ? parts[0] : "";
        String arch = parts.length > 1 ? parts[1] : "";
        String variant = parts.length > 2 ? parts[2] : switch (arch) {
            case "arm64" -> "v8";
            case "arm" -> "v7";
            default -> "";
        };
        List<JsonNode> fitting = new ArrayList<>();
        List<String> offered = new ArrayList<>();
        for (JsonNode entry : manifests) {
            JsonNode p = entry.path("platform");
            String entryOs = p.path("os").asText("");
            String entryArch = p.path("architecture").asText("");
            String entryVariant = p.path("variant").asText("");
            if (entryOs.equals("unknown") || entryOs.isEmpty()) {
                continue;  // attestation manifests, not images
            }
            offered.add(entryOs + "/" + entryArch + (entryVariant.isEmpty() ? "" : "/" + entryVariant));
            if (entryOs.equals(os) && entryArch.equals(arch)) {
                fitting.add(entry);
            }
        }
        if (fitting.isEmpty()) {
            throw new CliFailure("The registry offers " + ref + " for " + (offered.isEmpty() ? "no platform"
                    : SafeText.line(String.join(", ", offered))) + ", none of them this Docker's " + os + "/" + arch
                    + ".", CliFailure.FAILED);
        }
        return fitting.stream()
                .filter(e -> e.path("platform").path("variant").asText("").equals(variant))
                .findFirst()
                .or(() -> fitting.stream().filter(e -> e.path("platform").path("variant").asText("").isEmpty())
                        .findFirst())
                .orElse(fitting.getFirst());
    }

    /** One blob streamed to {@code blobs/<hex>}, its sha256 and size checked on the way; its hex returned. */
    private String blob(String repository, JsonNode descriptor, Path blobs, String ref)
            throws CliFailure, InterruptedException {
        String digest = descriptor.path("digest").asText("");
        long size = descriptor.path("size").asLong(-1);
        Matcher matcher = DIGEST.matcher(digest);
        if (!matcher.matches() || size < 0) {
            throw new CliFailure("The manifest of " + ref + " names a blob this command cannot check: "
                    + SafeText.line(digest) + " (only sha256 with a size).", CliFailure.FAILED);
        }
        if (size > TAR_LIMIT) {
            throw new CliFailure("Blob " + digest + " of " + ref + " is too large to load.", CliFailure.FAILED);
        }
        String hex = matcher.group(1);
        URI uri = registry.base().resolve("/v2/" + repository + "/blobs/" + digest);
        HttpResponse<InputStream> response = get(uri, null, ref);
        MessageDigest sha = sha256();
        long written = 0;
        Path file = blobs.resolve(hex);
        try (InputStream body = response.body(); OutputStream out = Files.newOutputStream(file)) {
            byte[] buffer = new byte[64 * 1024];
            int read;
            while ((read = body.read(buffer)) != -1) {
                if (Thread.currentThread().isInterrupted()) {
                    throw new InterruptedException("interrupted while fetching " + digest);
                }
                written += read;
                if (written > size) {
                    throw new CliFailure("Blob " + digest + " of " + ref + " is larger than the " + size
                            + " bytes its manifest names; refused.", CliFailure.FAILED);
                }
                sha.update(buffer, 0, read);
                out.write(buffer, 0, read);
            }
        } catch (IOException e) {
            if (Thread.currentThread().isInterrupted()) {
                throw new InterruptedException("interrupted while fetching " + digest);
            }
            throw transport(uri, e);
        }
        if (written != size) {
            throw new CliFailure("Blob " + digest + " of " + ref + " is " + written + " bytes, not the " + size
                    + " its manifest names; refused.", CliFailure.FAILED);
        }
        String got = HexFormat.of().formatHex(sha.digest());
        if (!got.equals(hex)) {
            throw new CliFailure("Blob " + digest + " of " + ref + " arrived with sha256:" + got
                    + "; refused.", CliFailure.FAILED);
        }
        return hex;
    }

    /**
     * One GET answered 200: the bearer on the registry's own host, a {@code Bearer} challenge
     * answered once per challenge, redirects followed by hand (without the bearer when they leave the
     * host). 401 or 403 after that is the registry refusing this session.
     */
    private HttpResponse<InputStream> get(URI uri, String accept, String ref) throws CliFailure, InterruptedException {
        URI at = uri;
        for (int hop = 0; hop <= MAX_REDIRECTS; hop++) {
            HttpResponse<InputStream> response = send(at, accept, ref);
            int status = response.statusCode();
            if (status == 401 && sameHost(at)) {
                String challenge = response.headers().firstValue("WWW-Authenticate").orElse("");
                close(response);
                if (challengesAnswered.add(challenge) && answer(challenge, ref)) {
                    hop--;
                    continue;
                }
                throw refused(ref, status);
            }
            if (status == 403) {
                close(response);
                throw refused(ref, status);
            }
            if (status >= 300 && status < 400 && status != 304) {
                Optional<String> location = response.headers().firstValue("Location");
                close(response);
                if (location.isEmpty()) {
                    throw new CliFailure("GET " + at + " answered HTTP " + status + " with no Location.", CliFailure.FAILED);
                }
                at = at.resolve(location.get());
                continue;
            }
            if (status != 200) {
                String excerpt = excerpt(response);
                throw new CliFailure("GET " + at + " answered HTTP " + status
                        + (excerpt.isEmpty() ? "" : ": " + excerpt), CliFailure.FAILED);
            }
            return response;
        }
        throw new CliFailure("GET " + uri + " redirected more than " + MAX_REDIRECTS + " times.", CliFailure.FAILED);
    }

    private HttpResponse<InputStream> send(URI uri, String accept, String ref) throws CliFailure, InterruptedException {
        HttpRequest.Builder request = HttpRequest.newBuilder(uri).GET().header("User-Agent", "qits-network-access");
        if (accept != null) {
            request.header("Accept", accept);
        }
        // The bearer goes to the registry's own host only: a redirect elsewhere (a blob store) gets none.
        if (sameHost(uri) && bearer != null && !bearer.isBlank()) {
            request.header("Authorization", "Bearer " + bearer);
        }
        try {
            return registry.client().send(request.build(), HttpResponse.BodyHandlers.ofInputStream());
        } catch (HttpTimeoutException e) {
            throw new CliFailure("GET " + uri + " timed out fetching " + ref + ".", CliFailure.FAILED);
        } catch (IOException e) {
            throw transport(uri, e);
        }
    }

    /**
     * {@code Bearer realm="…",service="…",scope="…"}: GET the realm with those parameters and the
     * session's bearer, and take {@code token} (or {@code access_token}) as the bearer from now on.
     * False when there is no such challenge to answer.
     */
    private boolean answer(String challenge, String ref) throws CliFailure, InterruptedException {
        if (!challenge.regionMatches(true, 0, "Bearer ", 0, 7)) {
            return false;
        }
        Map<String, String> params = new LinkedHashMap<>();
        Matcher matcher = CHALLENGE_PARAM.matcher(challenge.substring(7));
        while (matcher.find()) {
            params.put(matcher.group(1).toLowerCase(Locale.ROOT), matcher.group(2));
        }
        String realm = params.remove("realm");
        if (realm == null || realm.isBlank()) {
            return false;
        }
        URI realmUri;
        try {
            realmUri = registry.base().resolve(realm);
        } catch (IllegalArgumentException e) {
            return false;
        }
        if (!sameHost(realmUri) || !registry.base().getScheme().equalsIgnoreCase(realmUri.getScheme())) {
            throw new CliFailure("The registry's token realm " + SafeText.line(realm) + " is not on "
                    + registry.base().getHost() + "; your session's token is not sent there.", CliFailure.FAILED);
        }
        StringBuilder query = new StringBuilder();
        params.forEach((name, value) -> {
            if (name.equals("service") || name.equals("scope")) {
                query.append(query.isEmpty() ? "" : "&").append(name).append('=')
                        .append(URLEncoder.encode(value, StandardCharsets.UTF_8));
            }
        });
        URI tokenUri = URI.create(realmUri.toString() + (query.isEmpty() ? ""
                : (realmUri.getRawQuery() == null ? "?" : "&") + query));
        String previous = bearer;
        bearer = sessionBearer;
        HttpResponse<InputStream> response = send(tokenUri, "application/json", ref);
        bearer = previous;
        if (response.statusCode() == 401 || response.statusCode() == 403) {
            close(response);
            throw refused(ref, response.statusCode());
        }
        if (response.statusCode() != 200) {
            String excerpt = excerpt(response);
            throw new CliFailure("The registry's token realm answered HTTP " + response.statusCode()
                    + (excerpt.isEmpty() ? "" : ": " + excerpt), CliFailure.FAILED);
        }
        JsonNode token;
        try (InputStream body = response.body()) {
            token = JSON.readTree(body.readNBytes(MANIFEST_LIMIT));
        } catch (IOException e) {
            throw new CliFailure("The registry's token realm answered no JSON.", CliFailure.FAILED);
        }
        String value = token == null ? "" : token.path("token").asText(token.path("access_token").asText(""));
        if (value.isBlank()) {
            throw new CliFailure("The registry's token realm answered no token.", CliFailure.FAILED);
        }
        bearer = value;
        return true;
    }

    private boolean sameHost(URI uri) {
        return uri.getHost() != null && uri.getHost().equalsIgnoreCase(registry.base().getHost())
                && effectivePort(uri) == effectivePort(registry.base());
    }

    private static int effectivePort(URI uri) {
        if (uri.getPort() != -1) {
            return uri.getPort();
        }
        return "http".equalsIgnoreCase(uri.getScheme()) ? 80 : 443;
    }

    /** What {@code up} fails with when the registry refuses the session: the same advice as a refused pull. */
    static CliFailure refused(String ref, int status) {
        return new CliFailure("The registry refused " + ref + " to your qits session (HTTP " + status
                + "): run `qits login`, then `qits registry-login --configure`, and run `qits network-access up` "
                + "again.", Docker.NOT_READY);
    }

    private static CliFailure transport(URI uri, IOException e) {
        return new CliFailure("GET " + uri + " through the companion failed: " + e.getClass().getSimpleName()
                + (e.getMessage() == null ? "" : ": " + SafeText.line(e.getMessage())), CliFailure.FAILED);
    }

    private static void close(HttpResponse<InputStream> response) {
        try {
            response.body().close();
        } catch (IOException ignored) {
            // Nothing more is read from it.
        }
    }

    private static String excerpt(HttpResponse<InputStream> response) {
        try (InputStream body = response.body()) {
            return SafeText.line(new String(body.readNBytes(300), StandardCharsets.UTF_8).strip());
        } catch (IOException e) {
            return "";
        }
    }

    private static MessageDigest sha256() {
        try {
            return MessageDigest.getInstance("SHA-256");
        } catch (NoSuchAlgorithmException impossible) {
            throw new IllegalStateException(impossible);
        }
    }

    private static String hex(String digest) {
        return digest.substring("sha256:".length());
    }

    static String megabytes(long bytes) {
        return String.format(Locale.ROOT, "%.1f MB", bytes / 1_000_000.0);
    }

    /**
     * {@code directory/image.tar}: {@code docker save}'s {@code manifest.json} (config, the ref as
     * its tag, the layers), the OCI layout's {@code oci-layout} and {@code index.json} (the manifest,
     * annotated with the ref), and every blob under {@code blobs/sha256/}.
     */
    private Path archive(Path directory, String ref, String version, Manifest manifest, String configHex,
                         List<String> layerHexes) throws CliFailure {
        ArrayNode saved = JSON.createArrayNode();
        ObjectNode entry = saved.addObject();
        entry.put("Config", "blobs/sha256/" + configHex);
        entry.putArray("RepoTags").add(ref);
        ArrayNode layers = entry.putArray("Layers");
        layerHexes.forEach(hex -> layers.add("blobs/sha256/" + hex));

        ObjectNode index = JSON.createObjectNode();
        index.put("schemaVersion", 2);
        index.put("mediaType", OCI_INDEX);
        ObjectNode descriptor = index.putArray("manifests").addObject();
        descriptor.put("mediaType", manifest.mediaType());
        descriptor.put("digest", manifest.digest());
        descriptor.put("size", manifest.bytes().length);
        ObjectNode annotations = descriptor.putObject("annotations");
        annotations.put("io.containerd.image.name", ref);
        annotations.put("org.opencontainers.image.ref.name", version);

        Path tar = directory.resolve("image.tar");
        Path blobs = directory.resolve("blobs").resolve("sha256");
        List<String> written = new ArrayList<>();
        try (OutputStream out = Files.newOutputStream(tar); Ustar archive = new Ustar(out)) {
            archive.file("oci-layout", "{\"imageLayoutVersion\":\"1.0.0\"}".getBytes(StandardCharsets.UTF_8));
            archive.file("index.json", JSON.writeValueAsBytes(index));
            archive.file("manifest.json", JSON.writeValueAsBytes(saved));
            archive.directory("blobs/");
            archive.directory("blobs/sha256/");
            List<String> hexes = new ArrayList<>();
            hexes.add(hex(manifest.digest()));
            hexes.add(configHex);
            hexes.addAll(layerHexes);
            for (String hex : hexes) {
                if (!written.contains(hex)) {
                    archive.file("blobs/sha256/" + hex, blobs.resolve(hex));
                    written.add(hex);
                }
            }
        } catch (IOException e) {
            throw new CliFailure("Cannot write " + tar + ": " + e.getMessage(), CliFailure.FAILED);
        }
        return tar;
    }

    /** The scratch directory and everything in it; quietly, since it is ours and nothing else reads it. */
    static void deleteTree(Path root) {
        if (!Files.exists(root)) {
            return;
        }
        try (Stream<Path> walk = Files.walk(root)) {
            walk.sorted(Comparator.reverseOrder()).forEach(path -> {
                try {
                    Files.deleteIfExists(path);
                } catch (IOException ignored) {
                    // Best effort: the next one still goes.
                }
            });
        } catch (IOException ignored) {
            // Best effort.
        }
    }

    /**
     * A ustar writer, just enough for {@code docker load}: regular files and directories, names
     * under 100 bytes, sizes under 8 GiB. The JDK has none, and this is a page of code.
     */
    static final class Ustar implements AutoCloseable {
        private static final int BLOCK = 512;
        private final OutputStream out;

        Ustar(OutputStream out) {
            this.out = out;
        }

        void directory(String name) throws IOException {
            out.write(header(name, 0, '5', 0755));
        }

        void file(String name, byte[] bytes) throws IOException {
            out.write(header(name, bytes.length, '0', 0644));
            out.write(bytes);
            pad(bytes.length);
        }

        void file(String name, Path source) throws IOException {
            long size = Files.size(source);
            out.write(header(name, size, '0', 0644));
            try (InputStream in = Files.newInputStream(source)) {
                long copied = in.transferTo(out);
                if (copied != size) {
                    throw new IOException(source + " changed while it was archived");
                }
            }
            pad(size);
        }

        private void pad(long size) throws IOException {
            int rest = (int) (size % BLOCK);
            if (rest != 0) {
                out.write(new byte[BLOCK - rest]);
            }
        }

        private static byte[] header(String name, long size, char type, int mode) throws IOException {
            byte[] nameBytes = name.getBytes(StandardCharsets.UTF_8);
            if (nameBytes.length > 100 || size > TAR_LIMIT) {
                throw new IOException("cannot archive " + name);
            }
            byte[] header = new byte[BLOCK];
            System.arraycopy(nameBytes, 0, header, 0, nameBytes.length);
            octal(header, 100, 8, mode);
            octal(header, 108, 8, 0);
            octal(header, 116, 8, 0);
            octal(header, 124, 12, size);
            octal(header, 136, 12, 0);
            for (int i = 148; i < 156; i++) {
                header[i] = ' ';
            }
            header[156] = (byte) type;
            byte[] magic = "ustar\u000000".getBytes(StandardCharsets.US_ASCII);
            System.arraycopy(magic, 0, header, 257, magic.length);
            long sum = 0;
            for (byte b : header) {
                sum += b & 0xff;
            }
            byte[] checksum = String.format(Locale.ROOT, "%06o", sum).getBytes(StandardCharsets.US_ASCII);
            System.arraycopy(checksum, 0, header, 148, 6);
            header[154] = 0;
            header[155] = ' ';
            return header;
        }

        private static void octal(byte[] header, int offset, int length, long value) {
            String digits = String.format(Locale.ROOT, "%0" + (length - 1) + "o", value);
            byte[] bytes = digits.getBytes(StandardCharsets.US_ASCII);
            System.arraycopy(bytes, 0, header, offset, bytes.length);
            header[offset + length - 1] = 0;
        }

        @Override
        public void close() throws IOException {
            out.write(new byte[BLOCK * 2]);
            out.flush();
        }
    }
}
