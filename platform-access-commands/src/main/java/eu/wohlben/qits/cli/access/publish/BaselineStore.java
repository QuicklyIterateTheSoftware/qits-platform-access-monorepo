package eu.wohlben.qits.cli.access.publish;

import java.nio.file.Path;
import java.util.Map;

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
    Http.Response response = http.head(url);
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
        http.postFile(
            url,
            file,
            mediaType,
            Map.of(META_PREFIX + REPOSITORY_KEY, sourceRepository, META_PREFIX + PATH_KEY, path));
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
    Http.Response response = http.getToFile(url, target);
    if (response.status() == 200) {
      return true;
    }
    if (response.status() == 404) {
      return false;
    }
    throw refusal("GET", url, response);
  }

  /** A 5xx is the store failing to answer (exit 2, retry); any other status is a refusal (exit 1). */
  private static CliException refusal(String method, String url, Http.Response response) {
    String message = method + " " + url + " answered " + response.status()
        + (response.excerpt().isEmpty() ? "" : ": " + response.excerpt());
    return response.status() >= 500 ? CliException.transport(message) : CliException.policy(message);
  }
}
