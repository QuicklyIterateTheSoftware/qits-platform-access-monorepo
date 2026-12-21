package eu.wohlben.qits.cli.access.registry;

import eu.wohlben.qits.cli.access.platform.CompanionProxy;

import java.net.InetSocketAddress;
import java.util.ArrayList;
import java.util.List;
import java.util.Set;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * The CLI's own blocks in {@code ~/.npmrc}, {@code ~/.m2/settings.xml}, the go env file and
 * {@code ~/.netrc}. Pure text in, text out.
 * <p>
 * Everything outside the blocks stays as it was, byte for byte, unless {@code removeStale} asks to
 * drop the old {@code *.dev.localhost} registries and foreign entries that use the ids or keys the
 * blocks own. Without it, such entries stay and a warning names them.
 * <p>
 * While {@code access.json} names the network-access companion's proxy (qits-2810), the blocks also
 * route npm and Maven through it: {@code https-proxy} and {@code noproxy} in the npm block, and a
 * third Maven block in {@code <proxies>}. Only the https settings name it, since the companion
 * serves CONNECT alone. With no proxy those lines are simply not written, so a {@code down} takes
 * them away on the next write. A proxy setting of the person's own outside the blocks is never
 * dropped, {@code removeStale} or not: a warning names it and says which one wins.
 */
public final class ManagedBlocks {

    static final String BEGIN = ">>> qits registry-login: managed by the qits CLI, edits here are replaced >>>";
    static final String END = "<<< qits registry-login <<<";

    /** The mirror the repositories' {@code qits-maven} repository resolves through. */
    public static final String MIRROR_ID = "qits-maven-host";
    /** The repository id the poms declare. Its server also gets the header, for a build without the mirror. */
    public static final String REPOSITORY_ID = "qits-maven";
    private static final Set<String> MAVEN_IDS = Set.of(MIRROR_ID, REPOSITORY_ID);

    /** The Maven proxy the companion's block declares. */
    public static final String PROXY_ID = "qits-network-access";
    /**
     * The Maven proxy's {@code <protocol>}: the scheme of the repositories it carries, not how the
     * proxy itself is spoken to (always plain HTTP, with CONNECT for TLS). Measured on qits-2810 with
     * the wrapper's Maven 3.9.12 against a logging CONNECT proxy: {@code dependency:get} from Maven
     * Central (https) sent its CONNECTs through the proxy with {@code https}, and with {@code http}
     * as well (the resolver falls back to an http proxy); none without the block. {@code https} says
     * what is meant.
     */
    static final String PROXY_PROTOCOL = "https";
    /** Loopback stays direct: a build's own test servers, and the companion itself. */
    static final String NPM_NO_PROXY = "localhost,127.0.0.1,::1";
    static final String MAVEN_NO_PROXY = "localhost|127.0.0.1|[::1]";

    /** The old registries {@code --remove-stale} drops; the Docker config uses it too. */
    static final String STALE_HOST = ".dev.localhost";

    private ManagedBlocks() {
    }

    /** The new text and what the caller should tell the person. */
    public record Result(String text, List<String> warnings) {
    }

    // ---------------------------------------------------------------- npm

    /** An npm key that sets a proxy, outside the block: the person's, and never dropped. */
    private static final Pattern NPM_PROXY_KEY = Pattern.compile("(?i)^(https[-_]proxy|proxy|no[-_]?proxy)\\s*=");

