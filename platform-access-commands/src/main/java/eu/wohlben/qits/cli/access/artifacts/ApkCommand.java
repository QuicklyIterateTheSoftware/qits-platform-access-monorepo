package eu.wohlben.qits.cli.access.artifacts;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.IOException;
import java.io.InputStream;
import java.nio.file.Files;
import java.nio.file.InvalidPathException;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.ArrayList;
import java.util.HexFormat;
import java.util.List;

/**
 * {@code qits artifacts apk} (epic qits-2397): the Android packages in qits-artifacts' apk store.
 * {@code list} reads the store ({@code listApks}, {@code listApkVersions}); {@code download} fetches one
 * version ({@code getApk}) and checks it against the digest the versions list names.
 */
@CommandLine.Command(name = "apk", mixinStandardHelpOptions = true,
        subcommands = {ApkCommand.ListCommand.class, ApkCommand.DownloadCommand.class},
        description = "The Android packages in the artifacts store. list names them, or one package's versions; "
                + "download writes one version to a local directory.")
public class ApkCommand implements Runnable {

    /** The store's one apk repository. */
    static final String REPOSITORY = "apk";

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    /** A name or a version of the store: one plain path segment, which is also a file name. */
    private static String plain(String value, String what) throws CliFailure {
        String wanted = value == null ? "" : value.strip();
        if (!PactJars.plainSegment(wanted)) {
            throw new CliFailure(what + " must be a plain name, such as qits-landing-kotlinapp or 2026.1218.1, not '"
                    + SafeText.line(value) + "'.", CliFailure.USAGE);
        }
        return wanted;
    }

    private static ApkStore store(CliContext context, String artifactsUrl)
            throws CliFailure, InterruptedException {
        return new ApkStore(new PlatformClient(context.credential()),
                PlatformUrls.artifacts(artifactsUrl, context.env(), context.idpUrl()));
    }

    private static JsonNode list(JsonNode answer, String field) throws CliFailure {
        JsonNode list = answer.path(field);
        if (!list.isArray()) {
            throw new CliFailure("qits-artifacts answered without a " + field + " list.", CliFailure.FAILED);
        }
        return list;
    }

    @TuiCommand(effect = Effect.READ)
    @CommandLine.Command(name = "list", mixinStandardHelpOptions = true,
            description = {"List the Android packages in the store, or with --name one package's versions, newest first: "
                    + "its version, version code, size, the SHA-256 of the signing certificate and when it was published."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits artifacts apk list",
                    "  qits artifacts apk list --name qits-landing-kotlinapp",
                    "  qits artifacts apk list --name qits-landing-kotlinapp -o json",
                    "",
                    "- Without --name: each package with its newest version. An empty store prints a line saying so.",
                    "- -o json prints the service's answer as it is."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class ListCommand extends PlatformCommand {

        @CommandLine.Option(names = "--name", paramLabel = "<apk>",
                description = "The package's name, as the list without --name gives it.")
        String name;

        @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json",
                description = "table (the default) or json: the service's answer.")
        String output;

        @CommandLine.Option(names = "--artifacts-url", paramLabel = "<url>",
                description = "qits-artifacts' base URL, without /artifacts. Default: QITS_ARTIFACTS_URL, else "
                        + "https://registry.qits.<domain>.")
        String artifactsUrl;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(output);
            ApkStore store = store(context, artifactsUrl);
            if (name == null) {
                JsonNode answer = store.apks();
                JsonNode apks = list(answer, "apks");
                if (json) {
                    printJson(context, answer);
                } else if (apks.isEmpty()) {
                    context.out().println("No apk is published yet.");
                } else {
                    List<List<String>> rows = new ArrayList<>();
                    for (JsonNode apk : apks) {
                        rows.add(List.of(cell(apk, "name"), cell(apk, "latestVersion"),
                                cell(apk, "latestVersionCode"), cell(apk, "versionCount")));
                    }
                    Table.print(context.out(), "", List.of("NAME", "LATEST", "VERSION CODE", "VERSIONS"), rows);
                }
                return 0;
            }
            String wanted = plain(name, "--name");
            JsonNode answer = store.versions(wanted);
            JsonNode versions = list(answer, "versions");
            if (json) {
                printJson(context, answer);
            } else if (versions.isEmpty()) {
                context.out().println("No version of " + wanted + " is published yet.");
            } else {
                List<List<String>> rows = new ArrayList<>();
                for (JsonNode v : versions) {
                    rows.add(List.of(cell(v, "version"), cell(v, "versionCode"),
                            Table.bytes(v.path("sizeBytes").asLong()),
                            cell(v, "certificateSha256"),
                            Table.time(v.path("publishedAt").asText(null))));
                }
                Table.print(context.out(), "", List.of("VERSION", "VERSION CODE", "SIZE", "CERTIFICATE SHA-256", "PUBLISHED"), rows);
            }
            return 0;
        }

        private static String cell(JsonNode node, String field) {
            return Table.cell(node.path(field).asText(""), 80);
        }
    }

