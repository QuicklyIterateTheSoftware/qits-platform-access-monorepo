package eu.wohlben.qits.cli.access.githost;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;

import java.io.PrintStream;
import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

/**
 * The repository reads of qits-githost-goservice ({@code /githost/api}, qits-3387), read as JSON
 * trees like every platform answer: a project's repositories, every repository, and a repository's
 * branches, commits, a commit's files and one file's diff, its commit subjects, and every
 * repository's lines of code ({@link #loc}).
 * <p>
 * These reads moved here from qits-projects. The githost follows qits-projects' repository rows and
 * may be up to about a minute behind it, so a repository made a moment ago may not be listed yet.
 * Repository archiving and unarchiving ({@link #archiveRepository}, {@link #unarchiveRepository},
 * epic qits-3743) also live here, and so, since qits-projects-goservice stopped serving them
 * (qits-3841), do the other repository writes: create, delete, reconcile, the backup sync and
 * reset, and the remote-login socket.
 * <p>
 * The answers are qits-projects' answers, plus {@code truncated} where the githost cuts a list or a
 * diff ({@link #truncation}).
 */
public final class GithostApi {

    private static final ObjectMapper JSON = new ObjectMapper();

    private final PlatformClient client;
    private final String base;

    public GithostApi(PlatformClient client, String base) {
        this.client = client;
        this.base = base;
    }

    /** This home's credential, and the githost's address from {@code --githost-url} or the defaults. */
    public static GithostApi connect(CliContext context, String githostUrl) throws CliFailure, InterruptedException {
        return new GithostApi(new PlatformClient(context.credential()),
                PlatformUrls.githost(githostUrl, context.env(), context.idpUrl()));
    }

    /**
     * {@code {"entries":[{"repository":{…},"declared":…}],"wrapper":{…}}}: the project's rows by
     * name. The project is its id or its slug; one the githost does not know answers no entries.
     */
    public JsonNode projectRepositories(String project) throws CliFailure, InterruptedException {
        return client.get(uri("/githost/api/projects/" + segment(project) + "/repositories"));
    }

    /** {@code {"repositories":[{id, projectId, name, mainBranch, archetype, declared, …}]}}: every project's. */
    public JsonNode repositoryRecords() throws CliFailure, InterruptedException {
        return client.get(uri("/githost/api/repository-records"));
    }

    /**
     * {@code {"entries":[{repositoryId, commitSha, status, languages:[{language, category, mainLines,
     * testLines}]}]}} (qits-3659): the lines of code of every repository at its main's tip, per language,
     * as the landing app's Components page reads them. {@code status} is COUNTED, STALE (counted at an
     * older commit, a new count is on its way), PENDING (not counted yet) or another word the githost
     * adds; {@code languages} is empty until a count exists.
     */
    public JsonNode loc() throws CliFailure, InterruptedException {
        return client.get(uri("/githost/api/loc"));
    }

    /**
     * {@code {"branches":[{name, parent, ahead, behind, canCleanup}]}}. {@code canCleanup} is false for
     * every branch until the githost asks qits-workspaces what holds a branch.
     */
    public JsonNode branches(String repoId) throws CliFailure, InterruptedException {
        return client.get(uri(repositoryPath(repoId) + "/branches"));
    }

    /**
     * {@code {branch, parent, commits:[…], truncated}}: the commits on the branch that are not on its
     * parent, newest first, at most 1000.
     */
    public JsonNode commits(String repoId, String branch) throws CliFailure, InterruptedException {
        List<String> query = new ArrayList<>();
        addQuery(query, "branch", branch);
        return client.get(uri(repositoryPath(repoId) + "/commits" + query(query)));
    }

    /**
     * {@code {commit, parent, files:[{path, oldPath, changeType, …}], truncated, total}}, at most 2000
     * files. A null parent is the first parent.
     */
    public JsonNode commitChanges(String repoId, String hash, String parent) throws CliFailure, InterruptedException {
        List<String> query = new ArrayList<>();
        addQuery(query, "parent", parent);
        return client.get(uri(repositoryPath(repoId) + "/commits/" + segment(hash) + "/changes" + query(query)));
    }

    /** {@code {path, changeType, diff, truncated}}: one file's unified diff; no text over 1 MiB. */
    public JsonNode commitDiff(String repoId, String hash, String path, String parent)
            throws CliFailure, InterruptedException {
        List<String> query = new ArrayList<>();
        addQuery(query, "path", path);
        addQuery(query, "parent", parent);
        return client.get(uri(repositoryPath(repoId) + "/commits/" + segment(hash) + "/diff" + query(query)));
    }

