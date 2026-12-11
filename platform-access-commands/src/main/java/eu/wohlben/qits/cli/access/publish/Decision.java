package eu.wohlben.qits.cli.access.publish;

import java.util.Optional;

/**
 * The publish decision, one flow for maven, npm and the contract packages alike:
 *
 * <ol>
 *   <li>The package is built and its hash H computed (by the caller). H is always sent.
 *   <li><b>Is this exact version there already?</b> 200 with the same H, or with no stored hash, is
 *       a re-run: {@code published <v>}, nothing uploaded. 200 with another H is two builds of one
 *       version: exit 1. 404 goes on. Anything else: exit 2.
 *   <li>Without {@code --if-changed}: upload, {@code published <v>}.
 *   <li><b>What is the newest version's hash?</b> 404 (first publish), no stored hash (published
 *       before hashes existed; there is no backfill), another algorithm version, or a different
 *       value: changed, upload. The same value: {@code unchanged since <newest>}, nothing uploaded.
 *       Anything else: exit 2, never "unchanged" and never "changed".
 *   <li><b>Is the newest version this repository's own?</b> (maven and npm, qits-3746) The same
 *       value is "unchanged" only when the store records this run's repository ({@code
 *       QITS_CI_REPO_NAME}) as the one that released the newest version. Released by another
 *       repository, by none the store recorded, or asked by a run that names no repository: upload.
 * </ol>
 *
 * <p>Why the owner matters: coordinates change hands. qits-egress-goservice took over
 * qits-egress-service's {@code qits-egress-golden-masters} with identical recordings, its release
 * answered "unchanged since" the Java service's version, and retiring the Java service then purged
 * that version, which the purge rightly counts as the retired repository's. The Go release was left
 * pointing at nothing. A repository that only ever skips onto its own versions loses nothing when
 * another repository is retired. Go modules are not asked: the store records no origin for them and
 * the purge never touches them.
 *
 * <p><b>A dry run</b> ({@code --dry-run}, with {@code --if-changed}) makes the same decision and
 * uploads nothing: where it would upload, it answers {@code changed}. qits-ci asks every member of a
 * {@code link:} group this way first, so the group publishes together or not at all.
 *
 * <p>It errs towards publishing: every doubt that is an answer means "changed", and every doubt
 * that is not an answer stops the step.
 */
final class Decision {

    /** What happened, and the one stdout line that says so. */
    record Outcome(Kind kind, String version) {

        enum Kind {
            /** Uploaded by this run. */
            UPLOADED,
            /** Already at this version: a re-run, or a hand-deployed version with no hash. */
            ALREADY_PUBLISHED,
            /** The newest version holds the same content; nothing was uploaded. */
            UNCHANGED,
            /** A dry run found the content changed; nothing was uploaded. */
            CHANGED
        }

        boolean published() {
            return kind == Kind.UPLOADED || kind == Kind.ALREADY_PUBLISHED;
        }

        String line() {
            return switch (kind) {
                case UNCHANGED -> "unchanged since " + version;
                case CHANGED -> "changed";
                case UPLOADED, ALREADY_PUBLISHED -> "published " + version;
            };
        }
    }

    private final ContentHashes hashes;
    private final Console console;
    /** Who released a version; null where the owner is not asked (Go). */
    private final ReleaseOrigins origins;
    /** This run's repository; null when the run names none. Read only when {@code origins} is set. */
    private final String repository;

    /** A decision that does not ask who released the newest version: Go's. */
    Decision(ContentHashes hashes, Console console) {
        this(hashes, console, null, null);
    }

    /** A decision that skips only onto a version {@code repository} released (maven and npm). */
    Decision(ContentHashes hashes, Console console, ReleaseOrigins origins, String repository) {
        this.hashes = hashes;
        this.console = console;
        this.origins = origins;
        this.repository = repository == null || repository.isBlank() ? null : repository.strip();
    }

