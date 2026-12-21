package eu.wohlben.qits.cli.access.githost;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.projects.ProjectsApi;
import eu.wohlben.qits.cli.access.projects.ProjectsContract;
import eu.wohlben.qits.cli.access.projects.RepositoryLocCommand;
import eu.wohlben.qits.pact.consumer.GoldenMasters.Operation;

import java.util.ArrayList;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/**
 * <b>What the commands ask qits-githost-goservice, and why</b> (qits-3387, epic qits-3368), through
 * {@link GithostApi}, written to {@code pacts/qits-platform-access-monorepo_qits-githost-goservice.json}.
 * <p>
 * The repository reads moved here from qits-projects: every lookup of {@code --repository} by id or
 * name ({@link ProjectsContract#REPOSITORY_SCOPED}), {@code qits repositories list} with a project
 * and with {@code --all}, {@code remote-login}'s project repository and its read of the backups after
 * the sign-in (qits-3753), the TUI's repository dropdown,
 * and the history reads (branches, commits, commit-changes, commit-diff, commit-subjects).
 * Repository archiving and unarchiving ({@code qits repositories archive} and {@code unarchive},
 * epic qits-3743) also live here, in the githost's state {@code an archived repository and an
 * active one}.
 * <p>
 * <b>The other repository writes</b> moved here when qits-projects-goservice stopped serving them
 * (qits-3841): {@code qits repositories create}, {@code delete} and {@code reconcile} in {@code a
 * project with a wrapper repository} (create addressed by the project's slug, as recorded: the door
 * takes its id or slug, and the command sends the id), {@code remote-login}'s backup sync after the
 * sign-in in {@code a repository with a backup twin}, and {@code qits repositories backup reset} in
 * {@code a repository whose backup twin has other history}. {@code qits repositories restore}
 * ({@code restoreProjectRepository}, qits-4315) waits in {@code a repository gone from the git host
 * with a backup twin}, and {@code delete}'s 409 archive-first in {@code a repository with history that
 * is not archived}, both pending until a golden-masters pin records them. The sign-in terminal itself is a
 * WebSocket the githost leaves out of its OpenAPI document and records no call for, so {@link
 * GithostApi#remoteLoginSocket} is an exclusion, as it was on qits-projects.
 * <p>
 * The states are the githost's own: {@code a project with a wrapper repository} for the lists (every
 * repository there has a name and an archetype), {@code a repository with a branch off main} for the
 * history, {@code a project whose components back up to twins} for {@code remote-login}'s backups.
 * A field null in some elements (a component, the main branch's parent) is read where it
 * is and bound only where the recording holds it ({@code held}).
 * <p>
 * {@code qits repositories loc} (qits-3659) is {@code listLoc}, in the githost's states {@code a
 * repository with counted lines} and {@code a repository not counted yet}, and the names it puts on
 * the ids from {@code listRepositoryRecords}. The lookup is asserted on the
 * entries rather than through {@link ProjectsApi#repository}, as in {@link ProjectsContract}.
 */
public final class GithostContract {

