package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Optional;
import java.util.regex.Pattern;
import java.util.stream.Collectors;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;

/**
 * The GitHub token a project's backups push with (qits-3838), and what a person does to put a new
 * one in place when it is missing or GitHub refuses it.
 * <p>
 * The backups reach GitHub through qits-egress-goservice (qits-3837): the project wrapper's
 * {@code .config/qits/egress.yml} grants qits-githost-goservice the routes {@code backup-git} and
 * {@code backup-api} with {@code secret: GITHUB_BACKUP}, which qits-deployments resolves to the
 * project-namespaced setting {@code QITS_EGRESS_SECRET_PROJECT_<SLUG>_GITHUB_BACKUP} of application
 * qits-egress-goservice (the slug upper-cased, {@code -} to {@code _};
 * {@code EgressDeclarationParser.projectSecret}). The egress reads its secrets once at boot.
 * <p>
 * Everything is derived from the githost's repository list ({@code GET
 * /githost/api/projects/{id}/repositories}) and the project's slug: the organisation is the GitHub
 * organisation of the wrapper's backup url (else of any absolute github.com backup url). The
 * environment is the platform's one environment, {@code dev}: the list does not name it.
 */
final class BackupToken {

    /** The secret's name in the project's {@code egress.yml}. */
    static final String SECRET = "GITHUB_BACKUP";

    /** The application whose settings hold the egress secrets. */
    static final String APPLICATION = "qits-egress-goservice";

    /** The platform's one environment, where qits-egress-goservice runs. */
    static final String ENVIRONMENT = "dev";

    /** GitHub's form for a new fine-grained personal access token. */
    static final String NEW_TOKEN = "https://github.com/settings/personal-access-tokens/new";

    private static final Pattern ORG = Pattern.compile("[A-Za-z0-9][A-Za-z0-9-]*");

    private BackupToken() {
    }

    /**
     * Whether a repository's last backup says the token is missing or refused: {@code AUTH_REQUIRED}
     * (GitHub refused the credentials), or a {@code FAILED} whose git output carries the egress's
     * answer for a route whose secret is not configured ({@code 502}, {@code secret not configured}).
     */
    static boolean needed(JsonNode answer) {
        for (JsonNode repository : ProjectsApi.entries(answer, "repository")) {
            if (text(repository, "backupUrl").isEmpty()) {
                continue;
            }
            JsonNode last = repository.path("lastBackup");
            String outcome = text(last, "outcome");
            String detail = text(last, "detail");
            if ("AUTH_REQUIRED".equals(outcome) || ("FAILED".equals(outcome)
                    && (detail.contains("secret not configured") || detail.contains("returned error: 502")))) {
                return true;
            }
        }
        return false;
    }

    /** The GitHub organisation of an absolute {@code https://github.com/<org>/...} url. */
    static Optional<String> githubOrganisation(String url) {
        if (url == null || url.isBlank()) {
            return Optional.empty();
        }
        URI uri;
        try {
            uri = URI.create(url.strip());
        } catch (IllegalArgumentException e) {
            return Optional.empty();
        }
        if (!"https".equalsIgnoreCase(uri.getScheme()) || uri.getHost() == null
                || !"github.com".equalsIgnoreCase(uri.getHost()) || uri.getPath() == null) {
            return Optional.empty();
        }
        for (String segment : uri.getPath().split("/")) {
            if (!segment.isEmpty()) {
                return ORG.matcher(segment).matches() ? Optional.of(segment) : Optional.empty();
            }
        }
        return Optional.empty();
    }

    /** The project's backup organisation: the wrapper's backup url's, else the first github.com one. */
    static Optional<String> organisation(JsonNode answer) {
        String wrapperId = text(answer.path("wrapper"), "repositoryId");
        List<JsonNode> repositories = ProjectsApi.entries(answer, "repository");
        for (JsonNode repository : repositories) {
            if (!wrapperId.isEmpty() && wrapperId.equals(text(repository, "id"))) {
                Optional<String> org = githubOrganisation(text(repository, "backupUrl"));
                if (org.isPresent()) {
                    return org;
                }
            }
        }
        for (JsonNode repository : repositories) {
            Optional<String> org = githubOrganisation(text(repository, "backupUrl"));
            if (org.isPresent()) {
                return org;
            }
        }
        return Optional.empty();
    }

    /** GitHub's fine-grained token form, prefilled for the organisation and the project. */
    static String url(String org, String slug) {
        Map<String, String> query = new LinkedHashMap<>();
        query.put("name", "qits-backup-" + org);
        query.put("description", "qits-egress backup git push and archive twin rename for project " + slug);
        query.put("target_name", org);
        query.put("contents", "write");
        query.put("administration", "write");
        query.put("expires_in", "365");
        return NEW_TOKEN + "?" + query.entrySet().stream()
                .map(e -> e.getKey() + "=" + URLEncoder.encode(e.getValue(), StandardCharsets.UTF_8))
                .collect(Collectors.joining("&"));
    }

    /** The qits-egress-goservice setting the project's backup token goes into. */
    static String settingsKey(String slug) {
        return "QITS_EGRESS_SECRET_PROJECT_" + slug.toUpperCase(Locale.ROOT).replace('-', '_') + "_" + SECRET;
    }

    /** The command that stores the token (it prompts for the value). */
    static String settingsCommand(String slug) {
        return "qits deployments settings set --application " + APPLICATION + " --environment " + ENVIRONMENT
                + " --key " + settingsKey(slug) + " --secret";
    }

    /**
     * What to print below the repository table when the token is missing or refused; empty when every
     * backup is fine or the project has no slug.
     */
    static List<String> hint(JsonNode answer, String slug) {
        List<String> lines = new ArrayList<>();
        if (slug == null || slug.isBlank() || !needed(answer)) {
            return lines;
        }
        lines.add("");
        lines.add("The project's GitHub backup token is missing or was rejected. Create a fine-grained token, "
                + "select All repositories, store it and redeploy " + APPLICATION + ":");
        organisation(answer).ifPresentOrElse(
                org -> lines.add("  " + url(org, slug)),
                () -> lines.add("  (no backup url names a GitHub organisation to prefill the token form for)"));
        lines.add("  " + settingsCommand(slug));
        return lines;
    }
}