    Outcome decide(String type, String name, String version, String hash, boolean ifChanged, Runnable upload) {
        return decide(type, name, version, hash, ifChanged, false, upload);
    }

    /** As above; with {@code dryRun} (which needs {@code ifChanged}) nothing is uploaded and a change is {@code CHANGED}. */
    Outcome decide(String type, String name, String version, String hash, boolean ifChanged, boolean dryRun,
                   Runnable upload) {
        if (dryRun && !ifChanged) {
            throw new IllegalArgumentException("a dry run decides if-changed");
        }
        String coordinate = type + " " + name + "@" + version;
        console.info(coordinate + " hashes to " + hash);

        Optional<ContentHashes.Stored> existing = hashes.version(type, name, version);
        if (existing.isPresent()) {
            String stored = existing.get().contentHash();
            if (stored == null) {
                console.info(coordinate + " is already published, with no content hash recorded (a re-run, or a "
                        + "version deployed by hand) — not uploading it again");
                return new Outcome(Outcome.Kind.ALREADY_PUBLISHED, version);
            }
            if (stored.equals(hash)) {
                console.info(coordinate + " is already published with this content — a re-run, nothing to upload");
                return new Outcome(Outcome.Kind.ALREADY_PUBLISHED, version);
            }
            throw CliException.policy(name + "@" + version + " already holds other content: the store records "
                    + stored + " and this build hashes to " + hash + ". A version must never come to mean two "
                    + "things; release a new version, or find out why one version has two builds.");
        }

        if (!ifChanged) {
            console.info(coordinate + " is not published yet — publishing (publish: always)");
            upload.run();
            return new Outcome(Outcome.Kind.UPLOADED, version);
        }

        Optional<ContentHashes.Stored> newest = hashes.newest(type, name);
        String reason;
        if (newest.isEmpty()) {
            reason = "nothing is published yet — first publish";
        } else if (newest.get().contentHash() == null) {
            reason = "the newest version " + newest.get().version() + " has no content hash (published before "
                    + "hashes were recorded) — publishing";
        } else if (!newest.get().contentHash().startsWith(ContentHash.VERSION + ":")) {
            reason = "the newest version " + newest.get().version() + " was hashed by another algorithm version ("
                    + newest.get().contentHash() + ") — publishing";
        } else if (newest.get().contentHash().equals(hash)) {
            String foreign = foreign(type, name, newest.get().version());
            if (foreign == null) {
                console.info(coordinate + ": the newest version " + newest.get().version()
                        + " holds the same content — nothing is uploaded");
                return new Outcome(Outcome.Kind.UNCHANGED, newest.get().version());
            }
            reason = "the newest version " + newest.get().version() + " holds the same content, but " + foreign
                    + " — publishing";
        } else {
            reason = "the content changed since " + newest.get().version() + " (" + newest.get().contentHash()
                    + ") — publishing";
        }
        if (dryRun) {
            console.info(coordinate + ": " + reason.replace("publishing", "would publish") + " (dry run, nothing uploaded)");
            return new Outcome(Outcome.Kind.CHANGED, version);
        }
        console.info(coordinate + ": " + reason);
        upload.run();
        return new Outcome(Outcome.Kind.UPLOADED, version);
    }

    /**
     * Why {@code name@newest} is not this repository's to skip onto, or null when it is (or when the
     * owner is not asked). Only a recorded match is "its own": a version nobody recorded may belong to
     * a repository whose retirement would take it.
     */
    private String foreign(String type, String name, String newest) {
        if (origins == null) {
            return null;
        }
        if (repository == null) {
            return "this run names no repository (" + BaselinesPushCommand.REPOSITORY_VARIABLE
                    + ") to tell whether that version is its own";
        }
        Optional<String> publisher = origins.repository(type, name, newest);
        if (publisher.isEmpty()) {
            return "the store records no repository as having released it, so it may not be " + repository + "'s";
        }
        if (!publisher.get().equals(repository)) {
            return publisher.get() + " released it, not " + repository;
        }
        return null;
    }
}