    /** {@code {repositoryId, branch, limit, counts, nonComplying:[…], qualifiedIds}}. */
    public JsonNode commitSubjects(String repoId, String branch, Integer limit) throws CliFailure, InterruptedException {
        List<String> query = new ArrayList<>();
        addQuery(query, "branch", branch);
        addQuery(query, "limit", limit == null ? null : limit.toString());
        return client.get(uri(repositoryPath(repoId) + "/commit-subjects" + query(query)));
    }

    // --- archiving a repository (epic qits-3743) ---

    /**
     * {@code {outcome, archived, previousName?, name?, purged?, removedPackages?, branch?, commit?,
     * releaseRequestId?, qualifiedId?, detail}}: archives the repository in the catalog without
     * purging published packages (bodiless POST). See {@link #archiveRepository(String, boolean)}.
     */
    public JsonNode archiveRepository(String repoId) throws CliFailure, InterruptedException {
        return archiveRepository(repoId, false);
    }

    /**
     * Archives the repository in the catalog (epic qits-3743): runs safety pre-checks, optionally
     * purges published packages when {@code purge} is true, renames any GitHub backup twin to
     * {@code archived_<name>}, marks the repository archived and renames it to
     * {@code archived_<name>}, and opens a wrapper release request on {@code archive/<oldName>}
     * when declared. Sends a bodiless POST when {@code purge} is false, and {@code {"purge":true}}
     * when {@code purge} is true.
     */
    public JsonNode archiveRepository(String repoId, boolean purge) throws CliFailure, InterruptedException {
        URI target = uri(repositoryPath(repoId) + "/archive");
        if (!purge) {
            return client.post(target);
        }
        ObjectNode body = JSON.createObjectNode();
        body.put("purge", true);
        return client.post(target, body);
    }

    /**
     * {@link #archiveRepository}'s mirror: strips the {@code archived_} prefix, renames any GitHub
     * backup twin back, clears archived in the catalog and restores the name without touching the
     * wrapper.
     */
    public JsonNode unarchiveRepository(String repoId) throws CliFailure, InterruptedException {
        return client.post(uri(repositoryPath(repoId) + "/unarchive"));
    }