    /**
     * @param keys  scheme-less registry prefixes, {@code //registry.qits.example/artifacts/npm/npm/}
     * @param proxy the companion's address from {@code access.json}, or null for no proxy lines
     */
    public static Result npmrc(String existing, List<String> keys, String token, String proxy, boolean removeStale) {
        String text = existing == null ? "" : existing;
        List<String> warnings = new ArrayList<>();
        List<String> lines = new ArrayList<>(text.lines().toList());

        int begin = -1;
        int end = -1;
        for (int i = 0; i < lines.size(); i++) {
            String line = lines.get(i).strip();
            if (begin < 0 && line.equals("# " + BEGIN)) {
                begin = i;
            } else if (begin >= 0 && line.equals("# " + END)) {
                end = i;
                break;
            }
        }
        List<String> block = new ArrayList<>();
        block.add("# " + BEGIN);
        keys.forEach(key -> block.add(key + ":_authToken=" + token));
        String companion = proxyUrl(proxy);
        if (companion != null) {
            // npm takes the last of two equal keys, so these follow everything the block sets.
            block.add("https-proxy=" + companion);
            block.add("noproxy=" + NPM_NO_PROXY);
        }
        block.add("# " + END);

        List<String> out = new ArrayList<>();
        for (int i = 0; i < lines.size(); i++) {
            if (begin >= 0 && end >= 0 && i >= begin && i <= end) {
                if (i == begin) {
                    out.addAll(block);
                }
                continue;
            }
            String line = lines.get(i);
            String trimmed = line.strip();
            boolean comment = trimmed.startsWith("#") || trimmed.startsWith(";");
            boolean stale = !comment && trimmed.contains(STALE_HOST);
            boolean ours = !comment && keys.stream().anyMatch(trimmed::startsWith);
            if (removeStale && (stale || ours)) {
                continue;
            }
            Matcher proxyKey = comment ? null : NPM_PROXY_KEY.matcher(trimmed);
            if (proxyKey != null && proxyKey.find()) {
                warnings.add(npmProxyWarning(proxyKey.group(1).toLowerCase(java.util.Locale.ROOT), i + 1,
                        begin >= 0 && end >= 0 && i > end, companion != null));
            }
            if (stale) {
                warnings.add("~/.npmrc has a line for an old *.dev.localhost registry; --remove-stale drops it.");
            } else if (ours) {
                warnings.add("~/.npmrc has a line outside the qits block for a registry the block sets; "
                        + "--remove-stale drops it.");
            }
            out.add(line);
        }
        if (begin < 0 || end < 0) {
            if (!out.isEmpty() && !out.getLast().isBlank()) {
                out.add("");
            }
            out.addAll(block);
        }
        return new Result(String.join("\n", out) + "\n", warnings.stream().distinct().toList());
    }

    /** What a proxy line of the person's own means next to the block, which wins and why. */
    private static String npmProxyWarning(String key, int line, boolean afterBlock, boolean companion) {
        String where = "~/.npmrc has `" + key + "` on line " + line + ", outside the qits block";
        if (!companion) {
            return where + ": npm uses it as it is. It stays; the block names a proxy only while the "
                    + "network-access companion runs.";
        }
        if (key.equals("proxy")) {
            return where + ": npm sends plain-http requests through it. It stays; the block sets only "
                    + "https-proxy and noproxy, to the network-access companion.";
        }
        return where + (afterBlock
                ? ": npm takes the last value in the file, so it wins over the block's network-access "
                        + "companion. It stays; delete it, or move it above the block, to let the block's win."
                : ": the block's, later in the file, wins while the network-access companion runs. It stays.");
    }

    /** {@code proxy} as a URL npm takes, {@code http://} added when it has no scheme; null for none. */
    static String proxyUrl(String proxy) {
        if (proxy == null || proxy.isBlank() || CompanionProxy.address(proxy.strip()) == null) {
            return null;
        }
        String value = proxy.strip();
        return value.contains("://") ? value : "http://" + value;
    }

    // ---------------------------------------------------------------- Go

    /** The go env keys the Go block sets. */
    static final List<String> GO_KEYS = List.of("GOPROXY", "GONOSUMDB", "GOAUTH");

