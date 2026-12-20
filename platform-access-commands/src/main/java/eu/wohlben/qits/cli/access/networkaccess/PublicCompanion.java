package eu.wohlben.qits.cli.access.networkaccess;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.CompanionProxy;
import eu.wohlben.qits.containers.driver.docker.DockerArgv;

import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.io.PrintStream;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.PosixFilePermissions;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.time.Duration;
import java.util.HexFormat;
import java.util.List;
import java.util.Locale;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.FutureTask;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;

/**
 * <b>The companion's image from the public host</b> (qits-4233, owner decision 2026-12-20): what {@code
 * qits onboarding} runs when nothing can ask network-access, i.e. before the join. qits-artifacts
 * serves the newest companion image anonymously on qits-public:
 * <ul>
 *   <li>{@code GET <origin>/artifacts/public/companion/latest.json}: {@code {name, image, version,
 *       reference, sha256, sizeBytes, url}};</li>
 *   <li>{@code GET <origin>/artifacts/public/companion/latest}: a {@code docker save} archive whose
 *       RepoTags is {@code [reference]}.</li>
 * </ul>
 * An image already in Docker under {@code reference} is used as it is. Otherwise the archive is
 * streamed to a private temporary file, held to {@code sizeBytes} and {@code sha256}, handed to
 * {@code docker load}, and the reference must then be in Docker. The file is deleted whatever happens.
 * Every failure is a {@link CliFailure}: the join stops before the token is spent.
 */
final class PublicCompanion {

    static final String LATEST_JSON = "/artifacts/public/companion/latest.json";
    static final String LATEST = "/artifacts/public/companion/latest";

    /** How long the whole download may take; not final so a test can shorten it. */
    static Duration DOWNLOAD_WITHIN = Duration.ofMinutes(15);

    private static final ObjectMapper JSON = new ObjectMapper();
    private static final Duration CONNECT_TIMEOUT = Duration.ofSeconds(10);
    private static final Duration READ_TIMEOUT = Duration.ofSeconds(30);
    private static final int JSON_LIMIT = 16 * 1024;
    private static final String REFERENCE = "[A-Za-z0-9._/-]+(:[0-9]+)?(/[A-Za-z0-9._-]+)*:[A-Za-z0-9._-]+";

    /** What latest.json names. */
    record Latest(String reference, String sha256, long sizeBytes, URI url) {
        String image() {
            return reference.substring(0, reference.lastIndexOf(':'));
        }

        String version() {
            return reference.substring(reference.lastIndexOf(':') + 1);
        }
    }

    private PublicCompanion() {
    }

    /** The companion, its image in Docker: present already, or downloaded from {@code origin} and loaded. */
    static NetworkAccessCommand.Companion ensure(Docker docker, String origin, PrintStream err)
            throws CliFailure, InterruptedException {
        Latest latest = latest(origin);
        NetworkAccessCommand.Companion companion = new NetworkAccessCommand.Companion(latest.image(),
                latest.version(), NetworkAccessCommand.COMPANION_ENTRYPOINT, NetworkAccessCommand.COMPANION_USER);
        List<String> inspect = DockerArgv.imageInspect(docker.bin(), latest.reference());
        if (docker.run(inspect, null, NetworkAccessCommand.DOCKER_WITHIN).ok()) {
            err.println("companion " + latest.reference() + " is in Docker already");
            return companion;
        }
        Path file = download(latest, err);
        try {
            List<String> load = DockerArgv.load(docker.bin(), file.toString());
            Docker.Result loaded = docker.run(load, null, NetworkAccessCommand.PULL_WITHIN);
            if (!loaded.ok()) {
                throw new CliFailure("`" + Docker.line(load) + "` failed (exit code " + loaded.exit() + ")"
                        + (loaded.said().isEmpty() ? "" : ": " + SafeText.line(loaded.said())), CliFailure.FAILED);
            }
            if (!docker.run(inspect, null, NetworkAccessCommand.DOCKER_WITHIN).ok()) {
                throw new CliFailure("`docker load` took the downloaded companion archive, yet `" + Docker.line(inspect)
                        + "` does not find " + latest.reference() + ".", CliFailure.FAILED);
            }
        } finally {
            try {
                Files.deleteIfExists(file);
            } catch (IOException ignored) {
                // A temporary file of our own; the next run makes another.
            }
        }
        err.println("companion " + latest.reference() + " loaded into Docker");
        return companion;
    }