    static final String WRAPPER = "a project with a wrapper repository";
    /** {@code qits repositories remote-login} (qits-3753): repositories with a backup remote and a last backup. */
    static final String BACKED_UP = "a project whose components back up to twins";
    static final String BRANCH_OFF_MAIN = "a repository with a branch off main";
    /** {@code qits repositories loc} (qits-3659): a repository counted at its tip, the Components page's state. */
    static final String COUNTED = "a repository with counted lines";
    /** The same, not counted yet: no language. */
    static final String NOT_COUNTED = "a repository not counted yet";
    /**
     * {@code qits repositories archive} and {@code unarchive} (epic qits-3743): an already-archived
     * repository and an active one, so both calls answer {@code unchanged}; the CLI reads the same
     * fields either way.
     */
    static final String ARCHIVED_AND_ACTIVE = "an archived repository and an active one";
    /** What {@code archive} and {@code unarchive} print. */
    /** {@code remote-login}'s backup sync (qits-3841): a repository with a backup twin. */
    static final String BACKUP_TWIN = "a repository with a backup twin";
    /**
     * {@code qits repositories restore} (qits-4315): a repository gone from the git host whose GitHub
     * backup twin is still there. Pending until a golden-masters pin records it.
     */
    static final String GONE_WITH_TWIN = "a repository gone from the git host with a backup twin";
    /**
     * {@code qits repositories delete}'s refusal (qits-4315): a repository with history that is not
     * archived answers 409 archive-first. Pending until a golden-masters pin records it.
     */
    static final String NOT_ARCHIVED_WITH_HISTORY = "a repository with history that is not archived";
    /** {@code qits repositories backup reset} (qits-3841): a twin whose main shares no history with ours. */
    static final String TWIN_WITH_OTHER_HISTORY = "a repository whose backup twin has other history";
    /** What {@code backup reset} prints: the kind, the twin's main before and after, who decided and why. */
    static final List<String> BACKUP_RESET_ANSWER = List.of("kind", "twinShaBefore", "pushedSha", "decidedBy",
            "reason");
    static final List<String> ARCHIVE_ANSWER = List.of("outcome", "archived", "previousName", "name", "purged",
            "removedPackages", "branch", "qualifiedId", "detail");

    private static final CliPact BASE = CliPact.of("qits-githost-goservice", "qits-githost");

    @FunctionalInterface
    interface Call {
        void run(GithostApi api, Map<String, String> params, Operation recorded) throws Exception;
    }

    private static CliRow.Call api(Call call) {
        return (url, recorded) -> call.run(new GithostApi(new PlatformClient(Reached.CREDENTIAL), url),
                recorded.params(), recorded);
    }

    private static int recorded(Operation op, String array) {
        return BASE.masters().json(op.state(), op.operationId()).path(array).size();
    }

    private static String query(Operation recorded, String name) {
        return recorded.example(recorded.query().get(name).getFirst());
    }

    /** The literal segment after {@code marker} in the recorded path: a commit hash. */
    private static String segmentAfter(Operation recorded, String marker) {
        String path = recorded.examplePath();
        String rest = path.substring(path.indexOf(marker) + marker.length());
        int end = rest.indexOf('/');
        return end < 0 ? rest : rest.substring(0, end);
    }

    /** The lookup every repository-scoped command makes: each entry's id and name. */
    private static final Call FIND_REPOSITORY = (api, params, recorded) -> {
        List<JsonNode> repositories = ProjectsApi.entries(api.projectRepositories(params.get("projectId")),
                "repository");
        assertThat(repositories).hasSize(recorded(recorded, "entries")).allSatisfy(r -> {
            assertThat(ProjectsApi.text(r, "id")).isNotBlank();
            assertThat(ProjectsApi.text(r, "name")).isNotBlank();
        });
    };

    /** {@code qits repositories list}: name, archetype, component, archived and id. */
    private static final Call REPOSITORIES = (api, params, recorded) -> {
        List<JsonNode> repositories = ProjectsApi.entries(api.projectRepositories(params.get("projectId")),
                "repository");
        assertThat(repositories).hasSize(recorded(recorded, "entries")).allSatisfy(r -> {
            assertThat(ProjectsApi.text(r, "name")).isNotBlank();
            assertThat(ProjectsApi.text(r, "archetype")).isNotBlank();
            assertThat(r.path("archived").isBoolean()).isTrue();
            assertThat(ProjectsApi.text(r, "id")).isNotBlank();
        });
    };

    /** {@code qits tui}: the lookup, and the repository dropdown's name and archetype of each. */
    private static final Call REPOSITORY_CHOICES = (api, params, recorded) -> {
        FIND_REPOSITORY.run(api, params, recorded);
        assertThat(ProjectsApi.entries(api.projectRepositories(params.get("projectId")), "repository"))
                .isNotEmpty().allSatisfy(r -> assertThat(ProjectsApi.text(r, "archetype")).isNotBlank());
    };