    /**
     * The go env file ({@code go env -w} writes the same file; it keeps comment lines and lines it does
     * not set, and the go command takes the last of two equal keys). The block sets {@code GOPROXY},
     * {@code GONOSUMDB} and {@code GOAUTH=netrc}: the platform's modules have no entry in the public
     * checksum database, and the token reaches go through the netrc block.
     *
     * @param goProxy   the GOPROXY list, hosted modules first, then the mirror's cache, then {@code off}
     * @param noSumDb   the platform's module prefix, {@code qits.<domain>}
     */
    public static Result goEnv(String existing, String goProxy, String noSumDb, boolean removeStale) {
        List<String> block = new ArrayList<>();
        block.add("# " + BEGIN);
        block.add("GOPROXY=" + goProxy);
        block.add("GONOSUMDB=" + noSumDb);
        block.add("GOAUTH=netrc");
        block.add("# " + END);
        List<String> warnings = new ArrayList<>();
        String text = lineBlock(existing, block, removeStale, (line, afterBlock) -> {
            int eq = line.indexOf('=');
            String key = eq < 0 ? "" : line.substring(0, eq).strip();
            if (!GO_KEYS.contains(key)) {
                return false;
            }
            warnings.add("The go env file sets " + key + " outside the qits block"
                    + (afterBlock ? ", after it, so go uses that one" : ", before it, so go uses the block's")
                    + "; --remove-stale drops it.");
            return true;
        });
        return new Result(text, warnings.stream().distinct().toList());
    }

    /**
     * {@code ~/.netrc}: one {@code machine <host> login oauth2 password <token>} line per registry
     * host, which go sends as HTTP Basic (the edge takes the token as the password of any user).
     */
    public static Result netrc(String existing, List<String> hosts, String token, boolean removeStale) {
        List<String> block = new ArrayList<>();
        block.add("# " + BEGIN);
        hosts.forEach(host -> block.add("machine " + host + " login oauth2 password " + token));
        block.add("# " + END);
        List<String> warnings = new ArrayList<>();
        String text = lineBlock(existing, block, removeStale, (line, afterBlock) -> {
            List<String> fields = List.of(line.strip().split("\\s+"));
            int machine = fields.indexOf("machine");
            if (machine < 0 || machine + 1 >= fields.size() || !hosts.contains(fields.get(machine + 1))) {
                return false;
            }
            warnings.add("~/.netrc has an entry for " + fields.get(machine + 1) + " outside the qits block; "
                    + "--remove-stale drops it.");
            return true;
        });
        return new Result(text, warnings.stream().distinct().toList());
    }

    /** Whether a line outside the block is one of the block's own; it adds its warning when it is. */
    private interface Foreign {
        boolean test(String line, boolean afterBlock);
    }

    /**
     * A {@code #}-commented block in a line file: replaced where it is, else appended. A line outside
     * it that {@code ours} claims is dropped with {@code removeStale}, and kept otherwise.
     */
    private static String lineBlock(String existing, List<String> block, boolean removeStale, Foreign ours) {
        List<String> lines = new ArrayList<>((existing == null ? "" : existing).lines().toList());
        int begin = -1;
        int end = -1;
        for (int i = 0; i < lines.size(); i++) {
            String line = lines.get(i).strip();
            if (begin < 0 && line.equals("# " + BEGIN)) {
                begin = i;
            } else if (begin >= 0 && line.equals("# " + END)) {
                end = i;
                break;
            }
        }
        boolean found = begin >= 0 && end >= 0;
        List<String> out = new ArrayList<>();
        for (int i = 0; i < lines.size(); i++) {
            if (found && i >= begin && i <= end) {
                if (i == begin) {
                    out.addAll(block);
                }
                continue;
            }
            String line = lines.get(i);
            boolean comment = line.strip().startsWith("#");
            if (!comment && ours.test(line, found && i > end) && removeStale) {
                continue;
            }
            out.add(line);
        }
        if (!found) {
            if (!out.isEmpty() && !out.getLast().isBlank()) {
                out.add("");
            }
            out.addAll(block);
        }
        return String.join("\n", out) + "\n";
    }

