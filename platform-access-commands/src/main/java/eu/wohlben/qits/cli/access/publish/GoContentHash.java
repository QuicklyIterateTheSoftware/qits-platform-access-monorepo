package eu.wohlben.qits.cli.access.publish;

import java.nio.file.Path;
import java.util.List;
import java.util.Optional;

/**
 * The content hash of a Go module: every file of the zip this CLI built, with the
 * {@code <module>@<version>/} prefix removed, plus the canonical SBOM. The go.mod is hashed as it is:
 * it carries no version of its own, so a release that changed nothing hashes the same.
 */
final class GoContentHash implements ContentHash {

    @Override
    public String type() {
        return "go";
    }

    @Override
    public String of(BuiltPackage built, Optional<Path> sbom, List<String> include, Reactor reactor) {
        HashManifest manifest = new HashManifest("go", include);
        for (Archives.Entry entry : Archives.readJar(built.bytes(), "the module zip")) {
            if (entry.directory()) {
                continue;
            }
            // A module path has no '@', so the first '/' after the first '@' ends the prefix.
            int at = entry.name().indexOf('@');
            int slash = at < 0 ? -1 : entry.name().indexOf('/', at);
            manifest.file(slash < 0 ? entry.name() : entry.name().substring(slash + 1), entry.bytes());
        }
        sbom.ifPresent(file -> manifest.sbom(SbomCanonical.lines(file, reactor)));
        return manifest.value();
    }
}