    /**
     * {@code qits repositories remote-login}: the lookup, without --repository the sign-in through
     * the wrapper's repository, and after the sign-in each repository's backup remote and last
     * backup (qits-3753).
     */
    private static final Call WRAPPER_REPOSITORY = (api, params, recorded) -> {
        FIND_REPOSITORY.run(api, params, recorded);
        JsonNode answer = api.projectRepositories(params.get("projectId"));
        assertThat(ProjectsApi.text(answer.path("wrapper"), "repositoryId"))
                .isEqualTo(params.get("wrapperRepositoryId"));
        assertThat(ProjectsApi.entries(answer, "repository")).anySatisfy(r -> {
            assertThat(ProjectsApi.text(r, "backupUrl")).isNotBlank();
            assertThat(ProjectsApi.text(r.path("lastBackup"), "outcome")).isNotBlank();
            assertThat(ProjectsApi.text(r.path("lastBackup"), "at")).isNotBlank();
            assertThat(ProjectsApi.text(r.path("lastBackup"), "detail")).isNotBlank();
        });
    };

    /** The two commands whose one row binds the lookup together with what else they read of the list. */
    private static final List<String> READ_MORE = List.of("qits repositories remote-login", "qits tui");

    /** {@code qits repositories list --all}: every row with its project, archived state and whether its wrapper declares it. */
    private static final Call ALL_REPOSITORIES = (api, params, recorded) -> {
        JsonNode all = api.repositoryRecords().path("repositories");
        assertThat(all.size()).isEqualTo(recorded(recorded, "repositories"));
        all.forEach(r -> {
            assertThat(ProjectsApi.text(r, "id")).isNotBlank();
            assertThat(ProjectsApi.text(r, "name")).isNotBlank();
            assertThat(r.path("declared").isBoolean()).isTrue();
            assertThat(r.path("archived").isBoolean()).isTrue();
        });
    };

    /** {@code qits repositories branches}: each branch's name and whether it can be cleaned up. */
    private static final Call BRANCHES = (api, params, recorded) -> {
        JsonNode branches = api.branches(params.get("repositoryId")).path("branches");
        assertThat(branches.size()).isEqualTo(recorded(recorded, "branches"));
        assertThat(branches).isNotEmpty().allSatisfy(b -> {
            assertThat(ProjectsApi.text(b, "name")).isNotBlank();
            assertThat(b.path("canCleanup").isBoolean()).isTrue();
        });
    };

    /** {@code qits repositories commits}: hash, date, author, files and subject of each commit, and the cut. */
    private static final Call COMMITS = (api, params, recorded) -> {
        String branch = query(recorded, "branch");
        JsonNode answer = api.commits(params.get("repositoryId"), branch);
        assertThat(ProjectsApi.text(answer, "branch")).isEqualTo(branch);
        assertThat(answer.path("truncated").isBoolean()).isTrue();
        assertThat(answer.path("commits")).isNotEmpty().allSatisfy(c -> {
            assertThat(ProjectsApi.text(c, "shortHash")).isNotBlank();
            assertThat(ProjectsApi.text(c, "date")).isNotBlank();
            assertThat(ProjectsApi.text(c, "author")).isNotBlank();
            assertThat(ProjectsApi.text(c, "message")).isNotBlank();
            assertThat(c.path("files").isArray()).isTrue();
        });
    };

    /** {@code qits repositories commit-changes}: each file's path and change type, and the cut. */
    private static final Call COMMIT_CHANGES = (api, params, recorded) -> {
        JsonNode answer = api.commitChanges(params.get("repositoryId"), segmentAfter(recorded, "/commits/"), null);
        assertThat(answer.path("truncated").isBoolean()).isTrue();
        assertThat(answer.path("total").isNumber()).isTrue();
        assertThat(answer.path("files")).isNotEmpty().allSatisfy(f -> {
            assertThat(ProjectsApi.text(f, "path")).isNotBlank();
            assertThat(ProjectsApi.text(f, "changeType")).isNotBlank();
        });
    };

