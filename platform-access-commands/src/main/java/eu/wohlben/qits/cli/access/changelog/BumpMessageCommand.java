package eu.wohlben.qits.cli.access.changelog;

import eu.wohlben.qits.cli.tui.api.Effect;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.cli.access.daemon.Sleeper;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.CompanionProxy;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.publish.PublishCredential;
import eu.wohlben.qits.cli.access.publish.Store;
import eu.wohlben.qits.cli.session.Credential;
import eu.wohlben.qits.cli.tui.api.Interaction;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.io.IOException;
import java.io.OutputStream;
import java.io.PrintStream;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.NoSuchFileException;
import java.nio.file.Path;
import java.time.Duration;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.NavigableSet;
import java.util.Optional;
import java.util.Set;
import java.util.TreeMap;
import java.util.TreeSet;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * {@code qits changelog bump-message}: the commit message of one dependency-bump step, with the
 * changelogs of the upstream releases each bumped artifact came from and the tickets they resolved in
 * its scope.
 * <p>
 * The bump's own body stays as it was; below it comes one provenance section per applied change that
 * carries a changelog range, then the changelogs {@code qits artifacts publish changelog} published
 * for the releases those sections quote, each once, read from the docs store. Their {@code associated
 * tickets:} lines become the subject's scope. So the dependant's own release names the tickets it
 * brings in; its own changelog does not list them again, because {@code publish changelog} leaves a
 * bump commit's subject out of the tickets it names (qits-1866).
 * <p>
 * Which versions: the step's {@code QITS_EVENT_PAYLOAD} lists the changes the bump was asked for,
 * each with an optional {@code changelog: {repository, versions}}; only the changes the step
 * actually applied ({@code --applied}) count, because a change that was dropped brings nothing in.
 * That range is every release of the upstream repository after the old pin, and an artifact
 * published only when its content changed (a pact package, golden masters) can sit unchanged through
 * weeks of them. So for a maven or npm change only the releases that PUBLISHED a version of the
 * coordinate are quoted (qits-3431): its version listing in qits-artifacts ({@code
 * maven-metadata.xml}, the npm packument) names them, and each published version from {@code from}
 * (exclusive) to {@code to} is carried by the first changelog of the range at or after it, which is
 * its own unless its publish never stored one (qits-1193). The other releases contribute nothing:
 * no changelog, no commit list, no ticket. A coordinate with no listing (404), or another ecosystem
 * (a gitlink pins the repository itself), counts every release of the range, as before.
 * <p>
 * Every read is tried up to three times (qits-3757): a request that timed out or got no answer, or a
 * 5xx, is asked again after {@link #RETRY_DELAYS}, each retry named on stderr. A 4xx is final at once,
 * so a 404 still means "not published". The bump step runs this under {@code set -e} and never
 * retried a 2 itself, so one stalled read of a maven-metadata.xml used to fail the whole fold.
 */
@TuiCommand(interaction = Interaction.CI_ONLY, effect = Effect.READ)
@CommandLine.Command(name = "bump-message", mixinStandardHelpOptions = true,
        description = {"Print the commit message of a dependency-bump step: `bump(<group>): <N> dependencies`, the "
                        + "step's body, a provenance section per bumped artifact, and the changelogs of the upstream "
                        + "releases that published it, with the tickets those changelogs name in the subject's scope.",
                "N is the number of lines in --applied. The ranges are QITS_EVENT_PAYLOAD's changes[] that carry "
                        + "`changelog: {repository, versions}` and are listed in --applied. For a maven or npm "
                        + "change only the releases of the range that published a version of the coordinate are "
                        + "quoted, as its listing in qits-artifacts names them (maven-metadata.xml, the npm "
                        + "packument); a published version whose own changelog is missing is carried by the next "
                        + "one of the range. Any other change, or a coordinate with no listing, counts every "
                        + "release of the range.",
                "Each provenance section names the artifact, its from -> to, what it is (a consumer pact "
                        + "package, golden masters, a submodule), how many releases of the range published it, "
                        + "and per quoted release its version, release request and tickets. The changelogs come "
                        + "from the docs store (@changelog/<repository> at each version, CHANGELOG.md), each once. "
                        + "With no changelog to read the message is the subject and the body alone."},
        footerHeading = "%nExamples:%n",
        footer = {"  qits changelog bump-message --group targeted --applied applied.tsv --body body.txt > message.txt",
                "",
                "- --applied holds one `<ecosystem><TAB><name>` line per change the step applied; --body the "
                        + "step's own lines (`- maven g:a 1 -> 2 (pom.xml)`), printed as they are.",
                "- With tickets the subject is `chore(qits-9, qits-10): bump(<group>): <N> dependencies`, the "
                        + "ids sorted by project and number: only those of the quoted releases.",
                "- The store is https://registry.qits.$QITS_DOMAIN; the bearer comes from "
                        + "QITS_PUBLISH_TOKEN_COMMAND or QITS_PUBLISH_TOKEN, as for `qits artifacts publish`."},
        exitCodeListHeading = "%nExit codes:%n",
        exitCodeList = {"0:The message is on stdout.",
                "1:Refused: an option or QITS_EVENT_PAYLOAD missing or unreadable, no credential in the "
                        + "environment, a changelog that is not published (404) or whose last line is not "
                        + "`associated tickets: ...`, or another 4xx.",
                "2:Could not ask: the store unreachable, a 5xx, or a token command that failed. The command "
                        + "has already asked three times (after 2 s, then 5 s) for a read that timed out, got no "
                        + "answer or answered a 5xx, naming each retry on stderr; a 4xx is never asked again."})
public class BumpMessageCommand extends PlatformCommand {

    static final String PAYLOAD = "QITS_EVENT_PAYLOAD";
    static final String FILE = "CHANGELOG.md";

    /** The heading of a changelog's commit list, as {@code qits artifacts publish changelog} writes it. */
    static final String COMMITS = "## Commits";

    /** Refused; asking again will not change it. */
    static final int REFUSED = 1;
    /** Could not ask, or could not be answered. */
    static final int COULD_NOT_ASK = 2;

    private static final ObjectMapper JSON = new ObjectMapper();
    /** The connect and request timeout of each attempt. */
    static final Duration TIMEOUT = Duration.ofSeconds(30);

    /** The waits before the second and the third attempt of a read the store did not answer. */
    static final List<Duration> RETRY_DELAYS = List.of(Duration.ofSeconds(2), Duration.ofSeconds(5));

    /** What a repository or a version must be to go into the store's path: one coordinate segment. */
    private static final Pattern SEGMENT = Pattern.compile("[A-Za-z0-9._~+:@-]+");

    /** A maven coordinate as a change names it, {@code groupId:artifactId}. */
    private static final Pattern MAVEN_NAME = Pattern.compile("([A-Za-z0-9_-]+(?:\\.[A-Za-z0-9_-]+)*):([A-Za-z0-9._-]+)");

    /** An npm package name, scoped or not. */
    private static final Pattern NPM_NAME = Pattern.compile("(?:@[a-z0-9._~-]+/)?[a-z0-9._~-]+");

    /** One {@code <version>} of a maven-metadata.xml. */
    private static final Pattern METADATA_VERSION = Pattern.compile("<version>\\s*([^<\\s]+)\\s*</version>");

    /** The release request a changelog names on its second line ({@code ChangelogCommand}). */
    private static final Pattern RELEASE_REQUEST = Pattern.compile("(?m)^Release request `([^`]+)`");

    @CommandLine.Option(names = "--group", paramLabel = "<group>", description = "The bump's group, as in `bump(<group>)`.")
    String group;

    @CommandLine.Option(names = "--applied", paramLabel = "<file>",
            description = "The changes this step applied, one `<ecosystem><TAB><name>` per line.")
    Path applied;

    @CommandLine.Option(names = "--body", paramLabel = "<file>", description = "The step's body, printed as it is.")
    Path body;

    /**
     * The store's origin when the suite says so; null, as in every real run, composes it from
     * {@code QITS_DOMAIN}. A field and not a variable, so nothing a step carries can send the bearer
     * elsewhere ({@code AbstractPublishCommand.hosts} is the same seam).
     */
    String registryOrigin;

    /** Each attempt's timeout; {@link #TIMEOUT} in every real run, shorter when the suite says so. */
    Duration timeout = TIMEOUT;

    /**
     * How the reads ask the store: with which credential, each attempt bounded by {@code timeout},
     * waiting with {@code sleeper} between attempts and naming each retry on {@code err}.
     */
    record Ask(Credential credential, Duration timeout, Sleeper sleeper, PrintStream err) {

        /** A real run's asking, with nothing to say about its retries: the contract rows use it. */
        static Ask quietly(Credential credential) {
            return new Ask(credential, TIMEOUT, Sleeper.real(), new PrintStream(OutputStream.nullOutputStream()));
        }
    }

    /**
     * One applied change with a changelog range.
     *
     * @param versions the range, in version order
     */
    record Change(String ecosystem, String name, String from, String to, String repository,
                  NavigableSet<String> versions) {
    }

    /** One release's changelog: its text, the request that cut it and the tickets its last line names. */
    record Changelog(String text, String releaseRequest, List<String> tickets) {
    }

    @Override
    protected int execute(CliContext context) throws CliFailure, InterruptedException {
        String group = required(this.group, "--group");
        if (applied == null) {
            throw new CliFailure("--applied is required.", REFUSED);
        }
        if (body == null) {
            throw new CliFailure("--body is required.", REFUSED);
        }
        Set<String> appliedKeys = new HashSet<>();
        int count = 0;
        for (String line : read(applied, "--applied").split("\\r?\n")) {
            if (line.isBlank()) {
                continue;
            }
            count++;
            appliedKeys.add(line.strip());
        }
        String bodyText = trimTrailingNewlines(read(body, "--body"));
        List<Change> changes = changes(context.env().get(PAYLOAD), appliedKeys);

        String origin = registryOrigin != null ? registryOrigin : Store.publicOrigin(Store.REGISTRY_HOST, context.env());
        Ask ask = new Ask(PublishCredential.forCiStep(context.env(), context.err()), timeout,
                context.sleeper(), context.err());

        Map<String, Optional<List<String>>> listings = new HashMap<>();
        Map<String, Changelog> changelogs = new HashMap<>();
        Map<String, NavigableSet<String>> quoted = new TreeMap<>();
        Set<String> tickets = new TreeSet<>(CommitSubjects.ORDER);
        List<String> sections = new ArrayList<>();
        for (Change change : changes) {
            String key = change.ecosystem() + "\t" + change.name();
            if (!listings.containsKey(key)) {
                listings.put(key, published(origin, ask, change.ecosystem(), change.name()));
            }
            Optional<List<String>> listing = listings.get(key);
            Map<String, List<String>> carries = listing.isPresent()
                    ? carried(change, listing.get()) : new TreeMap<>(VERSION_ORDER);
            boolean filtered = !carries.isEmpty();
            if (!filtered) {
                change.versions().forEach(version -> carries.put(version, List.of()));
            }
            List<String> lines = new ArrayList<>();
            lines.add("## " + change.ecosystem() + " " + change.name() + " " + change.from() + " -> " + change.to());
            lines.add(relation(change));
            int total = change.versions().size();
            String releases = total == 1 ? "release" : "releases";
            if (filtered) {
                int skipped = total - carries.size();
                lines.add("published by " + carries.size() + " of the " + total + " " + change.repository() + " "
                        + releases + " in the range" + (skipped == 0 ? ""
                        : "; the other " + skipped + (skipped == 1 ? " is" : " are") + " not quoted"));
            } else {
                lines.add("every " + change.repository() + " release in the range counts (" + total + "): "
                        + (listing.isPresent() ? "its listing names none of them"
                        : listable(change.ecosystem()) ? "the store lists no version of it"
                        : "a " + change.ecosystem() + " pin has no version listing"));
            }
            for (Map.Entry<String, List<String>> release : carries.entrySet()) {
                String version = release.getKey();
                Changelog changelog = changelogs.get(change.repository() + " " + version);
                if (changelog == null) {
                    changelog = quote(origin, ask, change.repository(), version);
                    changelogs.put(change.repository() + " " + version, changelog);
                }
                quoted.computeIfAbsent(change.repository(), r -> new TreeSet<>(VERSION_ORDER)).add(version);
                tickets.addAll(changelog.tickets());
                List<String> carried = release.getValue().stream().filter(v -> !v.equals(version)).toList();
                lines.add("- " + change.repository() + " " + version
                        + (changelog.releaseRequest() == null ? "" : " (" + changelog.releaseRequest() + ")") + ":"
                        + (changelog.tickets().isEmpty() ? " no tickets"
                        : changelog.tickets().stream().map(id -> " `" + id + "`").reduce("", String::concat))
                        + (carried.isEmpty() ? "" : "; carries the published " + String.join(", ", carried)
                        + ", which has no changelog of its own"));
            }
            sections.add(String.join("\n", lines));
        }
        for (Map.Entry<String, NavigableSet<String>> repository : quoted.entrySet()) {
            for (String version : repository.getValue()) {
                sections.add(changelogs.get(repository.getKey() + " " + version).text());
            }
        }

        String subject = "bump(" + group + "): " + count + " dependencies";
        if (!tickets.isEmpty()) {
            subject = "chore(" + String.join(", ", tickets) + "): " + subject;
        }
        List<String> parts = new ArrayList<>();
        parts.add(subject);
        if (!bodyText.isEmpty()) {
            parts.add(bodyText);
        }
        parts.addAll(sections);
        context.out().print(String.join("\n\n", parts) + "\n");
        return 0;
    }

    /**
     * The releases of the change's range that carry a version the listing names, each with the
     * published versions it carries: a published version from {@code from} (exclusive) to {@code to}
     * goes to the first release of the range at or after it. Empty when the listing names none.
     */
    static Map<String, List<String>> carried(Change change, List<String> published) {
        Map<String, List<String>> carries = new TreeMap<>(VERSION_ORDER);
        for (String version : published) {
            if (VERSION_ORDER.compare(version, change.from()) <= 0 || VERSION_ORDER.compare(version, change.to()) > 0) {
                continue;
            }
            String release = change.versions().ceiling(version);
            if (release != null) {
                carries.computeIfAbsent(release, r -> new ArrayList<>()).add(version);
            }
        }
        carries.values().forEach(versions -> versions.sort(VERSION_ORDER));
        return carries;
    }

    /** What the bumped artifact is, read from its name: the line under its heading. */
    static String relation(Change change) {
        if (change.ecosystem().equals("gitlink")) {
            return "submodule " + change.name() + ", released by " + change.repository();
        }
        String artifact = change.name().substring(change.name().lastIndexOf(change.ecosystem().equals("npm") ? '/' : ':') + 1);
        int pacts = artifact.indexOf("-pacts-");
        if (pacts > 0 && pacts + "-pacts-".length() < artifact.length()) {
            return "consumer pact package: what " + artifact.substring(0, pacts) + " expects of "
                    + artifact.substring(pacts + "-pacts-".length()) + ", published by " + change.repository()
                    + " and pinned by that provider";
        }
        if (artifact.endsWith("-golden-masters")) {
            return "golden masters of " + artifact.substring(0, artifact.length() - "-golden-masters".length())
                    + ", published by " + change.repository() + " and pinned by a consumer";
        }
        return change.ecosystem() + " artifact published by " + change.repository();
    }

    private static boolean listable(String ecosystem) {
        return ecosystem.equals("maven") || ecosystem.equals("npm");
    }

    /**
     * The applied changes with a changelog range, in the payload's order; a coordinate named twice
     * keeps its first change.
     */
    static List<Change> changes(String payload, Set<String> applied) throws CliFailure {
        if (payload == null || payload.isBlank()) {
            throw new CliFailure(PAYLOAD + " is not set: qits-maintenance's bump step carries it.", REFUSED);
        }
        JsonNode event;
        try {
            event = JSON.readTree(payload);
        } catch (IOException notJson) {
            throw new CliFailure(PAYLOAD + " is not JSON.", REFUSED);
        }
        Map<String, Change> changes = new LinkedHashMap<>();
        for (JsonNode change : event.path("changes")) {
            String ecosystem = change.path("ecosystem").asText("");
            String name = change.path("name").asText("");
            String key = ecosystem + "\t" + name;
            JsonNode changelog = change.path("changelog");
            if (!applied.contains(key) || !changelog.isObject() || changes.containsKey(key)) {
                continue;
            }
            String repository = changelog.path("repository").asText("");
            if (!SEGMENT.matcher(repository).matches()) {
                throw new CliFailure(PAYLOAD + " names the changelog repository '" + repository + "', which is not "
                        + "a repository name.", REFUSED);
            }
            NavigableSet<String> versions = new TreeSet<>(VERSION_ORDER);
            for (JsonNode version : changelog.path("versions")) {
                String text = version.asText("");
                if (!SEGMENT.matcher(text).matches()) {
                    throw new CliFailure(PAYLOAD + " names the version '" + text + "' of " + repository
                            + ", which is not a version.", REFUSED);
                }
                versions.add(text);
            }
            if (!versions.isEmpty()) {
                changes.put(key, new Change(ecosystem, name, change.path("from").asText(""),
                        change.path("to").asText(versions.last()), repository, versions));
            }
        }
        return List.copyOf(changes.values());
    }

    /** Calendar versions, numerically segment by segment; a segment that is not a number compares as text. */
    static final Comparator<String> VERSION_ORDER = (a, b) -> {
        String[] left = a.split("\\.");
        String[] right = b.split("\\.");
        for (int i = 0; i < Math.max(left.length, right.length); i++) {
            if (i >= left.length) {
                return -1;
            }
            if (i >= right.length) {
                return 1;
            }
            int compared;
            if (left[i].matches("[0-9]{1,18}") && right[i].matches("[0-9]{1,18}")) {
                compared = Long.compare(Long.parseLong(left[i]), Long.parseLong(right[i]));
            } else {
                compared = left[i].compareTo(right[i]);
            }
            if (compared != 0) {
                return compared;
            }
        }
        return 0;
    };

    /** One published changelog, its release request and its tickets. */
    private static Changelog quote(String origin, Ask ask, String repository, String version)
            throws CliFailure, InterruptedException {
        String text = trimTrailingNewlines(changelog(origin, ask, repository, version));
        List<String> tickets;
        try {
            tickets = AssociatedTickets.parse(text);
        } catch (AssociatedTickets.Malformed malformed) {
            throw new CliFailure("The changelog of " + repository + " " + version + " is malformed: "
                    + malformed.getMessage() + ".", REFUSED);
        }
        Matcher request = RELEASE_REQUEST.matcher(text);
        return new Changelog(withoutCommits(text), request.find() ? request.group(1) : null, tickets);
    }

    /**
     * The changelog with its {@code ## Commits} section reduced to a count (qits-3431): a release's
     * commit list, and the lists of the earlier releases it carries (qits-1193), are what made a bump
     * message run to megabytes, chiefly the long scopes of the bump commits among them. The tickets,
     * the highlights and the last line stay; the commits are the upstream repository's history.
     */
    static String withoutCommits(String text) {
        List<String> kept = new ArrayList<>();
        int commits = -1;
        for (String line : text.split("\r?\n", -1)) {
            if (line.equals(COMMITS)) {
                commits = 0;
                kept.add(line);
                kept.add("");
                continue;
            }
            if (commits >= 0) {
                if (line.startsWith("#") || line.startsWith(AssociatedTickets.PREFIX)) {
                    kept.add(commits + (commits == 1 ? " commit" : " commits") + ", not quoted.");
                    kept.add("");
                    commits = -1;
                } else {
                    if (line.startsWith("- `")) {
                        commits++;
                    }
                    continue;
                }
            }
            kept.add(line);
        }
        if (commits >= 0) {
            kept.add(commits + (commits == 1 ? " commit" : " commits") + ", not quoted.");
        }
        return String.join("\n", kept);
    }

    /** One published changelog, as text. */
    private static String changelog(String origin, Ask ask, String repository, String version)
            throws CliFailure, InterruptedException {
        String url = origin + Store.DOCS_PATH + "/@changelog/" + repository + "/-/" + version + "/" + FILE;
        HttpResponse<String> response = get(url, ask);
        if (response.statusCode() == 200) {
            return response.body();
        }
        if (response.statusCode() == 404) {
            throw new CliFailure("no changelog for " + repository + " " + version, REFUSED);
        }
        throw failed(url, response.statusCode());
    }

    /**
     * Every version qits-artifacts holds of a maven or npm coordinate: {@code maven-metadata.xml}'s
     * {@code <version>}s, or the packument's {@code versions} keys. Empty when it holds none (404),
     * when the name is not a coordinate of its ecosystem, or for another ecosystem.
     */
    static Optional<List<String>> published(String origin, Ask ask, String ecosystem, String name)
            throws CliFailure, InterruptedException {
        String url;
        if (ecosystem.equals("maven")) {
            Matcher coordinate = MAVEN_NAME.matcher(name);
            if (!coordinate.matches()) {
                return Optional.empty();
            }
            url = origin + Store.MAVEN_HOSTED_PATH + "/" + coordinate.group(1).replace('.', '/') + "/"
                    + coordinate.group(2) + "/maven-metadata.xml";
        } else if (ecosystem.equals("npm") && NPM_NAME.matcher(name).matches()) {
            url = origin + Store.NPM_HOSTED_PATH + "/" + name;
        } else {
            return Optional.empty();
        }
        HttpResponse<String> response = get(url, ask);
        if (response.statusCode() == 404) {
            return Optional.empty();
        }
        if (response.statusCode() != 200) {
            throw failed(url, response.statusCode());
        }
        List<String> versions = new ArrayList<>();
        if (ecosystem.equals("maven")) {
            Matcher version = METADATA_VERSION.matcher(response.body());
            while (version.find()) {
                versions.add(version.group(1));
            }
        } else {
            try {
                JSON.readTree(response.body()).path("versions").fieldNames().forEachRemaining(versions::add);
            } catch (IOException notJson) {
                throw new CliFailure("GET " + url + " answered a packument that is not JSON.", REFUSED);
            }
        }
        return Optional.of(versions);
    }

    /**
     * One read, asked up to {@code 1 + RETRY_DELAYS.size()} times: an attempt that timed out, got no
     * answer, or was answered with a 5xx is asked again after the next delay; any other answer is
     * returned at once. The last attempt's failure is the command's: "Cannot reach" for no answer,
     * the 5xx itself for an answer.
     */
    private static HttpResponse<String> get(String url, Ask ask) throws CliFailure, InterruptedException {
        String bearer;
        try {
            bearer = ask.credential().bearer();
        } catch (CliFailure failed) {
            throw new CliFailure(failed.getMessage(), failed.retryable() ? COULD_NOT_ASK : REFUSED);
        }
        HttpRequest request;
        try {
            request = HttpRequest.newBuilder(URI.create(url)).timeout(ask.timeout())
                    .header("Authorization", "Bearer " + bearer).GET().build();
        } catch (IllegalArgumentException notAnAddress) {
            throw new CliFailure("'" + url + "' is not a usable address.", REFUSED);
        }
        int attempts = RETRY_DELAYS.size() + 1;
        for (int attempt = 1; ; attempt++) {
            String why;
            try (HttpClient http = HttpClient.newBuilder().connectTimeout(ask.timeout())
                    .followRedirects(HttpClient.Redirect.NORMAL).proxy(CompanionProxy.selector()).build()) {
                HttpResponse<String> response = http.send(request, HttpResponse.BodyHandlers.ofString(StandardCharsets.UTF_8));
                if (response.statusCode() < 500 || attempt == attempts) {
                    return response;
                }
                why = "answered HTTP " + response.statusCode();
            } catch (IOException unreachable) {
                if (attempt == attempts) {
                    throw new CliFailure("Cannot reach " + url + ": " + unreachable.getMessage(), COULD_NOT_ASK);
                }
                why = unreachable.getMessage() != null ? unreachable.getMessage() : unreachable.getClass().getSimpleName();
            }
            Duration delay = RETRY_DELAYS.get(attempt - 1);
            ask.err().println("bump-message: GET " + url + " attempt " + attempt + " of " + attempts + " failed ("
                    + why + "); trying again in " + delay.toSeconds() + " s.");
            ask.sleeper().sleep(delay);
        }
    }

    private static CliFailure failed(String url, int status) {
        String said = "GET " + url + " answered HTTP " + status
                + (status == 401 ? ": the CI step's credential was not accepted" : "");
        return new CliFailure(said, status >= 500 ? COULD_NOT_ASK : REFUSED);
    }

    private static String read(Path file, String option) throws CliFailure {
        try {
            return Files.readString(file, StandardCharsets.UTF_8);
        } catch (NoSuchFileException missing) {
            throw new CliFailure(option + " " + file + ": no such file.", REFUSED);
        } catch (IOException unreadable) {
            throw new CliFailure(option + " " + file + " cannot be read: " + unreadable.getMessage(), COULD_NOT_ASK);
        }
    }

    private static String required(String value, String option) throws CliFailure {
        if (value == null || value.isBlank()) {
            throw new CliFailure(option + " is required.", REFUSED);
        }
        return value.strip();
    }

    private static String trimTrailingNewlines(String text) {
        int end = text.length();
        while (end > 0 && (text.charAt(end - 1) == '\n' || text.charAt(end - 1) == '\r')) {
            end--;
        }
        return text.substring(0, end);
    }
}
