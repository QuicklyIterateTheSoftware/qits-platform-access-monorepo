package eu.wohlben.qits.cli.access.onboarding;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.networkaccess.NetworkAccessCommand;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.session.PlatformEndpoints;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.Console;
import java.io.PrintStream;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.function.Supplier;
import java.util.regex.Pattern;

/**
 * {@code qits onboarding} (qits-4233, epic qits-2749): one-time onboarding tokens.
 * <p>
 * Bare, it JOINS this workstation: it redeems a token on qits-public's {@code /onboarding/redeem},
 * with no sign-in, and brings the network-access companion up on the peer that answers, exactly as
 * {@code qits network-access up} does ({@link NetworkAccessCommand#join}): the key is made in the
 * companion's volume and never leaves it, and from then on {@code qits network-access status} keeps
 * the companion current. It is {@link Interaction#LOCAL}: it runs Docker on the caller's machine and
 * reads a secret.
 * <p>
 * {@code tokens mint|list|revoke} and {@code audit} are the admin's, on the private API with the
 * signed-in bearer. {@code mint} prints a secret and is LOCAL as well, as {@code users invite} is;
 * list, revoke and audit say PLAIN themselves, so the MCP service serves them.
 */
@TuiCommand(interaction = Interaction.LOCAL)
@CommandLine.Command(name = "onboarding", mixinStandardHelpOptions = true,
        subcommands = {OnboardingCommand.TokensCommand.class, OnboardingCommand.AuditCommand.class},
        description = {"Join this workstation to the platform's private network with a one-time onboarding token, "
                + "and manage those tokens.",
                "Bare, `qits onboarding` redeems the token (no sign-in needed) and brings the network-access "
                        + "companion up on the new device, exactly as `qits network-access up` does: the companion's "
                        + "key is made on this machine and never leaves it, and from then on `qits network-access "
                        + "status` keeps it current. Then sign in with `qits login`.",
                "The token comes from --token, else QITS_ONBOARDING_TOKEN, else a prompt that does not echo it. "
                        + "A device, workstation or person token works here; a target token does not (a target joins "
                        + "with its install line).",
                "tokens mint, list and revoke and audit are the admin's: they need a sign-in."},
        footerHeading = HelpText.EXAMPLES,
        footer = {"  QITS_ONBOARDING_TOKEN=<token> qits onboarding",
                "  qits onboarding --name laptop",
                "  qits onboarding --companion-image <image>:<version>",
                "",
                "- Needs Docker, checked before the token is spent: a token is single-use. The token is used only "
                        + "after Docker, the companion's image and its key are ready; a refusal (used, expired or "
                        + "revoked token, a name already taken, the platform busy) leaves nothing installed.",
                "- The companion's image: --companion-image when given (an image already in Docker); else the one "
                        + "network-access names, when a session can ask it; else the newest one on the public host "
                        + "(https://public.qits.<domain>/artifacts/public/companion/latest.json), downloaded, held to "
                        + "its sha256 and size, and loaded into Docker unless Docker has it already.",
                "- The public address is --public-url, else QITS_ONBOARDING_PUBLIC_BASE, else "
                        + "https://public.qits.<QITS_DOMAIN>/onboarding.",
                "- Prefer QITS_ONBOARDING_TOKEN or the prompt over --token: a command line is visible to "
                        + "every user of this machine. The token is never printed or logged.",
                "- --output and --onboarding-url apply to tokens and audit, before or after the command."},
        exitCodeListHeading = HelpText.EXIT_CODES,
        exitCodeList = {"0:Joined: the companion is up and healthy.",
                "1:The token was refused, the name is taken, the platform is busy (try again), docker failed, "
                        + "or the companion did not become healthy.",
                "2:Used wrongly: no token, not a token, a target token, no public address, or not on a "
                        + "workstation, or joined already.",
                "3:Docker is missing or not running."})
public class OnboardingCommand extends PlatformCommand {