    /** latest.json, checked: a reference with a tag, a sha256, a size, and a download on the same host. */
    static Latest latest(String origin) throws CliFailure, InterruptedException {
        URI uri = uri(origin + LATEST_JSON);
        JsonNode answer = get(uri, (status, body) -> {
            byte[] bytes = body.readNBytes(JSON_LIMIT);
            if (status != 200) {
                throw new CliFailure("GET " + uri + " answered HTTP " + status + ".", CliFailure.FAILED);
            }
            try {
                return JSON.readTree(bytes);
            } catch (IOException notJson) {
                throw new CliFailure("GET " + uri + " answered no JSON this command can read.", CliFailure.FAILED);
            }
        });
        String reference = answer == null ? "" : answer.path("reference").asText("").strip();
        String sha256 = answer == null ? "" : answer.path("sha256").asText("").strip().toLowerCase(Locale.ROOT);
        long size = answer == null ? 0 : answer.path("sizeBytes").asLong(0);
        String url = answer == null ? "" : answer.path("url").asText("").strip();
        if (!reference.matches(REFERENCE) || !sha256.matches("[0-9a-f]{64}") || size <= 0) {
            throw new CliFailure("GET " + uri + " answered no usable companion (a reference with its tag, a "
                    + "sha256 and a size).", CliFailure.FAILED);
        }
        URI download = url.isEmpty() ? uri(origin + LATEST) : uri(url);
        if (!download.getScheme().equalsIgnoreCase(uri.getScheme())
                || !download.getHost().equalsIgnoreCase(uri.getHost()) || download.getPort() != uri.getPort()) {
            throw new CliFailure("GET " + uri + " names a download on another host (" + SafeText.line(url)
                    + "); this command fetches the companion from " + uri.getHost() + " only.", CliFailure.FAILED);
        }
        return new Latest(reference, sha256, size, download);
    }

    /** The archive in a private temporary file, held to latest.json's size and sha256. */
    private static Path download(Latest latest, PrintStream err) throws CliFailure, InterruptedException {
        Path file;
        try {
            Path parent = CompanionImage.SCRATCH != null ? CompanionImage.SCRATCH
                    : Path.of(System.getProperty("java.io.tmpdir"));
            file = Files.createTempFile(parent, "qits-companion-", ".tar",
                    PosixFilePermissions.asFileAttribute(PosixFilePermissions.fromString("rw-------")));
        } catch (IOException | UnsupportedOperationException e) {
            throw new CliFailure("Cannot make a temporary file to download the companion into: " + e.getMessage(),
                    CliFailure.FAILED);
        }
        boolean kept = false;
        try {
            err.println("downloading the companion " + latest.reference() + " (" + mib(latest.sizeBytes()) + ") from "
                    + latest.url());
            err.flush();
            FutureTask<String> task = new FutureTask<>(() -> stream(latest, file, err));
            Thread worker = new Thread(task, "qits-companion-download");
            worker.setDaemon(true);
            worker.start();
            String got;
            try {
                got = task.get(DOWNLOAD_WITHIN.toMillis(), TimeUnit.MILLISECONDS);
            } catch (TimeoutException late) {
                task.cancel(true);
                worker.join(10_000);
                throw new CliFailure("Downloading the companion did not finish within " + DOWNLOAD_WITHIN.toMinutes()
                        + " min and was stopped.", CliFailure.FAILED);
            } catch (InterruptedException interrupted) {
                task.cancel(true);
                worker.join(10_000);
                throw interrupted;
            } catch (ExecutionException failed) {
                if (failed.getCause() instanceof CliFailure failure) {
                    throw failure;
                }
                throw new CliFailure("Downloading the companion failed: " + SafeText.line(String.valueOf(failed.getCause())),
                        CliFailure.FAILED);
            }
            if (!got.equals(latest.sha256())) {
                throw new CliFailure("The downloaded companion does not match its sha256 (got " + got + ", want "
                        + latest.sha256() + "); nothing was loaded.", CliFailure.FAILED);
            }
            kept = true;
            return file;
        } finally {
            if (!kept) {
                try {
                    Files.deleteIfExists(file);
                } catch (IOException ignored) {
                    // As above.
                }
            }
        }
    }

