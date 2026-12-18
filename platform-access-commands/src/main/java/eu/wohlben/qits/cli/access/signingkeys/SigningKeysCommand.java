package eu.wohlben.qits.cli.access.signingkeys;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.access.release.ReleaseOption;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.FileAlreadyExistsException;
import java.nio.file.Files;
import java.nio.file.InvalidPathException;
import java.nio.file.Path;
import java.nio.file.attribute.FileAttribute;
import java.nio.file.attribute.PosixFilePermission;
import java.nio.file.attribute.PosixFilePermissions;
import java.util.Base64;
import java.util.Set;

/**
 * {@code qits signing-keys} (epic qits-2397, qits-4180): the platform's Android signing key, held
 * sealed by qits-release. {@code show} reads which key is stored, never the key. {@code generate} and
 * {@code export} are a person's acts at their own terminal, so neither is an MCP tool: an agent must
 * never generate or hold the key, and the service refuses an agent's token for both.
 */
@CommandLine.Command(name = "signing-keys", mixinStandardHelpOptions = true,
        subcommands = {SigningKeysCommand.ShowCommand.class, SigningKeysCommand.GenerateCommand.class,
                SigningKeysCommand.ExportCommand.class},
        description = "The platform's Android signing key. show names the stored key by its fingerprint, "
                + "generate makes it once, export writes it to a local directory. The key is never replaced.")
public class SigningKeysCommand implements Runnable {

    static final String KEYSTORE_FILE = "qits-android-signing.p12";
    static final String PASSWORD_FILE = "qits-android-signing.password";

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @CommandLine.Mixin
    ReleaseOption release = new ReleaseOption();

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    private static String cell(JsonNode node, String field) {
        return Table.cell(node.path(field).asText(""), 100);
    }

    private static void describe(CliContext context, JsonNode key) {
        context.out().println("Fingerprint (SHA-256): " + SafeText.line(key.path("certificateSha256").asText("")));
        context.out().println("Source:                " + cell(key, "source"));
        context.out().println("Created at:            " + Table.time(key.path("createdAt").asText(null)));
        context.out().println("Created by:            " + cell(key, "createdBy"));
    }

    /** One line from the caller's input, null at its end. */
    private static String readLine(CliContext context) throws CliFailure {
        try {
            return new BufferedReader(new InputStreamReader(context.in(), StandardCharsets.UTF_8)).readLine();
        } catch (IOException e) {
            throw new CliFailure("Cannot read your answer: " + e.getMessage(), CliFailure.FAILED);
        }
    }

    @TuiCommand(effect = Effect.READ)
    @CommandLine.Command(name = "show", mixinStandardHelpOptions = true,
            description = {"Show the Android signing key the platform holds: its certificate fingerprint, whether it "
                    + "was generated or imported, when and by whom. Never the key itself."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits signing-keys show",
                    "  qits signing-keys show -o json",
                    "",
                    "- Without a stored key it says so and exits 1."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, "1:No key is stored, or the platform refused.", HelpText.USAGE})
    public static class ShowCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        SigningKeysCommand parent;