    /**
     * A line file (npm's, the go env file, netrc) without its {@code #}-commented block, for {@code qits
     * offboarding}: every line outside it stays as it is, and the blank line the block was appended
     * after goes with it when the block ended the file. {@code existing} itself when there is no block.
     */
    public static String withoutLineBlock(String existing) {
        String text = existing == null ? "" : existing;
        List<String> lines = new ArrayList<>(text.lines().toList());
        int begin = -1;
        int end = -1;
        for (int i = 0; i < lines.size(); i++) {
            String line = lines.get(i).strip();
            if (begin < 0 && line.equals("# " + BEGIN)) {
                begin = i;
            } else if (begin >= 0 && line.equals("# " + END)) {
                end = i;
                break;
            }
        }
        if (begin < 0 || end < 0) {
            return text;
        }
        boolean last = end == lines.size() - 1;
        lines.subList(begin, end + 1).clear();
        if (last) {
            while (!lines.isEmpty() && lines.getLast().isBlank()) {
                lines.removeLast();
            }
        }
        return lines.isEmpty() ? "" : String.join("\n", lines) + "\n";
    }

    /**
     * {@code settings.xml} without the managed blocks, for {@code qits offboarding}: the mirror, the
     * servers and the companion's proxy, and a {@code <proxies>} that block was all of. Everything else
     * stays; {@code existing} itself when there is no block.
     */
    public static String withoutMavenBlocks(String existing) {
        String text = existing == null ? "" : existing;
        boolean hadProxyBlock = managedProxyBlock(text);
        String without = removeBlocks(text);
        return hadProxyBlock ? dropEmptyProxies(without) : without;
    }

    /** {@code ~/.netrc} with every password shown as {@code <token>}. Same lines. */
    static String maskNetrc(String text) {
        return Pattern.compile("(?m)(\\bpassword\\s+)\\S+").matcher(text).replaceAll("$1<token>");
    }

    // ---------------------------------------------------------------- Maven

    private static final Pattern MIRROR = Pattern.compile("[ \\t]*<mirror>.*?</mirror>[ \\t]*\\R?", Pattern.DOTALL);
    private static final Pattern SERVER = Pattern.compile("[ \\t]*<server>.*?</server>[ \\t]*\\R?", Pattern.DOTALL);
    private static final Pattern ID = Pattern.compile("<id>\\s*([^<]*?)\\s*</id>");
    private static final Pattern URL = Pattern.compile("<url>\\s*([^<]*?)\\s*</url>");
    private static final Pattern PROXY = Pattern.compile("[ \\t]*<proxy>.*?</proxy>[ \\t]*\\R?", Pattern.DOTALL);
    private static final Pattern ACTIVE = Pattern.compile("<active>\\s*([^<]*?)\\s*</active>");
    private static final Pattern EMPTY_PROXIES = Pattern.compile("[ \\t]*<proxies>\\s*</proxies>[ \\t]*\\R?");