    /** {@code qits_onb_<p|d|w|t>_} and 43 base64url characters: 54 in all. */
    private static final Pattern TOKEN = Pattern.compile("qits_onb_[pdwt]_[A-Za-z0-9_-]{43}");

    static final String TOKEN_VARIABLE = "QITS_ONBOARDING_TOKEN";
    static final String PUBLIC_BASE_VARIABLE = "QITS_ONBOARDING_PUBLIC_BASE";

    /** The terminal's prompt, which does not echo what is typed; null without a console. */
    static final Supplier<char[]> DEFAULT_PROMPT = () -> {
        Console console = System.console();
        return console == null ? null : console.readPassword("Onboarding token (not shown as you type): ");
    };

    /** How the token is asked for on a terminal; a test hands its own. */
    static Supplier<char[]> PROMPT = DEFAULT_PROMPT;

    @CommandLine.Option(names = "--onboarding-url", paramLabel = "<url>", scope = CommandLine.ScopeType.INHERIT,
            description = "The onboarding service's base URL, without /onboarding. Default: QITS_ONBOARDING_URL, "
                    + "else the session's idp address with `idp` swapped for `onboarding`.")
    String onboardingUrl;

    @CommandLine.Option(names = {"-o", "--output"}, paramLabel = "table|json", scope = CommandLine.ScopeType.INHERIT,
            description = "table (the default): for people. json: the answer as JSON, pretty-printed.")
    String output;

    @CommandLine.Option(names = "--token", paramLabel = "<token>",
            description = "The onboarding token. Default: QITS_ONBOARDING_TOKEN, else asked for on the terminal.")
    String token;

    @CommandLine.Option(names = "--name", paramLabel = "<label>",
            description = "The device's name, a DNS label. Default: this machine's short host name.")
    String name;

    @CommandLine.Option(names = "--public-url", paramLabel = "<url>",
            description = "The public onboarding base, with /onboarding. Default: QITS_ONBOARDING_PUBLIC_BASE, "
                    + "else https://public.qits.<QITS_DOMAIN>/onboarding.")
    String publicUrl;

