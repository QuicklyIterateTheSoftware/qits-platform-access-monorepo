package eu.wohlben.qits.cli.access.publish;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.function.Supplier;

/**
 * The three doors {@code qits artifacts baselines} asks of qits-artifacts' blob store (qits-3013):
 * whether a blob is stored, the upload, and the download, all under {@code
 * /artifacts/api/repositories/<repository>/blobs}.
 *
 * <p><b>Whether a blob is stored is a HEAD.</b> The serve door is a JAX-RS {@code GET} on Quarkus
 * REST, which routes a HEAD to the GET method itself (its {@code ClassRoutingHandler} falls back to
 * the GET mapper) and answers with the GET's status and {@code Content-Length} and no body: 200 when
 * the repository holds the blob, 404 when it does not. A GET would answer the same question with up
 * to 64 MiB of bytes nobody reads, and the query door cannot be asked by content id.
 *
 * <p><b>A short outage is waited out (qits-3360).</b> A 502, 503 or 504, or a request that got no
 * answer at all, is tried again after {@link #retryDelays} (about a minute in all) before it fails
 * the file: a redeploy of qits-artifacts or of qits-idp behind it must not throw away a render that
 * took minutes. Any other answer is final at once.
 *
 * <p>The store names a blob by its bare SHA-256 hex; this class takes {@code sha256:<hex>} as {@link
 * Sha256} spells it everywhere else, and {@link Store#blob} drops the prefix on the wire.
 */
final class BaselineStore {

  /**
   * The upload's two required metadata keys, sent as {@code X-Artifacts-Meta-<key>}: the repository
   * the baseline belongs to, and its path relative to that repository's root. The {@code
   * ci-baselines} repository type refuses an upload without either.
   */
  static final String REPOSITORY_KEY = "git.repository.name";

  static final String PATH_KEY = "qits.path";

  /** The store's metadata header prefix, as qits-artifacts' {@code ArtifactMetadataHeaders} reads it. */
  static final String META_PREFIX = "X-Artifacts-Meta-";

  /** The blob store repository the baselines go to unless {@code --store-repository} names another. */
  static final String DEFAULT_REPOSITORY = "ci-baselines";

  /** The statuses that mean the store, or what stands in front of it, is briefly away. */
  private static final Set<Integer> BRIEFLY_AWAY = Set.of(502, 503, 504);

  /** The waits before each further try of a request the store could not answer; tests shorten them. */
  static List<Duration> retryDelays =
      List.of(1, 2, 4, 8, 15, 30).stream().map(Duration::ofSeconds).toList();

  private final Http http;
  private final Store store;
  private final String repository;

  BaselineStore(Http http, Store store, String repository) {
    this.http = http;
    this.store = store;
    this.repository = repository;
    // Checked once here, so a bad --store-repository is refused before the first file is read.
    store.blobs(repository);
  }

  /** Whether the repository holds {@code sha256}: 200 is yes, 404 is no, anything else refuses. */
  boolean has(String sha256) {
    String url = store.blob(repository, sha256);
    Http.Response response = patiently(() -> http.head(url));
    if (response.status() == 200) {
      return true;
    }
    if (response.status() == 404) {
      return false;
    }
    throw refusal("HEAD", url, response);
  }

  /**
   * Upload {@code file} as {@code mediaType}, labelled with the repository it belongs to and its
   * path. The store answers with the content id it computed; one that is not {@code sha256} means
   * the bytes changed between hashing and sending, which is a refusal, never a reference written.
   */
  void upload(Path file, String sha256, String mediaType, String sourceRepository, String path) {
    String url = store.blobs(repository);
    Http.Response response =
        patiently(
            () ->
                http.postFile(
                    url,
                    file,
                    mediaType,
                    Map.of(META_PREFIX + REPOSITORY_KEY, sourceRepository, META_PREFIX + PATH_KEY, path)));
    if (response.status() != 201 && response.status() != 200) {
      throw refusal("POST", url, response);
    }
    String stored = Sha256.normalize(Json.string(Json.parseObject(response.body(), "the upload's answer"), "id"));
    if (stored == null) {
      throw CliException.transport("POST " + url + " answered " + response.status()
          + " without a content id: " + response.excerpt());
    }
    if (!stored.equals(sha256)) {
      throw CliException.policy("the store holds " + path + " as " + stored + ", but it hashed to " + sha256
          + " here: the file changed while it was uploaded");
    }
  }

  /**
   * The blob's bytes into {@code target}, which must not be the file it replaces: true when they
   * were written, false when the repository holds no such blob (404). Anything else refuses.
   */
  boolean download(String sha256, Path target) {
    String url = store.blob(repository, sha256);
    Http.Response response =
        patiently(
            () -> {
              // A try that broke off mid-body leaves part of it; the next one starts from nothing.
              try {
                Files.deleteIfExists(target);
              } catch (IOException e) {
                throw CliException.transport("cannot write " + target + ": " + e.getMessage(), e);
              }
              return http.getToFile(url, target);
            });
    if (response.status() == 200) {
      return true;
    }
    if (response.status() == 404) {
      return false;
    }
    throw refusal("GET", url, response);
  }

  /**
   * {@code request}, tried again after each of {@link #retryDelays} while the store is briefly away:
   * a 502, 503 or 504, or no answer at all ({@link Http} names the request first when sending it
   * failed; a file that cannot be read is not the store's doing and is not tried again). The last
   * answer, or failure, stands.
   */
  static Http.Response patiently(Supplier<Http.Response> request) {
    for (int attempt = 0; ; attempt++) {
      boolean last = attempt >= retryDelays.size();
      try {
        Http.Response response = request.get();
        if (last || !BRIEFLY_AWAY.contains(response.status())) {
          return response;
        }
      } catch (CliException failed) {
        if (last || !unanswered(failed)) {
          throw failed;
        }
      }
      try {
        Thread.sleep(retryDelays.get(attempt).toMillis());
      } catch (InterruptedException e) {
        Thread.currentThread().interrupt();
        throw CliException.transport("interrupted while waiting for the store", e);
      }
    }
  }

  /** Whether sending the request failed for want of an answer, rather than a local file or a bad address. */
  private static boolean unanswered(CliException failed) {
    return failed.getCause() instanceof IOException
        && failed.getMessage() != null
        && failed.getMessage().matches("(?s)^(HEAD|GET|POST) \\S+ failed: .*");
  }

  /** A 5xx is the store failing to answer (exit 2, retry); any other status is a refusal (exit 1). */
  private static CliException refusal(String method, String url, Http.Response response) {
    String message = method + " " + url + " answered " + response.status()
        + (response.excerpt().isEmpty() ? "" : ": " + response.excerpt());
    return response.status() >= 500 ? CliException.transport(message) : CliException.policy(message);
  }
}