    private static void printJson(CliContext context, JsonNode node) throws CliFailure {
        try {
            context.out().println(SafeText.JSON.writerWithDefaultPrettyPrinter().writeValueAsString(node));
        } catch (IOException impossible) {
            throw new CliFailure("cannot print the answer as JSON", CliFailure.FAILED);
        }
    }

    @TuiCommand(interaction = Interaction.LOCAL, effect = Effect.READ)
    @CommandLine.Command(name = "download", mixinStandardHelpOptions = true,
            description = {"Download one version of an Android package to <dir>/<name>-<version>.apk, newest version "
                    + "unless --version names one, after checking its SHA-256 against the digest the store lists.",
                    "A file whose digest differs is not kept."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits artifacts apk download --name qits-landing-kotlinapp --out ~/Downloads",
                    "  qits artifacts apk download --name qits-landing-kotlinapp --version 2026.1218.101500 --out .",
                    "",
                    "- --out is created when it is missing; an apk already there under the same name is replaced.",
                    "- The path written is printed."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The apk was written and its digest matched.",
                    "1:The package or version is unknown, the download failed, the digest differs or --out could not "
                            + "be written.",
                    HelpText.USAGE})
    public static class DownloadCommand extends PlatformCommand {

        @CommandLine.Option(names = "--name", paramLabel = "<apk>", required = true,
                description = "The package's name, as `qits artifacts apk list` gives it.")
        String name;

        @CommandLine.Option(names = "--version", paramLabel = "<version>",
                description = "The version to download. Default: the newest.")
        String version;

        @CommandLine.Option(names = "--out", paramLabel = "<dir>", required = true,
                description = "Where the apk is written, created when missing.")
        String out;

        @CommandLine.Option(names = "--artifacts-url", paramLabel = "<url>",
                description = "qits-artifacts' base URL, without /artifacts. Default: QITS_ARTIFACTS_URL, else "
                        + "https://registry.qits.<domain>.")
        String artifactsUrl;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            String wanted = plain(name, "--name");
            String pinned = version == null ? null : plain(version, "--version");
            if (out == null || out.isBlank()) {
                throw new CliFailure("Name the directory: --out <dir>.", CliFailure.USAGE);
            }
            Path dir;
            try {
                dir = Path.of(out.strip());
            } catch (InvalidPathException e) {
                throw new CliFailure("--out '" + out + "' is not a usable path.", CliFailure.USAGE);
            }
            ApkStore store = store(context, artifactsUrl);

            JsonNode versions = list(store.versions(wanted), "versions");
            JsonNode entry = null;
            for (JsonNode v : versions) {
                if (pinned == null || pinned.equals(v.path("version").asText())) {
                    entry = v;
                    break;
                }
            }
            if (entry == null) {
                throw new CliFailure(pinned == null ? "No version of " + wanted + " is published."
                        : wanted + " has no version " + pinned + ".", CliFailure.FAILED);
            }
            String resolved = plain(entry.path("version").asText(""), "the version the store lists");
            String digest = entry.path("digest").asText("");
            if (!digest.startsWith("sha256:") || digest.length() != "sha256:".length() + 64) {
                throw new CliFailure("qits-artifacts listed " + wanted + " " + resolved
                        + " without a sha256 digest, so it cannot be checked.", CliFailure.FAILED);
            }
            Path target = dir.resolve(wanted + "-" + resolved + ".apk");
            Path scratch;
            try {
                Files.createDirectories(dir);
                scratch = Files.createTempFile(dir, ".apk-", ".part");
            } catch (IOException e) {
                throw new CliFailure("Cannot write in " + dir + ": " + e.getMessage(), CliFailure.FAILED);
            }
            try {
                store.download(wanted, resolved, scratch);
                String actual = "sha256:" + sha256(scratch);
                if (!actual.equalsIgnoreCase(digest)) {
                    throw new CliFailure("The downloaded " + wanted + " " + resolved + " is " + actual
                            + ", not the " + digest + " the store lists; nothing was written.", CliFailure.FAILED);
                }
                Files.move(scratch, target, StandardCopyOption.REPLACE_EXISTING);
            } catch (IOException e) {
                throw new CliFailure("Cannot write " + target + ": " + e.getMessage(), CliFailure.FAILED);
            } finally {
                try {
                    Files.deleteIfExists(scratch);
                } catch (IOException ignored) {
                    // A scratch file left behind is untidy, not wrong.
                }
            }
            context.out().println(target);
            return 0;
        }

        private static String sha256(Path file) throws IOException {
            try (InputStream in = Files.newInputStream(file)) {
                MessageDigest digest = MessageDigest.getInstance("SHA-256");
                byte[] buffer = new byte[64 * 1024];
                for (int n; (n = in.read(buffer)) > 0; ) {
                    digest.update(buffer, 0, n);
                }
                return HexFormat.of().formatHex(digest.digest());
            } catch (NoSuchAlgorithmException impossible) {
                throw new IllegalStateException(impossible);
            }
        }
    }
}