    @CommandLine.Option(names = "--companion-image", paramLabel = "<image>:<version>",
            description = "The companion's image, already in Docker, instead of the one network-access or the "
                    + "public host names.")
    String companionImage;

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        String secret = token(context);
        String base = publicBase(publicUrl, context.env());
        OnboardingPublicApi api = new OnboardingPublicApi(base);
        String device = name == null || name.isBlank() ? NetworkAccessCommand.machineName() : name.strip();
        JsonNode[] redeemed = new JsonNode[1];
        NetworkAccessCommand.join(context, device, companionImage, origin(base), publicKey -> {
            JsonNode answer = api.redeem(secret, publicKey, device, OnboardingPublicApi.CLIENT);
            redeemed[0] = answer;
            // What the companion's configure takes, as GET /peers/{id}/tunnel answers it: kind and next are not part of it.
            ObjectNode tunnel = SafeText.JSON.createObjectNode();
            tunnel.set("peerId", answer.get("peerId"));
            tunnel.set("tunnelIp", answer.path("tunnelIp"));
            tunnel.set("edge", answer.get("edge"));
            return new NetworkAccessCommand.Enrolled(answer.path("peerId").asText(), device,
                    answer.path("tunnelIp").asText(""), tunnel);
        });
        next(context.out(), redeemed[0]);
        return 0;
    }

    /** What comes after the tunnel is up: the PERSON's registration, then the sign-in. */
    static void next(PrintStream out, JsonNode answer) {
        JsonNode next = answer == null ? null : answer.path("next");
        if (next == null) {
            return;
        }
        String register = next.path("register").asText("").strip();
        if (!register.isEmpty()) {
            out.println("Register your account: open " + SafeText.line(register) + " in a browser whose proxy "
                    + "auto-config URL is set as above, once.");
        }
        String idp = next.path("idp").asText("").strip();
        if (idp.isEmpty()) {
            String domain = answer.path("edge").path("domain").asText("").strip();
            idp = domain.isEmpty() ? "" : "https://idp.qits." + domain + "/idp";
        }
        out.println("Signed in? Run `qits login" + (idp.isEmpty() ? "" : " --idp-url " + SafeText.line(idp))
                + "` now.");
    }

    /** --token, else QITS_ONBOARDING_TOKEN, else the prompt; checked for its form, never shown. */
    String token(CliContext context) throws CliFailure {
        String given = token;
        if (given == null || given.isBlank()) {
            given = context.env().get(TOKEN_VARIABLE);
        }
        if ((given == null || given.isBlank()) && context.stdinIsTerminal()) {
            char[] typed = PROMPT.get();
            given = typed == null ? null : new String(typed);
        }
        if (given == null || given.isBlank()) {
            throw new CliFailure("No onboarding token: pass --token, set " + TOKEN_VARIABLE
                    + ", or run this in a terminal to be asked for it.", CliFailure.USAGE);
        }
        String stripped = given.strip();
        if (!TOKEN.matcher(stripped).matches()) {
            throw new CliFailure("That is not an onboarding token: one is qits_onb_, a kind letter, an underscore "
                    + "and 43 more characters (paste the whole token).", CliFailure.USAGE);
        }
        if (stripped.startsWith("qits_onb_t_")) {
            throw new CliFailure("That is a target's token: a target joins with its install line (System, "
                    + "Targets), not with `qits onboarding`. The token was not used.", CliFailure.USAGE);
        }
        return stripped;
    }

    /** {@code https://public.qits.<domain>} of the public base: where qits-artifacts serves the companion too. */
    static String origin(String base) throws CliFailure {
        try {
            java.net.URI uri = java.net.URI.create(base);
            if (uri.getScheme() == null || uri.getHost() == null) {
                throw new IllegalArgumentException("no scheme or host");
            }
            return uri.getScheme() + "://" + uri.getHost() + (uri.getPort() == -1 ? "" : ":" + uri.getPort());
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + SafeText.line(base) + "' is not a usable public address: pass --public-url "
                    + "https://public.qits.<domain>/onboarding.", CliFailure.USAGE);
        }
    }

    /** --public-url, else QITS_ONBOARDING_PUBLIC_BASE, else https://public.qits.<QITS_DOMAIN>/onboarding. */
    static String publicBase(String flag, Map<String, String> env) throws CliFailure {
        String told = flag != null && !flag.isBlank() ? flag : env.get(PUBLIC_BASE_VARIABLE);
        if (told != null && !told.isBlank()) {
            String trimmed = told.strip();
            while (trimmed.endsWith("/")) {
                trimmed = trimmed.substring(0, trimmed.length() - 1);
            }
            return trimmed;
        }
        String domain = env.get("QITS_DOMAIN");
        if (domain == null || domain.isBlank()) {
            throw new CliFailure("No platform named: pass --public-url (https://public.qits.<domain>/onboarding), "
                    + "or set " + PUBLIC_BASE_VARIABLE + " or QITS_DOMAIN.", CliFailure.USAGE);
        }
        return "https://public.qits." + PlatformEndpoints.domain(env) + "/onboarding";
    }

    boolean json() throws CliFailure {
        if (output == null || output.isBlank() || output.equalsIgnoreCase("table")) {
            return false;
        }
        if (output.equalsIgnoreCase("json")) {
            return true;
        }
        throw new CliFailure("--output is table or json, not '" + output + "'.", CliFailure.USAGE);
    }

    /** The private doors, with this home's credential. */
    OnboardingApi api(CliContext context) throws CliFailure, InterruptedException {
        return new OnboardingApi(new PlatformClient(context.credential()),
                PlatformUrls.onboarding(onboardingUrl, context.env(), context.idpUrl()));
    }

    static void printJson(PrintStream out, JsonNode node) throws CliFailure {
        try {
            out.println(SafeText.JSON.writerWithDefaultPrettyPrinter().writeValueAsString(node));
        } catch (JsonProcessingException impossible) {
            throw new CliFailure("cannot print the answer as JSON", CliFailure.FAILED);
        }
    }

    static String text(JsonNode node, String field) {
        JsonNode value = node.path(field);
        return value.isValueNode() && !value.isNull() ? value.asText() : "";
    }

    /** A kind as the service spells it, from any case; null stays null. */
    static String kind(String value, boolean required) throws CliFailure {
        if (value == null || value.isBlank()) {
            if (required) {
                throw new CliFailure("--kind is person, device, workstation or target.", CliFailure.USAGE);
            }
            return null;
        }
        String upper = value.strip().toUpperCase(Locale.ROOT);
        if (!List.of("PERSON", "DEVICE", "WORKSTATION", "TARGET").contains(upper)) {
            throw new CliFailure("--kind is person, device, workstation or target, not '" + SafeText.line(value)
                    + "'.", CliFailure.USAGE);
        }
        return upper;
    }

    @CommandLine.Command(name = "tokens", mixinStandardHelpOptions = true,
            subcommands = {MintCommand.class, ListCommand.class, RevokeCommand.class},
            description = {"The one-time onboarding tokens: mint one, list them, revoke one that is still active."})
    public static class TokensCommand implements Runnable {

        @CommandLine.ParentCommand
        OnboardingCommand parent;

        @CommandLine.Spec
        CommandLine.Model.CommandSpec spec;

        @Override
        public void run() {
            throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
        }
    }

    @CommandLine.Command(name = "mint", mixinStandardHelpOptions = true,
            description = {"Mint a one-time onboarding token, and print it with its page and its line, once.",
                    "PERSON: someone new, sponsored by you until they register. DEVICE and WORKSTATION: a machine "
                            + "of yours (or of --owner-user-id). TARGET: an execution target qits-system knows "
                            + "(--target-id); its install line from System, Targets carries such a token already.",
                    "The token, the page (the token in its #t= fragment) and the line are printed on stdout and "
                            + "nowhere else: hand them over privately. Single use; it expires after --ttl. Needs "
                            + "qits:admin."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits onboarding tokens mint --kind device --label laptop",
                    "  qits onboarding tokens mint --kind person --label jan --ttl 72h",
                    "  qits onboarding tokens mint --kind target --label lab --target-id <target id>",
                    "  qits onboarding tokens mint --kind device --label phone -o json",
                    "",
                    "- -o json prints the service's answer: id, kind, label, state, expiresAt, token, pageUrl, "
                            + "redeemUrl and line.",
                    "- Not served by the qits MCP server: the token would land in a transcript."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE,
                    "1:The service refused (HTTP 400 names the broken rule, 403: not qits:admin), or cannot be reached.",
                    HelpText.USAGE})
    @TuiCommand(interaction = Interaction.LOCAL)
    public static class MintCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TokensCommand tokens;

        @CommandLine.Option(names = "--kind", paramLabel = "person|device|workstation|target", required = true,
                description = "Who or what the token is for.")
        String kind;

        @CommandLine.Option(names = "--label", paramLabel = "<label>", required = true,
                description = "What the token is for, as lists show it: 1 to 64 characters.")
        String label;

        @CommandLine.Option(names = "--ttl", paramLabel = "<duration>",
                description = "How long the token lasts, from 1h to 168h (e.g. 24h). Default: the service's, 24h.")
        String ttl;

        @CommandLine.Option(names = "--target-id", paramLabel = "<id>",
                description = "TARGET only, and required there: the target the token joins.")
        String targetId;

        @CommandLine.Option(names = "--owner-user-id", paramLabel = "<user id>",
                description = "DEVICE and WORKSTATION only: whose device it is. Default: yours.")
        String ownerUserId;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            OnboardingCommand parent = tokens.parent;
            boolean json = parent.json();
            String spelled = kind(kind, true);
            if (label == null || label.isBlank()) {
                throw new CliFailure("--label must say what the token is for.", CliFailure.USAGE);
            }
            if ("TARGET".equals(spelled) != (targetId != null && !targetId.isBlank())) {
                throw new CliFailure("--target-id goes with --kind target, and a target token needs one.",
                        CliFailure.USAGE);
            }
            JsonNode minted = parent.api(context).mint(spelled, label.strip(), blankToNull(ttl), blankToNull(targetId),
                    blankToNull(ownerUserId));
            String secret = text(minted, "token");
            if (secret.isEmpty()) {
                throw new CliFailure("The service minted a token, but its answer carries none.", CliFailure.FAILED);
            }
            if (json) {
                printJson(context.out(), minted);
                return 0;
            }
            PrintStream out = context.out();
            out.println("token    " + secret);
            out.println("page     " + SafeText.line(text(minted, "pageUrl")));
            out.println("line     " + SafeText.line(text(minted, "line")));
            out.println("expires  " + Table.time(text(minted, "expiresAt")));
            context.err().println("Onboarding token " + SafeText.line(text(minted, "id")) + " ("
                    + SafeText.line(text(minted, "kind")) + "): shown only this once, single use. Hand it over "
                    + "privately; `qits onboarding tokens revoke " + SafeText.line(text(minted, "id"))
                    + "` withdraws it while it is unused.");
            return 0;
        }
    }

    @CommandLine.Command(name = "list", mixinStandardHelpOptions = true,
            description = {"List the onboarding tokens, newest first: label, kind, state, who minted it and when, "
                    + "when it expires, and the device it was redeemed for. Never the token itself.",
                    "Needs qits:admin, qits:system or qits:agent."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits onboarding tokens list",
                    "  qits onboarding tokens list --state active --kind device",
                    "  qits onboarding tokens list -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(interaction = Interaction.PLAIN, effect = Effect.READ)
    public static class ListCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TokensCommand tokens;

        @CommandLine.Option(names = "--state", paramLabel = "active|redeemed|expired|revoked",
                description = "Only the tokens in this state.")
        String state;

        @CommandLine.Option(names = "--kind", paramLabel = "person|device|workstation|target",
                description = "Only the tokens of this kind.")
        String kind;

        @CommandLine.Option(names = "--limit", paramLabel = "<n>",
                description = "At most this many, 1 to 1000. Default: the service's, 100.")
        Integer limit;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            OnboardingCommand parent = tokens.parent;
            boolean json = parent.json();
            String wanted = null;
            if (state != null && !state.isBlank()) {
                wanted = state.strip().toUpperCase(Locale.ROOT);
                if (!List.of("ACTIVE", "REDEEMED", "EXPIRED", "REVOKED").contains(wanted)) {
                    throw new CliFailure("--state is active, redeemed, expired or revoked, not '"
                            + SafeText.line(state) + "'.", CliFailure.USAGE);
                }
            }
            JsonNode answer = parent.api(context).tokens(wanted, kind(kind, false), limit);
            if (json) {
                printJson(context.out(), answer);
                return 0;
            }
            JsonNode all = answer.path("tokens");
            if (!all.isArray() || all.isEmpty()) {
                context.out().println("No onboarding tokens.");
                return 0;
            }
            List<List<String>> rows = new ArrayList<>();
            for (JsonNode t : all) {
                rows.add(List.of(Table.cell(text(t, "id"), 36), Table.cell(text(t, "label"), 32),
                        Table.cell(text(t, "kind"), 11), Table.cell(text(t, "state"), 8),
                        Table.cell(text(t, "mintedBy"), 24), Table.time(text(t, "mintedAt")),
                        Table.time(text(t, "expiresAt")), Table.time(text(t, "redeemedAt")),
                        Table.cell(text(t, "peerName").isEmpty() ? text(t, "peerId") : text(t, "peerName"), 36)));
            }
            Table.print(context.out(), "", List.of("ID", "LABEL", "KIND", "STATE", "MINTED BY", "MINTED", "EXPIRES",
                    "REDEEMED", "PEER"), rows);
            return 0;
        }
    }

    @CommandLine.Command(name = "revoke", mixinStandardHelpOptions = true,
            description = {"Revoke an onboarding token that is still active, so it can never be redeemed.",
                    "A token already redeemed is not revoked here: revoke its device on the network-access page "
                            + "(or with `qits network-access`). Needs qits:admin."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits onboarding tokens revoke <id>", "  qits onboarding tokens revoke <id> -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE,
                    "1:No such token, the token is not active (redeemed, expired or revoked), the service refused, "
                            + "or it cannot be reached.",
                    HelpText.USAGE})
    @TuiCommand(interaction = Interaction.PLAIN)
    public static class RevokeCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TokensCommand tokens;

        @CommandLine.Parameters(index = "0", paramLabel = "<id>", description = "The token's id, as list shows it.")
        String id;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            OnboardingCommand parent = tokens.parent;
            boolean json = parent.json();
            if (id == null || id.isBlank()) {
                throw new CliFailure("Name the token: qits onboarding tokens revoke <id>.", CliFailure.USAGE);
            }
            JsonNode revoked;
            try {
                revoked = parent.api(context).revoke(id);
            } catch (CliFailure refused) {
                if (refused.status() == 404) {
                    throw CliFailure.refused("No onboarding token " + SafeText.line(id.strip()) + ".", 404);
                }
                if (refused.status() == 409) {
                    throw CliFailure.refused("Onboarding token " + SafeText.line(id.strip()) + " is not active: it "
                            + "was redeemed, has expired or is revoked already. A redeemed token's device is revoked "
                            + "on the network-access page.", 409);
                }
                throw refused;
            }
            if (json) {
                printJson(context.out(), revoked);
                return 0;
            }
            context.out().println("Revoked onboarding token " + SafeText.line(text(revoked, "id")) + " ("
                    + SafeText.line(text(revoked, "label")) + "): " + SafeText.line(text(revoked, "state")));
            return 0;
        }
    }

    @CommandLine.Command(name = "audit", mixinStandardHelpOptions = true,
            description = {"Show the onboarding audit, newest first: every mint, revoke, redeem and hand-over, who "
                    + "did it and how it ended.",
                    "Needs qits:admin or qits:system."},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits onboarding audit", "  qits onboarding audit --token-id <id>",
                    "  qits onboarding audit --limit 20 -o json"},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    @TuiCommand(interaction = Interaction.PLAIN, effect = Effect.READ)
    public static class AuditCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        OnboardingCommand parent;

        @CommandLine.Option(names = "--token-id", paramLabel = "<id>", description = "Only this token's entries.")
        String tokenId;

        @CommandLine.Option(names = "--limit", paramLabel = "<n>",
                description = "At most this many, 1 to 1000. Default: the service's, 100.")
        Integer limit;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            boolean json = parent.json();
            JsonNode answer = parent.api(context).audit(blankToNull(tokenId), limit);
            if (json) {
                printJson(context.out(), answer);
                return 0;
            }
            JsonNode entries = answer.path("entries");
            if (!entries.isArray() || entries.isEmpty()) {
                context.out().println("No audit entries.");
                return 0;
            }
            List<List<String>> rows = new ArrayList<>();
            for (JsonNode e : entries) {
                rows.add(List.of(Table.time(text(e, "at")), Table.cell(text(e, "operation"), 8),
                        Table.cell(text(e, "outcome"), 8), Table.cell(text(e, "kind"), 11),
                        Table.cell(text(e, "tokenId"), 36), Table.cell(text(e, "actor"), 32),
                        Table.cell(text(e, "reason"), 16), Table.cell(text(e, "detail"), 60)));
            }
            Table.print(context.out(), "", List.of("AT", "OPERATION", "OUTCOME", "KIND", "TOKEN", "ACTOR", "REASON",
                    "DETAIL"), rows);
            return 0;
        }
    }

    private static String blankToNull(String value) {
        return value == null || value.isBlank() ? null : value.strip();
    }
}