    /**
     * @param proxy the companion's address from {@code access.json}, or null: then no proxies block,
     *              and the {@code <proxies>} a former one was the only content of goes with it
     */
    public static Result mavenSettings(String existing, String url, String token, String proxy, boolean removeStale) {
        String text = existing == null || existing.isBlank() ? SKELETON : existing;
        List<String> warnings = new ArrayList<>();
        if (!Pattern.compile("<settings[\\s>]").matcher(masked(text)).find()) {
            throw new IllegalArgumentException("it has no <settings> element");
        }
        boolean hadProxyBlock = managedProxyBlock(text);
        text = removeBlocks(text);

        // Foreign entries: stale ones (*.dev.localhost) and ones that use the ids the blocks own.
        List<String> staleMirrorIds = new ArrayList<>();
        text = filter(text, MIRROR, element -> {
            String id = first(ID, element);
            boolean stale = first(URL, element).contains(STALE_HOST);
            boolean ours = MAVEN_IDS.contains(id);
            if (stale) {
                staleMirrorIds.add(id);
            }
            if ((stale || ours) && !removeStale) {
                warnings.add("~/.m2/settings.xml has a mirror `" + id + "` outside the qits block"
                        + (stale ? " for an old *.dev.localhost registry" : "") + "; --remove-stale drops it.");
            }
            return removeStale && (stale || ours);
        });
        text = filter(text, SERVER, element -> {
            String id = first(ID, element);
            boolean drop = MAVEN_IDS.contains(id) || staleMirrorIds.contains(id);
            if (drop && !removeStale) {
                warnings.add("~/.m2/settings.xml has a server `" + id + "` outside the qits block; "
                        + "--remove-stale drops it.");
            }
            return removeStale && drop;
        });
        InetSocketAddress companion = proxyUrl(proxy) == null ? null : CompanionProxy.address(proxy.strip());
        text = filter(text, PROXY, element -> {
            String id = first(ID, element);
            boolean ours = id.equals(PROXY_ID);
            if (ours && !removeStale) {
                warnings.add("~/.m2/settings.xml has a proxy `" + id + "` outside the qits block; "
                        + "--remove-stale drops it.");
            } else if (!ours && !"false".equalsIgnoreCase(first(ACTIVE, element))) {
                warnings.add("~/.m2/settings.xml has an active proxy `" + id + "` outside the qits block"
                        + (companion != null
                                ? ": Maven takes the first active proxy for a protocol, and the block's, to the "
                                        + "network-access companion, comes first. It stays."
                                : ": Maven uses it as it is. It stays; the block names a proxy only while the "
                                        + "network-access companion runs."));
            }
            return removeStale && ours;
        });

        String mirror = """
                <mirror>
                  <id>%s</id>
                  <mirrorOf>%s</mirrorOf>
                  <url>%s</url>
                </mirror>
                """.formatted(MIRROR_ID, REPOSITORY_ID, xml(url));
        StringBuilder servers = new StringBuilder();
        for (String id : List.of(MIRROR_ID, REPOSITORY_ID)) {
            servers.append("""
                    <server>
                      <id>%s</id>
                      <configuration>
                        <httpHeaders>
                          <property>
                            <name>Authorization</name>
                            <value>Bearer %s</value>
                          </property>
                        </httpHeaders>
                      </configuration>
                    </server>
                    """.formatted(id, xml(token)));
        }
        text = insert(text, "mirrors", mirror);
        text = insert(text, "servers", servers.toString());
        if (companion != null) {
            text = insert(text, "proxies", """
                    <proxy>
                      <id>%s</id>
                      <active>true</active>
                      <protocol>%s</protocol>
                      <host>%s</host>
                      <port>%d</port>
                      <nonProxyHosts>%s</nonProxyHosts>
                    </proxy>
                    """.formatted(PROXY_ID, PROXY_PROTOCOL, xml(companion.getHostString()), companion.getPort(),
                    xml(MAVEN_NO_PROXY)));
        } else if (hadProxyBlock) {
            text = dropEmptyProxies(text);
        }
        return new Result(text, warnings.stream().distinct().toList());
    }

    private static final String SKELETON = """
            <?xml version="1.0" encoding="UTF-8"?>
            <settings xmlns="http://maven.apache.org/SETTINGS/1.2.0">
            </settings>
            """;

    /** Drops every managed block, with its indentation and line end. */
    private static String removeBlocks(String text) {
        Pattern block = Pattern.compile("[ \\t]*<!-- " + Pattern.quote(BEGIN) + " -->.*?<!-- "
                + Pattern.quote(END) + " -->[ \\t]*\\R?", Pattern.DOTALL);
        return block.matcher(text).replaceAll("");
    }

    /** Whether a managed block holds a proxy: the one block that may leave its section empty behind. */
    private static boolean managedProxyBlock(String text) {
        Matcher block = Pattern.compile("<!-- " + Pattern.quote(BEGIN) + " -->(.*?)<!-- " + Pattern.quote(END) + " -->",
                Pattern.DOTALL).matcher(text);
        while (block.find()) {
            if (block.group(1).contains("<proxy>")) {
                return true;
            }
        }
        return false;
    }

    /**
     * Drops a {@code <proxies>} that holds nothing but blank space, outside any comment. Called only
     * once the companion's block was taken out of it, so a person's own empty section is never touched
     * unless the block had been its only content.
     */
    private static String dropEmptyProxies(String text) {
        String masked = masked(text);
        Matcher empty = EMPTY_PROXIES.matcher(text);
        while (empty.find()) {
            if (masked.substring(empty.start(), empty.end()).equals(text.substring(empty.start(), empty.end()))) {
                return text.substring(0, empty.start()) + text.substring(empty.end());
            }
        }
        return text;
    }