    /**
     * {@code {"repository":{…},"projectId":…}}: a repository that is gone from the platform's git
     * host brought back from its GitHub backup twin straight into the archive, as {@code
     * archived_<name>} (qits-4315, {@code restoreProjectRepository}): the row is archived and the twin
     * is renamed to {@code archived_<name>}. A restore already made answers that row again (200).
     * {@code name} is the repository's original name, never {@code archived_<name>}; a null {@code
     * url} lets the githost find the twin by that name. A null component or archetype omits the
     * field. Refusals carry the githost's {@code error} and {@code detail}: {@code no-twin} (404),
     * {@code still-present} (409, a live repository has that name: archive it instead) and {@code
     * backup-url-refused} (400). The project is its id or its slug.
     */
    public JsonNode restoreRepository(String project, String name, String url, String component, String archetype)
            throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        body.put("name", name);
        if (url != null && !url.isBlank()) {
            body.put("url", url.strip());
        }
        if (component != null && !component.isBlank()) {
            body.put("component", component.strip());
        }
        if (archetype != null && !archetype.isBlank()) {
            body.put("archetype", archetype.strip().toUpperCase(Locale.ROOT));
        }
        return client.post(uri("/githost/api/projects/" + segment(project) + "/repositories/restore"), body);
    }

    // --- the repository writes (qits-3841) ---

    /**
     * {@code {"repository":{…},"projectId":…,"wrapperPath":…}}: a blank repository on the platform's
     * git host, and the wrapper entry that names it, which is the same statement made twice
     * ({@code createProjectRepository}).
     * <p>
     * The name's role suffix (owner ruling 2026-11-03) decides nothing: a kind is stated by {@code
     * archetype}, or by the repository's own {@code .config/qits/repository.yml} once the wrapper
     * reconcile runs; with neither, the row has no archetype at all. A null {@code archetype} here
     * omits the field. A null component lets the wrapper's own layout decide where the entry is
     * mounted. The project is its id or its slug.
     */
    public JsonNode createRepository(String project, String name, String component, String archetype)
            throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        body.put("name", name);
        if (component != null && !component.isBlank()) {
            body.put("component", component.strip());
        }
        if (archetype != null && !archetype.isBlank()) {
            body.put("archetype", archetype.strip().toUpperCase(Locale.ROOT));
        }
        return client.post(uri("/githost/api/projects/" + segment(project) + "/repositories"), body);
    }

    /**
     * {@code {"success":true}}: the repository's row, its names and its bare are gone
     * ({@code deleteProjectRepository}). A repository the wrapper still declares is refused (409,
     * still-declared), and so is one that has history and is not archived (409, archive-first,
     * qits-4315): retiring a repository is archiving it, and only an archived repository or one with
     * no history can be deleted.
     */
    public JsonNode deleteRepository(String repoId) throws CliFailure, InterruptedException {
        return client.delete(uri(repositoryPath(repoId)));
    }

    /**
     * {@code {projectId, wrapperRepositoryId, branch, entries:[{path, name, repositoryId, archetype,
     * component, outcome, warning}]}}: the project's repository rows brought in line with what its
     * wrapper declares on main ({@code reconcileProjectRepositories}). A row no entry declares is
     * UNDECLARED, with a null path.
     */
    public JsonNode reconcileRepositories(String project) throws CliFailure, InterruptedException {
        return client.post(uri("/githost/api/projects/" + segment(project) + "/repositories/reconcile"));
    }

    /**
     * {@code {"projectId", "scheduled"}}: every repository of the project that has a backup twin,
     * queued for a push to it (202, {@code backupSyncProjectRepositories}). The pushes run after the
     * answer, so it says how many, never how they went; each outcome lands on its repository's
     * {@code lastBackup}.
     */
    public JsonNode backupSyncProject(String project) throws CliFailure, InterruptedException {
        return client.post(uri("/githost/api/projects/" + segment(project) + "/repositories/backup-sync"));
    }

    /**
     * {@code {repositoryId, kind, twinShaBefore, pushedSha, decidedBy, decidedAt, reason}}: the
     * repository's backup twin, whose main holds history ours does not share (a forge's seed
     * commit), made ours (qits-1885, {@code backupResetRepository}). A twin with no main, at ours or
     * behind it is fast-forwarded ({@code FAST_FORWARD}); one with unrelated history has its main
     * replaced ({@code UNRELATED_RESET}); one ahead or diverged is refused (409) and nothing is
     * pushed. {@code twinShaBefore} is null when the twin had no main.
     * <p>
     * The door decides who may act itself (a verified person, the project's own delivery desk, or
     * qits:system) and words its own 403, so the client's generic "reads but does not write" hint
     * stays off.
     */
    public JsonNode backupReset(String repoId, String reason) throws CliFailure, InterruptedException {
        ObjectNode body = JSON.createObjectNode();
        body.put("reason", reason);
        return client.post(uri(repositoryPath(repoId) + "/backup-reset"), body, false);
    }

    /**
     * The repository's backup-remote sign-in terminal, {@code WS
     * /githost/api/repositories/{id}/remote-login}: {@code ws} for an http base and {@code wss} for
     * https, as the workspaces terminal socket is derived.
     */
    public URI remoteLoginSocket(String repoId) throws CliFailure {
        URI http = uri(repositoryPath(repoId) + "/remote-login");
        String scheme = switch (http.getScheme().toLowerCase(Locale.ROOT)) {
            case "https", "wss" -> "wss";
            case "http", "ws" -> "ws";
            default -> throw new CliFailure("'" + base + "' is not a usable githost address. Give an http or "
                    + "https base URL.", CliFailure.USAGE);
        };
        return URI.create(scheme + http.toString().substring(http.getScheme().length()));
    }

    /** The client the doors are called with; a socket opened beside them carries the same credential. */
    public PlatformClient client() {
        return client;
    }

    /**
     * One line on {@code err} when the githost cut {@code answer} short ({@code truncated: true}):
     * what was cut, in the words of {@code what}. Nothing when it did not.
     */
    public static void truncation(PrintStream err, JsonNode answer, String what) {
        if (answer != null && answer.path("truncated").asBoolean(false)) {
            err.println(what);
        }
    }

    private static String repositoryPath(String repoId) {
        return "/githost/api/repositories/" + segment(repoId);
    }

    private static void addQuery(List<String> query, String name, String value) {
        if (value != null && !value.isBlank()) {
            query.add(name + "=" + URLEncoder.encode(value.strip(), StandardCharsets.UTF_8));
        }
    }

    private static String query(List<String> query) {
        return query.isEmpty() ? "" : "?" + String.join("&", query);
    }

    private URI uri(String path) throws CliFailure {
        try {
            URI uri = URI.create(base + path);
            if (uri.getScheme() == null || uri.getHost() == null) {
                throw new IllegalArgumentException("no scheme or host");
            }
            return uri;
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + base + "' is not a usable githost address.", CliFailure.USAGE);
        }
    }

    private static String segment(String value) {
        return URLEncoder.encode(value, StandardCharsets.UTF_8).replace("+", "%20");
    }
}