    /** {@code qits repositories commit-diff}: the file, its change and its diff, and the cut. */
    private static final Call COMMIT_DIFF = (api, params, recorded) -> {
        String path = query(recorded, "path");
        JsonNode diff = api.commitDiff(params.get("repositoryId"), segmentAfter(recorded, "/commits/"), path, null);
        assertThat(ProjectsApi.text(diff, "path")).isEqualTo(path);
        assertThat(ProjectsApi.text(diff, "diff")).isNotBlank();
        assertThat(diff.path("truncated").isBoolean()).isTrue();
    };

    /** {@code qits repositories commit-subjects --branch}: the branch, the counts and the commits that do not comply. */
    private static final Call COMMIT_SUBJECTS = (api, params, recorded) -> {
        JsonNode answer = api.commitSubjects(params.get("repositoryId"), query(recorded, "branch"), null);
        assertThat(ProjectsApi.text(answer, "branch")).isNotBlank();
        for (String count : List.of("total", "nonComplying")) {
            assertThat(answer.path("counts").path(count).isNumber()).as(count).isTrue();
        }
        assertThat(answer.path("nonComplying")).isNotEmpty().allSatisfy(c -> {
            assertThat(ProjectsApi.text(c, "shortHash")).isNotBlank();
            assertThat(ProjectsApi.text(c, "authorName")).isNotBlank();
            assertThat(ProjectsApi.text(c, "subject")).isNotBlank();
        });
    };

    /** What {@code qits repositories loc} prints of each repository and language (qits-3659). */
    static final List<String> LOC = List.of("entries[].repositoryId", "entries[].commitSha", "entries[].status",
            "entries[].languages[].language", "entries[].languages[].category", "entries[].languages[].mainLines",
            "entries[].languages[].testLines");

    /** {@code qits repositories loc}: one table row per repository and language, the repository by its id. */
    private static final Call LOC_COUNTED = (api, params, recorded) -> {
        JsonNode answer = api.loc();
        List<List<String>> rows = RepositoryLocCommand.rows(answer, Map.of());
        assertThat(rows).isNotEmpty().allSatisfy(row -> {
            assertThat(row.getFirst()).isEqualTo(params.get("repositoryId"));
            assertThat(row.get(3)).isNotEqualTo("-");
        });
    };

    /** {@code qits repositories loc} before the first count: one row with no language. */
    private static final Call LOC_PENDING = (api, params, recorded) -> {
        JsonNode answer = api.loc();
        assertThat(RepositoryLocCommand.rows(answer, Map.of(params.get("repositoryId"), "named")))
                .singleElement().satisfies(row -> {
                    assertThat(row.getFirst()).isEqualTo("named");
                    assertThat(row.get(3)).isEqualTo("-");
                });
    };

    /** {@code qits repositories loc}'s names: each record's id and name. */
    private static final Call LOC_NAMES = (api, params, recorded) -> {
        JsonNode all = api.repositoryRecords().path("repositories");
        assertThat(all).isNotEmpty().allSatisfy(r -> {
            assertThat(ProjectsApi.text(r, "id")).isNotBlank();
            assertThat(ProjectsApi.text(r, "name")).isNotBlank();
        });
    };

    /** {@code qits repositories archive}: outcome, archived, names, purge flag and detail. */
    private static final Call ARCHIVE_REPOSITORY = (api, params, recorded) -> {
        JsonNode answer = api.archiveRepository(params.get("archivedRepositoryId"));
        assertThat(ProjectsApi.text(answer, "outcome")).isNotBlank();
        assertThat(answer.path("archived").isBoolean()).isTrue();
        assertThat(ProjectsApi.text(answer, "previousName")).isNotBlank();
        assertThat(ProjectsApi.text(answer, "name")).isNotBlank();
        assertThat(answer.path("purged").isBoolean()).isTrue();
        assertThat(ProjectsApi.text(answer, "detail")).isNotBlank();
    };