    /** Puts {@code body} first inside {@code <section>}, making the section when there is none. */
    private static String insert(String text, String section, String body) {
        String masked = masked(text);
        Matcher open = Pattern.compile("<" + section + "\\s*(/?)>").matcher(masked);
        if (open.find()) {
            String indent = indentOf(text, open.start());
            String inner = indent + "  ";
            String block = "\n" + wrap(body, inner);
            if (!open.group(1).isEmpty()) {
                return text.substring(0, open.start()) + "<" + section + ">" + block + indent + "</" + section + ">"
                        + text.substring(open.end());
            }
            int lineEnd = text.indexOf('\n', open.end());
            boolean restOfLineBlank = lineEnd >= 0 && text.substring(open.end(), lineEnd).isBlank();
            int at = restOfLineBlank ? lineEnd : open.end();
            String insertion = restOfLineBlank ? block.substring(0, block.length() - 1) : block;
            return text.substring(0, at) + insertion + text.substring(at);
        }
        Matcher close = Pattern.compile("</settings\\s*>").matcher(masked);
        if (!close.find()) {
            throw new IllegalArgumentException("it has no </settings> end tag");
        }
        int lineStart = text.lastIndexOf('\n', close.start()) + 1;
        boolean ownLine = text.substring(lineStart, close.start()).isBlank();
        int at = ownLine ? lineStart : close.start();
        String created = "  <" + section + ">\n" + wrap(body, "    ") + "  </" + section + ">\n";
        return text.substring(0, at) + (ownLine ? "" : "\n") + created + text.substring(at);
    }

    private static String wrap(String body, String indent) {
        StringBuilder out = new StringBuilder(indent).append("<!-- ").append(BEGIN).append(" -->\n");
        body.lines().forEach(line -> out.append(indent).append(line).append('\n'));
        return out.append(indent).append("<!-- ").append(END).append(" -->\n").toString();
    }

    private static String indentOf(String text, int position) {
        int lineStart = text.lastIndexOf('\n', position - 1) + 1;
        String before = text.substring(lineStart, position);
        return before.isBlank() ? before : "  ";
    }

    private interface Drop {
        boolean test(String element);
    }

    /** Removes the elements {@code drop} names. Elements inside comments are never seen. */
    private static String filter(String text, Pattern element, Drop drop) {
        Matcher m = element.matcher(masked(text));
        StringBuilder out = new StringBuilder();
        int last = 0;
        while (m.find()) {
            if (drop.test(text.substring(m.start(), m.end()))) {
                out.append(text, last, m.start());
                last = m.end();
            }
        }
        return out.append(text.substring(last)).toString();
    }

    private static String first(Pattern pattern, String element) {
        Matcher m = pattern.matcher(element);
        return m.find() ? m.group(1) : "";
    }

    /** The text with every comment blanked out, same length, so a match's offsets fit the original. */
    static String masked(String text) {
        StringBuilder out = new StringBuilder(text);
        int from = 0;
        while (true) {
            int start = text.indexOf("<!--", from);
            if (start < 0) {
                return out.toString();
            }
            int end = text.indexOf("-->", start + 4);
            end = end < 0 ? text.length() : end + 3;
            for (int i = start; i < end; i++) {
                if (out.charAt(i) != '\n') {
                    out.setCharAt(i, ' ');
                }
            }
            from = end;
        }
    }

    private static String xml(String value) {
        return value.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;");
    }

    // ---------------------------------------------------------------- redaction

