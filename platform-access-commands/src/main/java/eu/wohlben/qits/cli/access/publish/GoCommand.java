package eu.wohlben.qits.cli.access.publish;

import picocli.CommandLine;

import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.Optional;

/**
 * {@code qits artifacts publish go} — publish one Go module (epic qits-3101): zipped here, its
 * {@code .mod} and {@code .zip} PUT to qits-artifacts' hosted GOPROXY. The same flags and the same
 * one stdout line as {@code publish maven} and {@code publish npm}, which is how qits-ci's composed
 * release postlude calls it.
 */
@CommandLine.Command(name = "go",
        // Not mixinStandardHelpOptions: --version is the release version; see MavenCommand.
        description = {"Publish one Go module from its directory: the module zip is built here "
                + "(<module>@<version>/<file>, sorted, fixed times) and its .mod and .zip are PUT to "
                + "qits-artifacts' hosted GOPROXY, https://registry.qits.$QITS_DOMAIN/artifacts/go/go. Prints "
                + "exactly one line on stdout: `published <version>` or `unchanged since <version>`, the Go "
                + "version; the reasoning goes to stderr.",
                "The module path is qits.$QITS_DOMAIN/ followed by --name, and go.mod in --path must declare it. "
                        + "--name never holds the domain: the platform's domain is never written into a "
                        + "declaration, so the prefix is added here.",
                "--version is the release's calver and is published as v0.YYYYMMDD.HMMSS, month and day padded "
                        + "inside the date and the time unpadded (semver allows no leading zero): 2026.1204.81632 "
                        + "is v0.20261204.81632.",
                "In a git work tree only the files git tracks are packed. Outside one the command refuses, "
                        + "unless --all-files packs every file but credential files (.netrc, .npmrc, .env*, "
                        + "settings.xml, .htpasswd, *.tfvars, keys such as *.pem and id_rsa, and .qits-reports/, .ssh/, .docker/ and "
                        + "the like). When git is missing or fails, it refuses: nothing is packed. As "
                        + "golang.org/x/mod/zip does, VCS directories, subdirectories with their own go.mod, "
                        + "files below a package in a vendor directory and symbolic links are left out. The "
                        + "--sbom file is never packed.",
                "With --if-changed the module is uploaded only when its content hash differs from the newest "
                        + "published version's. No published version, no stored hash, or another algorithm "
                        + "version all count as changed. A re-run at a version already published answers "
                        + "`published <version>` without uploading.",
                "With --dry-run (needs --if-changed) nothing is uploaded: the line is `changed` where an upload "
                        + "would happen, else as above."},
        footerHeading = "%nExamples:%n",
        footer = {"  qits artifacts publish go --name qits-eventstream-golib/outbox --path outbox "
                + "--sbom outbox/.sbom/sbom.json --if-changed --version 2026.1204.81632"},
        exitCodeListHeading = "%nExit codes:%n",
        exitCodeList = {
                "0:Published, already published at this version with the same content, or unchanged.",
                "1:Refused: bad arguments, a version that is not calver, a go.mod that does not declare the "
                        + "module, a 4xx, or this version already holds other content.",
                "2:Could not ask: the store unreachable, an I/O failure, a 5xx, or an unreadable answer; never "
                        + "read as unchanged."})
public class GoCommand extends AbstractPublishCommand {

    @CommandLine.Option(names = {"-h", "--help"}, usageHelp = true, description = "Show this help message and exit.")
    boolean help;

    @CommandLine.Option(names = "--name", paramLabel = "<path>",
            description = "The module path below qits.$QITS_DOMAIN/, for example qits-integrations-golib.")
    List<String> name = new ArrayList<>();

    @CommandLine.Option(names = "--version", paramLabel = "<version>",
            description = "The release version (calver), published as v0.YYYYMMDD.HMMSS.")
    List<String> version = new ArrayList<>();

    @CommandLine.Option(names = "--path", paramLabel = "<dir>",
            description = "The module's directory, holding its go.mod. Default: `.`.")
    List<String> path = new ArrayList<>();

    @CommandLine.Option(names = "--sbom", paramLabel = "<file>",
            description = "The module's CycloneDX document, hashed with the content and never packed. "
                    + "Required with --if-changed.")
    List<String> sbom = new ArrayList<>();

    @CommandLine.Option(names = "--include", paramLabel = "<glob>",
            description = "Hash only the files matching one of these globs (paths inside the module). Narrows "
                    + "the hash, never what is uploaded. Repeatable.")
    List<String> include = new ArrayList<>();

    @CommandLine.Option(names = "--if-changed",
            description = "Upload only when the content differs from the newest published version.")
    boolean ifChanged;

    @CommandLine.Option(names = "--all-files",
            description = "Outside a git work tree, pack every file in --path but credential files. Without "
                    + "it, a directory git does not track is refused.")
    boolean allFiles;

    @CommandLine.Option(names = "--dry-run",
            description = "Decide as --if-changed and upload nothing: print `changed` or `unchanged since <version>`.")
    boolean dryRun;

    @CommandLine.Unmatched
    List<String> unmatched = new ArrayList<>();

    @Override
    protected int run(Env env, Console console) {
        PublishArgs.noExtras(unmatched);
        String name = PublishArgs.requiredOnce(this.name, "--name");
        String calver = PublishArgs.requiredOnce(this.version, "--version");
        Path dir = Path.of(PublishArgs.optionalOnce(this.path, "--path", "."));
        Optional<Path> sbom = Optional.ofNullable(PublishArgs.optionalOnce(this.sbom, "--sbom", null)).map(Path::of);
        PublishArgs.ifChangedNeedsSbom(ifChanged, sbom.isPresent(), include);
        if (dryRun && !ifChanged) {
            throw CliException.policy("--dry-run decides --if-changed and means nothing without it");
        }
        String prefix = "qits." + composed(() -> Store.Hosts.domain(env.get("QITS_DOMAIN")));
        if (name.equals(prefix) || name.startsWith(prefix + "/") || name.startsWith("/") || name.endsWith("/")) {
            throw CliException.policy("--name '" + name + "' must be the module path below " + prefix
                    + "/, without the domain: for " + prefix + "/qits-integrations-golib it is "
                    + "qits-integrations-golib");
        }
        String version = GoVersion.of(calver);
        GoPublisher.Module module = GoPublisher.pack(dir, prefix + "/" + name, version, sbom.orElse(null), allFiles,
                console);
        Decision.Outcome outcome = new GoPublisher(http(), store(env), console)
                .publish(module, sbom, include, ifChanged, dryRun);
        console.answer(outcome.line());
        return ExitCode.OK;
    }
}