    /** {@link #ARCHIVE_REPOSITORY}'s mirror. */
    private static final Call UNARCHIVE_REPOSITORY = (api, params, recorded) -> {
        JsonNode answer = api.unarchiveRepository(params.get("activeRepositoryId"));
        assertThat(ProjectsApi.text(answer, "outcome")).isNotBlank();
        assertThat(answer.path("archived").isBoolean()).isTrue();
        assertThat(ProjectsApi.text(answer, "previousName")).isNotBlank();
        assertThat(ProjectsApi.text(answer, "name")).isNotBlank();
        assertThat(answer.path("purged").isBoolean()).isTrue();
        assertThat(ProjectsApi.text(answer, "detail")).isNotBlank();
    };

    /**
     * {@code qits repositories create}: the recorded name, component and archetype as sent; the table
     * prints the name, archetype, component, id and wrapper path.
     */
    private static final Call CREATE_REPOSITORY = (api, params, recorded) -> {
        JsonNode body = CliRow.exampleBody(recorded);
        String name = body.path("name").asText();
        JsonNode created = api.createRepository(params.get("projectSlug"), name, body.path("component").asText(null),
                body.path("archetype").asText(null));
        assertThat(ProjectsApi.text(created.path("repository"), "name")).isEqualTo(name);
        assertThat(ProjectsApi.text(created.path("repository"), "archetype")).isNotBlank();
        assertThat(ProjectsApi.text(created.path("repository"), "id")).isNotBlank();
        assertThat(ProjectsApi.text(created, "wrapperPath")).isNotBlank();
    };

    /** {@code qits repositories delete}: the -o json form prints the answer; the table reads nothing but success. */
    private static final Call DELETE_REPOSITORY = (api, params, recorded) ->
            assertThat(api.deleteRepository(params.get("undeclaredRepositoryId")).path("success").asBoolean()).isTrue();

    /**
     * {@code qits repositories delete} of a repository with history that is not archived: the client
     * fails with the 409 and the githost's {@code error} and {@code detail}, which the command prints.
     */
    private static final Call DELETE_REFUSED_ARCHIVE_FIRST = (api, params, recorded) -> {
        JsonNode said = BASE.masters().json(recorded.state(), recorded.operationId());
        assertThatThrownBy(() -> api.deleteRepository(params.get("repositoryId")))
                .isInstanceOfSatisfying(CliFailure.class, f -> {
                    assertThat(f.status()).isEqualTo(409);
                    assertThat(f.getMessage()).contains(ProjectsApi.text(said, "error"))
                            .contains(ProjectsApi.text(said, "detail"));
                });
    };

    /**
     * {@code qits repositories restore}: the recorded name, url, component and archetype as sent; the
     * table prints the repository's name, archived, archetype, component, backup url and id.
     */
    private static final Call RESTORE_REPOSITORY = (api, params, recorded) -> {
        JsonNode body = CliRow.exampleBody(recorded);
        JsonNode repository = api.restoreRepository(params.get("projectId"), body.path("name").asText(),
                body.path("url").asText(null), body.path("component").asText(null),
                body.path("archetype").asText(null)).path("repository");
        assertThat(ProjectsApi.text(repository, "name")).startsWith("archived_");
        assertThat(repository.path("archived").asBoolean()).isTrue();
        assertThat(ProjectsApi.text(repository, "id")).isNotBlank();
    };

    /** {@code qits repositories reconcile}: each entry's name, outcome, archetype, path and warning. */
    private static final Call RECONCILE = (api, params, recorded) ->
            assertThat(api.reconcileRepositories(params.get("projectId")).path("entries")).isNotEmpty()
                    .allSatisfy(e -> {
                        assertThat(ProjectsApi.text(e, "name")).isNotBlank();
                        assertThat(ProjectsApi.text(e, "outcome")).isNotBlank();
                    });

    /** {@code qits repositories remote-login} after the sign-in: how many backups were asked for. */
    private static final Call BACKUP_SYNC = (api, params, recorded) ->
            assertThat(api.backupSyncProject(params.get("projectId")).path("scheduled").isNumber()).isTrue();

