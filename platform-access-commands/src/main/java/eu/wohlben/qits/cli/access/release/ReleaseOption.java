package eu.wohlben.qits.cli.access.release;

import picocli.CommandLine;

/**
 * {@code --release-url}, on every command that reads or changes a release request (qits-3381).
 * INHERIT puts it on the subcommands too, so it may come before or after them. Null means the
 * default.
 */
public class ReleaseOption {

    @CommandLine.Option(names = "--release-url", paramLabel = "<url>", scope = CommandLine.ScopeType.INHERIT,
            description = "The release service's base URL, without /release. Default: QITS_RELEASE_URL, else the "
                    + "session's idp address with `idp` swapped for `release` (https://idp.qits.<QITS_DOMAIN>/idp "
                    + "gives https://release.qits.<QITS_DOMAIN>).")
    public String releaseUrl;
}
