package eu.wohlben.qits.cli.access.worktree;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.projects.ProjectsApi;

import java.time.Instant;
import java.time.format.DateTimeParseException;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * What {@code qits worktree} asks the platform (qits-2982), on the projects service's existing
 * doors: the item, its project's repositories, the branch's deliveries, and the commits the
 * platform holds on a branch or in a release request. Never the worktree's own remote-tracking
 * refs: those are a node's cache, and may lag what the git host holds.
 */
final class Platform {

    /** The statuses at which an item's work is resolved, so its worktrees may go. */
    static final List<String> RESOLVED = List.of("VERIFIED", "DONE", "DROPPED");

    /**
     * The delivery steps at which the branch has left its request without going live through it: the
     * request was withdrawn, or the branch moved on to another. Its work may still have gone out
     * another way (a later request, another branch, a retired repository's last release).
     */
    static final Set<String> LEFT = Set.of("WITHDRAWN", "MOVED");

    private final ProjectsApi api;
    private Map<String, String> repositories;
    private final String projectId;

    Platform(ProjectsApi api, String projectId) {
        this.api = api;
        this.projectId = projectId;
    }

    /** One work item, as {@code qits worktree} needs it. */
    record Item(String id, String qid, String archetype, String projectId, String repositoryId, String status,
                String assignee) {

        /** {@code ticket/<qid>} or {@code epic/<qid>}. */
        String branch() {
            return (archetype.equals("EPIC") ? "epic/" : "ticket/") + qid;
        }
    }

    /**
     * The item {@code entity} names, or a usage failure for an archetype that has no branch of its
     * own: a feature, task or issue is worked on its epic's branch.
     */
    static Item item(ProjectsApi api, String entity) throws CliFailure, InterruptedException {
        String wanted = entity == null ? "" : entity.strip();
        if (wanted.isEmpty()) {
            throw new CliFailure("Name the item: its qualified id, like qits-123.", CliFailure.USAGE);
        }
        JsonNode work = api.work(wanted);
        Item item = new Item(text(work, "id"), text(work, "qualifiedId"), text(work, "archetype"),
                text(work, "projectId"), text(work, "repositoryId"), text(work, "status"), text(work, "assignee"));
        if (!Layout.QUALIFIED_ID.matcher(item.qid()).matches()) {
            throw new CliFailure("The platform answered " + SafeText.line(wanted) + " without a usable qualified id.",
                    CliFailure.FAILED);
        }
        if (!item.archetype().equals("TICKET") && !item.archetype().equals("EPIC")) {
            throw new CliFailure(item.qid() + " is a " + SafeText.line(item.archetype().toLowerCase())
                    + ": only a ticket or an epic has a branch of its own, so take its epic instead.", CliFailure.USAGE);
        }
        return item;
    }

    /** The project's repositories: id to name, read once. */
    Map<String, String> repositories() throws CliFailure, InterruptedException {
        if (repositories == null) {
            repositories = new LinkedHashMap<>();
            JsonNode answer = api.githost().projectRepositories(projectId);
            for (JsonNode repository : ProjectsApi.entries(answer, "repository")) {
                repositories.put(text(repository, "id"), text(repository, "name"));
            }
        }
        return repositories;
    }

    /** The id of the project's repository called {@code name}, or null when the project has none by that name. */
    String repositoryId(String name) throws CliFailure, InterruptedException {
        for (Map.Entry<String, String> entry : repositories().entrySet()) {
            if (entry.getValue().equals(name)) {
                return entry.getKey();
            }
        }
        return null;
    }

    /** The branch's deliveries in the project: one per repository that knows the branch. */
    List<JsonNode> deliveries(String branch) throws CliFailure, InterruptedException {
        List<JsonNode> deliveries = new ArrayList<>();
        api.release().branchDeliveries(branch, null, projectId).path("deliveries").forEach(deliveries::add);
        return deliveries;
    }

    /**
     * The latest of {@code deliveries} for each repository, in the order the repositories first
     * appear: the one changed last. A row without a readable time counts as the newest, and of two
     * that tie the one listed later wins.
     */
    static Map<String, JsonNode> latest(List<JsonNode> deliveries) {
        Map<String, JsonNode> latest = new LinkedHashMap<>();
        for (JsonNode delivery : deliveries) {
            latest.merge(text(delivery, "repository"), delivery,
                    (known, next) -> changedAt(next).compareTo(changedAt(known)) >= 0 ? next : known);
        }
        return latest;
    }

    private static Instant changedAt(JsonNode delivery) {
        try {
            return Instant.parse(text(delivery, "changedAt"));
        } catch (DateTimeParseException unreadable) {
            return Instant.MAX;
        }
    }

    /**
     * The repositories an item names, wrapper excluded: the item's own repository field, every
     * repository the branch's deliveries know (a branch already in a release request), then each
     * {@code extra}, in that order and without repeats.
     */
    Set<String> named(Item item, List<String> extra) throws CliFailure, InterruptedException {
        Set<String> names = new LinkedHashSet<>();
        if (!item.repositoryId().isBlank()) {
            String name = repositories().get(item.repositoryId());
            if (name != null && !name.isBlank()) {
                names.add(name);
            }
        }
        for (JsonNode delivery : deliveries(item.branch())) {
            String name = text(delivery, "repository");
            if (!name.isBlank()) {
                names.add(name);
            }
        }
        names.addAll(extra);
        return names;
    }

    /**
     * The commits the platform holds for {@code branch} in repository {@code repoId}: those on the
     * branch that are not on its parent, while the branch is there, and those the delivery's release
     * request carried (a release deletes the branch). Empty when the platform holds none.
     */
    Set<String> held(String repoId, String branch, JsonNode delivery) throws CliFailure, InterruptedException {
        Set<String> held = new LinkedHashSet<>(unmerged(repoId, branch));
        if (delivery != null && !text(delivery, "requestId").isBlank()) {
            for (JsonNode commit : api.release().releaseRequestCommits(repoId, text(delivery, "requestId")).path("commits")) {
                held.add(text(commit, "hash"));
            }
        }
        return held;
    }

    /**
     * The commits on {@code branch} in repository {@code repoId} that are not on its parent, newest
     * first; empty when the git host has no such branch any more.
     */
    List<String> unmerged(String repoId, String branch) throws CliFailure, InterruptedException {
        boolean there = false;
        for (JsonNode known : api.githost().branches(repoId).path("branches")) {
            there |= branch.equals(text(known, "name"));
        }
        List<String> commits = new ArrayList<>();
        if (there) {
            for (JsonNode commit : api.githost().commits(repoId, branch).path("commits")) {
                commits.add(text(commit, "hash"));
            }
        }
        return commits;
    }
}
