package eu.wohlben.qits.cli.access.publish;

import java.util.List;
import java.util.Map;
import java.util.Optional;

/**
 * Which repository released a version: the store's release-origin read, as {@link Decision} asks it
 * before it calls a version "the same content" (qits-3746).
 *
 * <pre>
 * GET /artifacts/api/release-origins?packageType=&lt;maven|npm&gt;&amp;packageName=&lt;name&gt;
 * </pre>
 *
 * <p>200 is {@code {origins: [{version, repositoryName|null, ...}]}}, every recorded version of the
 * package; a version nobody recorded is simply not in the list. The content-hash ledger records no
 * publisher, and this is the one place the store keeps one: qits-artifacts fills it from qits-ci's
 * {@code SoftwareRelease} events, and the application purge decides by the same rows.
 *
 * <p>The read is the whole list rather than {@code &version=}, because that is the request the
 * provider records. A 5xx or an unreadable body is the store failing to answer and exits 2, as the
 * content-hash reads do. A 4xx is an answer that tells nothing about the version, and is read as "no
 * repository recorded": the caller then publishes, which costs one more version and never a missing
 * one.
 */
final class ReleaseOrigins {

    private final Http http;
    private final Store store;
    private final Console console;

    ReleaseOrigins(Http http, Store store, Console console) {
        this.http = http;
        this.store = store;
        this.console = console;
    }

    /** The repository the store records as having released {@code name@version}; empty when none is recorded. */
    Optional<String> repository(String type, String name, String version) {
        String url = store.releaseOrigins(type, name);
        Http.Response response = http.get(url);
        if (response.status() >= 400 && response.status() < 500) {
            console.warn("the release-origin read GET " + url + " answered HTTP " + response.status()
                    + (response.excerpt().isEmpty() ? "" : ": " + response.excerpt())
                    + " — reading it as no repository recorded");
            return Optional.empty();
        }
        if (response.status() != 200) {
            throw CliException.transport("the release-origin read GET " + url + " answered HTTP " + response.status()
                    + (response.excerpt().isEmpty() ? "" : ": " + response.excerpt())
                    + " — not deciding on an error");
        }
        Map<String, Object> body = Json.parseObject(response.body(), "the release-origin read of " + url);
        if (!(body.get("origins") instanceof List<?> origins)) {
            throw CliException.transport("the release-origin read GET " + url + " answered 200 with no origins list");
        }
        for (Object entry : origins) {
            if (entry instanceof Map<?, ?> origin && version.equals(origin.get("version"))) {
                return origin.get("repositoryName") instanceof String repository && !repository.isBlank()
                        ? Optional.of(repository)
                        : Optional.empty();
            }
        }
        return Optional.empty();
    }
}