    /** Streams the archive into {@code file}, refusing more or fewer bytes than announced; answers its sha256. */
    private static String stream(Latest latest, Path file, PrintStream err) throws CliFailure, InterruptedException {
        MessageDigest digest;
        try {
            digest = MessageDigest.getInstance("SHA-256");
        } catch (NoSuchAlgorithmException impossible) {
            throw new CliFailure("no SHA-256 in this runtime", CliFailure.FAILED);
        }
        long total = get(latest.url(), (status, body) -> {
            if (status != 200) {
                throw new CliFailure("GET " + latest.url() + " answered HTTP " + status + ".", CliFailure.FAILED);
            }
            return copy(latest, body, file, digest, err);
        });
        if (total != latest.sizeBytes()) {
            throw new CliFailure("The companion download is " + total + " bytes, not the announced "
                    + latest.sizeBytes() + "; nothing was loaded.", CliFailure.FAILED);
        }
        err.println("  100% (" + mib(total) + ")");
        return HexFormat.of().formatHex(digest.digest());
    }

    private static long copy(Latest latest, InputStream body, Path file, MessageDigest digest, PrintStream err)
            throws IOException, CliFailure, InterruptedException {
        long total = 0;
        int nextTenth = 1;
        try (OutputStream out = Files.newOutputStream(file)) {
            byte[] buffer = new byte[64 * 1024];
            int read;
            while ((read = body.read(buffer)) >= 0) {
                if (Thread.currentThread().isInterrupted()) {
                    throw new InterruptedException();
                }
                total += read;
                if (total > latest.sizeBytes()) {
                    throw new CliFailure("The companion download is larger than its announced " + latest.sizeBytes()
                            + " bytes; nothing was loaded.", CliFailure.FAILED);
                }
                digest.update(buffer, 0, read);
                out.write(buffer, 0, read);
                while (nextTenth <= 9 && total * 10 >= latest.sizeBytes() * nextTenth) {
                    err.println("  " + (nextTenth * 10) + "% (" + mib(total) + " of " + mib(latest.sizeBytes()) + ")");
                    nextTenth++;
                }
            }
        }
        return total;
    }

    @FunctionalInterface
    private interface BodyReader<T> {
        T read(int status, InputStream body) throws IOException, CliFailure, InterruptedException;
    }

    /** One anonymous GET, its body read while the client is open (closing it waits for the read). */
    private static <T> T get(URI uri, BodyReader<T> reader) throws CliFailure, InterruptedException {
        HttpRequest request = HttpRequest.newBuilder(uri).timeout(READ_TIMEOUT).GET().build();
        try (HttpClient http = HttpClient.newBuilder()
                .version(HttpClient.Version.HTTP_1_1)
                .connectTimeout(CONNECT_TIMEOUT)
                .followRedirects(HttpClient.Redirect.NEVER)
                .proxy(CompanionProxy.selector())
                .build()) {
            HttpResponse<InputStream> response = http.send(request, HttpResponse.BodyHandlers.ofInputStream());
            try (InputStream body = response.body()) {
                return reader.read(response.statusCode(), body);
            }
        } catch (IOException e) {
            throw CliFailure.retryable("Cannot reach or read " + uri + ": " + e.getClass().getSimpleName());
        }
    }

    private static URI uri(String value) throws CliFailure {
        try {
            URI uri = URI.create(value);
            if (uri.getScheme() == null || uri.getHost() == null
                    || !(uri.getScheme().equalsIgnoreCase("https") || uri.getScheme().equalsIgnoreCase("http"))) {
                throw new IllegalArgumentException("no http(s) address");
            }
            return uri;
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + SafeText.line(value) + "' is not a usable public address.", CliFailure.USAGE);
        }
    }

    private static String mib(long bytes) {
        return String.format(Locale.ROOT, "%.1f MiB", bytes / (1024.0 * 1024.0));
    }
}