        @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json",
                description = "table (the default) or json: the service's answer.")
        String output;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = json(output);
            JsonNode key;
            try {
                key = SigningKeysApi.connect(context, parent.release.releaseUrl).get();
            } catch (CliFailure refusal) {
                if (refusal.status() == 404) {
                    throw new CliFailure("No Android signing key is stored yet. A person with an admin sign-in "
                            + "makes one with `qits signing-keys generate`.", CliFailure.FAILED);
                }
                throw refusal;
            }
            if (json) {
                try {
                    context.out().println(SafeText.JSON.writerWithDefaultPrettyPrinter().writeValueAsString(key));
                } catch (IOException impossible) {
                    throw new CliFailure("cannot print the answer as JSON", CliFailure.FAILED);
                }
            } else {
                describe(context, key);
            }
            return 0;
        }
    }

    @TuiCommand(interaction = Interaction.LOCAL)
    @CommandLine.Command(name = "generate", mixinStandardHelpOptions = true,
            description = {"Generate the platform's Android signing key, once: RSA 4096, a certificate valid 50 years, "
                    + "sealed at rest in qits-release. A key that is stored is never replaced.",
                    "Only a person's admin sign-in may do this; an agent's token is refused."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits signing-keys generate",
                    "  qits signing-keys generate --yes",
                    "",
                    "- Without --yes it asks for a yes first; the answer comes from standard input.",
                    "- It prints the new key's fingerprint."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:The key was generated.",
                    "1:A key is stored already, the service has no sealing key, the platform refused, or the "
                            + "confirmation was not a yes.",
                    HelpText.USAGE})
    public static class GenerateCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        SigningKeysCommand parent;

        @CommandLine.Option(names = "--yes", description = "Do not ask for the confirmation.")
        boolean yes;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            SigningKeysApi api = SigningKeysApi.connect(context, parent.release.releaseUrl);
            if (!yes) {
                context.out().println("This generates the platform's Android signing key. Apps signed with it can "
                        + "only ever be updated by apps signed with it, and a stored key is never replaced.");
                context.out().print("Type yes to generate it: ");
                context.out().flush();
                String answer = readLine(context);
                if (answer == null || !answer.strip().equalsIgnoreCase("yes")) {
                    throw new CliFailure("Nothing was generated.", CliFailure.FAILED);
                }
            }
            JsonNode key = api.create();
            context.out().println("Generated the Android signing key.");
            describe(context, key);
            return 0;
        }
    }

    @TuiCommand(interaction = Interaction.LOCAL)
    @CommandLine.Command(name = "export", mixinStandardHelpOptions = true,
            description = {"Write the Android signing key to <dir>: " + KEYSTORE_FILE + " (a PKCS#12 keystore, alias "
                    + "qits-release) and " + PASSWORD_FILE + ". Both are created readable by you alone (mode 0600), "
                    + "and an existing file is never overwritten.",
                    "The key is handed only to a person who names its fingerprint: type it back when asked, or pass "
                            + "it with --confirm. Every export is recorded with your name. An agent's token is refused."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits signing-keys export --out ~/keys",
                    "  qits signing-keys export --out ~/keys --confirm 17:AF:43:...",
                    "",
                    "- --out is created when it is missing.",
                    "- The paths written are printed."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {"0:Both files were written.",
                    "1:No key is stored, the fingerprint did not match, a file exists already, the platform refused "
                            + "or --out could not be written.",
                    HelpText.USAGE})
    public static class ExportCommand extends PlatformCommand {

        private static final FileAttribute<Set<PosixFilePermission>> OWNER_ONLY =
                PosixFilePermissions.asFileAttribute(PosixFilePermissions.fromString("rw-------"));

        @CommandLine.ParentCommand
        SigningKeysCommand parent;

        @CommandLine.Option(names = "--out", paramLabel = "<dir>", required = true,
                description = "Where the two files are written, created when missing.")
        String out;

        @CommandLine.Option(names = "--confirm", paramLabel = "<sha256>",
                description = "The stored key's fingerprint, as `qits signing-keys show` prints it. Without it you "
                        + "are asked to type it.")
        String confirm;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            if (out == null || out.isBlank()) {
                throw new CliFailure("Name the directory: --out <dir>.", CliFailure.USAGE);
            }
            Path dir;
            try {
                dir = Path.of(out.strip());
            } catch (InvalidPathException e) {
                throw new CliFailure("--out '" + out + "' is not a usable path.", CliFailure.USAGE);
            }
            Path keystore = dir.resolve(KEYSTORE_FILE);
            Path password = dir.resolve(PASSWORD_FILE);
            // Before anything leaves the platform: a key that cannot be written is not worth an export record.
            for (Path file : new Path[]{keystore, password}) {
                if (Files.exists(file, java.nio.file.LinkOption.NOFOLLOW_LINKS)) {
                    throw new CliFailure(file + " exists already; nothing was exported. Move it away first.",
                            CliFailure.FAILED);
                }
            }
            SigningKeysApi api = SigningKeysApi.connect(context, parent.release.releaseUrl);
            String fingerprint = confirm == null ? null : confirm.strip();
            if (fingerprint == null || fingerprint.isEmpty()) {
                JsonNode key;
                try {
                    key = api.get();
                } catch (CliFailure refusal) {
                    if (refusal.status() == 404) {
                        throw new CliFailure("No Android signing key is stored; there is nothing to export.",
                                CliFailure.FAILED);
                    }
                    throw refusal;
                }
                context.out().println("The stored key's fingerprint is "
                        + SafeText.line(key.path("certificateSha256").asText("")) + ".");
                context.out().print("Type it to export the key: ");
                context.out().flush();
                String typed = readLine(context);
                if (typed == null || typed.isBlank()) {
                    throw new CliFailure("No fingerprint was typed; nothing was exported.", CliFailure.FAILED);
                }
                fingerprint = typed.strip();
            }

            JsonNode answer = api.export(fingerprint);
            byte[] keystoreBytes;
            try {
                keystoreBytes = Base64.getMimeDecoder().decode(answer.path("keystore").asText(""));
            } catch (IllegalArgumentException e) {
                throw new CliFailure("qits-release answered with a keystore that is not base64.", CliFailure.FAILED);
            }
            String secret = answer.path("password").asText("");
            if (keystoreBytes.length == 0 || secret.isEmpty()) {
                throw new CliFailure("qits-release answered without a keystore or a password.", CliFailure.FAILED);
            }
            try {
                Files.createDirectories(dir);
                writeNew(keystore, keystoreBytes);
                try {
                    writeNew(password, (secret + "\n").getBytes(StandardCharsets.UTF_8));
                } catch (IOException | RuntimeException e) {
                    Files.deleteIfExists(keystore);
                    throw e;
                }
            } catch (FileAlreadyExistsException e) {
                throw new CliFailure(e.getFile() + " exists already; it was not overwritten.", CliFailure.FAILED);
            } catch (IOException | UnsupportedOperationException e) {
                throw new CliFailure("Cannot write in " + dir + ": " + e.getMessage(), CliFailure.FAILED);
            }
            context.out().println(keystore);
            context.out().println(password);
            return 0;
        }

        /** Created with mode 0600 from the start, never overwriting: it is not readable by others even briefly. */
        private static void writeNew(Path file, byte[] bytes) throws IOException {
            Files.createFile(file, OWNER_ONLY);
            try (OutputStream sink = Files.newOutputStream(file)) {
                sink.write(bytes);
            } catch (IOException | RuntimeException e) {
                Files.deleteIfExists(file);
                throw e;
            }
        }
    }
}