    /** {@code qits repositories backup reset}: the recorded reason as sent; the table prints the decision. */
    private static final Call BACKUP_RESET = (api, params, recorded) -> {
        JsonNode answer = api.backupReset(params.get("repositoryId"),
                CliRow.exampleBody(recorded).path("reason").asText());
        for (String field : List.of("kind", "pushedSha", "decidedBy", "reason")) {
            assertThat(ProjectsApi.text(answer, field)).as(field).isNotBlank();
        }
    };

    static final List<CliRow> ROWS = rows();

    public static final CliPact CONTRACT = BASE.client(GithostApi.class)
            .excluded("GithostApi#remoteLoginSocket", "the backup-remote sign-in terminal, a WebSocket the githost"
                    + " serves outside its OpenAPI document (backups.RemoteLoginRoute) and records no call for")
            .excluded("GithostApi#client", "the client the doors are called with, handed to the sign-in socket")
            .rows(ROWS);

    private static List<CliRow> rows() {
        List<CliRow> rows = new ArrayList<>();
        ProjectsContract.REPOSITORY_SCOPED.stream().filter(c -> !READ_MORE.contains(c)).forEach(c -> rows.add(
                row(c, WRAPPER, "listProjectRepositoryRecords", "projectRepositories", FIND_REPOSITORY)
                        .consumes("entries[].repository.id", "entries[].repository.name")));
        rows.add(row("qits repositories list", WRAPPER, "listProjectRepositoryRecords", "projectRepositories",
                REPOSITORIES).consumes(held(WRAPPER, "listProjectRepositoryRecords",
                List.of("entries[].repository.name", "entries[].repository.archetype",
                        "entries[].repository.component", "entries[].repository.archived",
                        "entries[].repository.id"))));
        rows.add(row("qits repositories list", WRAPPER, "listRepositoryRecords", "repositoryRecords",
                ALL_REPOSITORIES).consumes(prefixed("repositories[].", List.of("id", "projectId", "name",
                "archetype", "declared", "archived"))));
        rows.add(row("qits repositories remote-login", BACKED_UP, "listProjectRepositoryRecords",
                "projectRepositories", WRAPPER_REPOSITORY).consumes(held(BACKED_UP, "listProjectRepositoryRecords",
                List.of("entries[].repository.id", "entries[].repository.name", "entries[].repository.backupUrl",
                        "entries[].repository.lastBackup.outcome", "entries[].repository.lastBackup.at",
                        "entries[].repository.lastBackup.detail", "wrapper.repositoryId"))));
        rows.add(row("qits tui", WRAPPER, "listProjectRepositoryRecords", "projectRepositories",
                REPOSITORY_CHOICES).consumes("entries[].repository.id", "entries[].repository.name",
                "entries[].repository.archetype"));

        rows.add(row("qits repositories branches", BRANCH_OFF_MAIN, "listRepositoryBranches", "branches", BRANCHES)
                .consumes(held(BRANCH_OFF_MAIN, "listRepositoryBranches", prefixed("branches[].",
                        List.of("name", "parent", "ahead", "behind", "canCleanup")))));
        rows.add(row("qits repositories commits", BRANCH_OFF_MAIN, "listBranchCommits", "commits", COMMITS)
                .consumes("branch", "truncated", "commits[].shortHash", "commits[].date", "commits[].author",
                        "commits[].message", "commits[].files"));
        rows.add(row("qits repositories commit-changes", BRANCH_OFF_MAIN, "listCommitChanges", "commitChanges",
                COMMIT_CHANGES).consumes(held(BRANCH_OFF_MAIN, "listCommitChanges",
                List.of("truncated", "total", "files[].path", "files[].oldPath", "files[].changeType"))));
        rows.add(row("qits repositories commit-diff", BRANCH_OFF_MAIN, "getCommitFileDiff", "commitDiff",
                COMMIT_DIFF).consumes("path", "changeType", "diff", "truncated"));
        rows.add(row("qits repositories commit-subjects", BRANCH_OFF_MAIN, "measureCommitSubjects",
                "commitSubjects", COMMIT_SUBJECTS).consumes("branch", "counts.total", "counts.nonComplying",
                "nonComplying[].shortHash", "nonComplying[].authorName", "nonComplying[].subject"));

        rows.add(row("qits repositories loc", COUNTED, "listLoc", "loc", LOC_COUNTED)
                .consumes(held(COUNTED, "listLoc", LOC)).anyLength("entries[].languages"));
        rows.add(row("qits repositories loc", NOT_COUNTED, "listLoc", "loc", LOC_PENDING)
                .consumes("entries[].repositoryId", "entries[].commitSha", "entries[].status", "entries[].languages"));
        rows.add(row("qits repositories loc", WRAPPER, "listRepositoryRecords", "repositoryRecords", LOC_NAMES)
                .consumes("repositories[].id", "repositories[].name"));

        rows.add(row("qits repositories archive", ARCHIVED_AND_ACTIVE, "archiveRepository", "archiveRepository",
                ARCHIVE_REPOSITORY)
                .consumes(held(ARCHIVED_AND_ACTIVE, "archiveRepository", ARCHIVE_ANSWER))
                .request("POST /githost/api/repositories/{archivedRepositoryId}/archive"));
        rows.add(row("qits repositories unarchive", ARCHIVED_AND_ACTIVE, "unarchiveRepository",
                "unarchiveRepository", UNARCHIVE_REPOSITORY)
                .consumes(held(ARCHIVED_AND_ACTIVE, "unarchiveRepository", ARCHIVE_ANSWER))
                .request("POST /githost/api/repositories/{activeRepositoryId}/unarchive"));

        // The repository writes, off qits-projects since it stopped serving them (qits-3841).
        rows.add(row("qits repositories create", WRAPPER, "createProjectRepository", "createRepository",
                CREATE_REPOSITORY).consumes("repository.name", "repository.archetype", "repository.component",
                "repository.id", "wrapperPath"));
        rows.add(row("qits repositories delete", WRAPPER, "deleteProjectRepository", "deleteRepository",
                DELETE_REPOSITORY).consumes("success"));
        rows.add(row("qits repositories delete", NOT_ARCHIVED_WITH_HISTORY, "deleteProjectRepository",
                "deleteRepository", DELETE_REFUSED_ARCHIVE_FIRST).consumes("error", "detail")
                .request("DELETE /githost/api/repositories/{repositoryId}"));
        rows.add(row("qits repositories restore", GONE_WITH_TWIN, "restoreProjectRepository", "restoreRepository",
                RESTORE_REPOSITORY).consumes(held(GONE_WITH_TWIN, "restoreProjectRepository",
                List.of("repository.name", "repository.archived", "repository.archetype", "repository.component",
                        "repository.backupUrl", "repository.id")))
                .request("POST /githost/api/projects/{projectId}/repositories/restore"));
        rows.add(row("qits repositories reconcile", WRAPPER, "reconcileProjectRepositories", "reconcileRepositories",
                RECONCILE).consumes(prefixed("entries[].", List.of("name", "outcome", "archetype", "path", "warning"))));
        rows.add(row("qits repositories remote-login", BACKUP_TWIN, "backupSyncProjectRepositories",
                "backupSyncProject", BACKUP_SYNC).consumes("scheduled"));
        rows.add(row("qits repositories backup reset", TWIN_WITH_OTHER_HISTORY, "backupResetRepository",
                "backupReset", BACKUP_RESET).consumes(held(TWIN_WITH_OTHER_HISTORY, "backupResetRepository",
                BACKUP_RESET_ANSWER)));
        return List.copyOf(rows);
    }

    private static CliRow row(String command, String state, String operationId, String method, Call call) {
        return CliRow.of(command, state, operationId, "GithostApi#" + method, api(call));
    }

    private static List<String> prefixed(String prefix, List<String> paths) {
        return paths.stream().map(p -> prefix + p).toList();
    }

    /** The paths the recording holds: the command reads the others only where the service sends them. */
    private static List<String> held(String state, String operationId, List<String> paths) {
        return BASE.held(state, operationId, paths);
    }

    private GithostContract() {
    }
}
