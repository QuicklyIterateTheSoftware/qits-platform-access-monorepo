package eu.wohlben.qits.cli.access.githost;

import picocli.CommandLine;

/**
 * {@code --githost-url}, on every command that looks a repository up or reads its history
 * (qits-3387). INHERIT puts it on the subcommands too, so it may come before or after them. Null
 * means the default.
 */
public class GithostOption {

    @CommandLine.Option(names = "--githost-url", paramLabel = "<url>", scope = CommandLine.ScopeType.INHERIT,
            description = "The githost's base URL, without /githost, where repositories are looked up and their "
                    + "history is read. Default: QITS_GITHOST_URL, else the session's idp address with `idp` "
                    + "swapped for `githost` (https://idp.qits.<QITS_DOMAIN>/idp gives "
                    + "https://githost.qits.<QITS_DOMAIN>).")
    public String githostUrl;
}