    /** npm keys whose value is a secret, or close enough to one that it is not shown. */
    private static final Pattern NPM_SECRET_KEY = Pattern.compile(
            "(?i).*(_auth\\s*$|token|secret|password|username|cert|key).*");
    private static final Pattern XML_SECRET = Pattern.compile(
            "(<(password|passphrase|privateKey|username)(?:\\s[^>]*)?>)(.*?)(</\\2\\s*>)", Pattern.DOTALL);
    private static final Pattern HTTP_HEADERS = Pattern.compile("<httpHeaders\\b.*?</httpHeaders\\s*>", Pattern.DOTALL);
    private static final Pattern HEADER_VALUE = Pattern.compile("(<value(?:\\s[^>]*)?>)(.*?)(</value\\s*>)", Pattern.DOTALL);

    /** {@code ~/.npmrc} with every secret value shown as {@code <token>}. Same lines. */
    static String maskNpmrc(String text) {
        StringBuilder out = new StringBuilder();
        for (String line : text.split("\n", -1)) {
            String trimmed = line.strip();
            int eq = line.indexOf('=');
            boolean comment = trimmed.startsWith("#") || trimmed.startsWith(";");
            if (!comment && eq > 0 && NPM_SECRET_KEY.matcher(line.substring(0, eq)).matches()) {
                line = line.substring(0, eq + 1) + "<token>";
            }
            out.append(line).append('\n');
        }
        return out.substring(0, out.length() - 1);
    }

    /**
     * {@code settings.xml} with the content of every password, passphrase, private key, user name
     * and HTTP header value shown as {@code <token>}, across line breaks. Same lines.
     */
    static String maskSettings(String text) {
        String masked = replace(text, XML_SECRET, m -> m.group(1) + hide(m.group(3)) + m.group(4));
        return replace(masked, HTTP_HEADERS, headers -> replace(headers.group(),
                HEADER_VALUE, v -> v.group(1) + hideHeader(v.group(2)) + v.group(3)));
    }

    /** The indexes of the lines inside the CLI's blocks, markers included. */
    static Set<Integer> ownLines(String text) {
        Set<Integer> own = new java.util.HashSet<>();
        List<String> lines = text.lines().toList();
        boolean inside = false;
        for (int i = 0; i < lines.size(); i++) {
            String line = lines.get(i);
            if (line.contains(BEGIN)) {
                inside = true;
            }
            if (inside) {
                own.add(i);
            }
            if (line.contains(END)) {
                inside = false;
            }
        }
        return own;
    }

    /** A header value keeps its scheme word ({@code Bearer <token>}), so the diff still says what it is. */
    private static String hideHeader(String content) {
        Matcher scheme = Pattern.compile("^(\\s*(?:Bearer|Basic)\\s+)(\\S.*)$", Pattern.DOTALL).matcher(content);
        return scheme.matches() ? scheme.group(1) + hide(scheme.group(2)) : hide(content);
    }

    /** Every run of non-newline characters becomes {@code <token>}, so the line count stays. */
    private static String hide(String content) {
        return content.isBlank() ? content : content.replaceAll("[^\\n]+", "<token>");
    }

    private static String replace(String text, Pattern pattern, java.util.function.Function<Matcher, String> with) {
        Matcher m = pattern.matcher(text);
        StringBuilder out = new StringBuilder();
        while (m.find()) {
            m.appendReplacement(out, Matcher.quoteReplacement(with.apply(m)));
        }
        m.appendTail(out);
        return out.toString();
    }

    private static final List<Pattern> SECRETS = List.of(
            Pattern.compile("(?i)(_authToken\\s*=\\s*)\\S+"),
            Pattern.compile("(?i)(_auth\\s*=\\s*)\\S+"),
            Pattern.compile("(?i)(_password\\s*=\\s*)\\S+"),
            Pattern.compile("(?i)(Bearer\\s+)[^\\s<\"']+"),
            Pattern.compile("(?i)(Basic\\s+)[^\\s<\"']+"),
            Pattern.compile("(<password>)[^<]*"),
            Pattern.compile("(?i)(\\bpassword\\s+)[^\\s<]+"));

    /** The last pass over one printed line: anything that still looks like a credential. */
    public static String redact(String line) {
        String out = line;
        for (Pattern secret : SECRETS) {
            out = secret.matcher(out).replaceAll("$1<token>");
        }
        return out;
    }
}
