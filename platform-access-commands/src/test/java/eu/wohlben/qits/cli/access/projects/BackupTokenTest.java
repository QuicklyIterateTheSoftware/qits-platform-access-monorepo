package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;

import java.net.URI;
import java.net.URLDecoder;
import java.nio.charset.StandardCharsets;
import java.util.LinkedHashMap;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/** The prefilled GitHub token form and the egress setting of a project's backups (qits-3838). */
class BackupTokenTest {

    private static final ObjectMapper JSON = new ObjectMapper();

    private static JsonNode answer(String json) throws Exception {
        return JSON.readTree(json);
    }

    private static JsonNode one(String backupUrl, String lastBackup) throws Exception {
        return answer("{\"entries\":[{\"repository\":{\"id\":\"w\",\"backupUrl\":" + backupUrl
                + ",\"lastBackup\":" + lastBackup + "}}],\"wrapper\":{\"repositoryId\":\"w\"}}");
    }

    @Test
    void theUrlPrefillsTheFormAsSpecified() {
        assertThat(BackupToken.url("QuicklyIterateTheSoftware", "qits")).isEqualTo(
                "https://github.com/settings/personal-access-tokens/new?name=qits-backup-QuicklyIterateTheSoftware"
                        + "&description=qits-egress+backup+git+push+and+archive+twin+rename+for+project+qits"
                        + "&target_name=QuicklyIterateTheSoftware&contents=write&administration=write&expires_in=365");
    }

    @Test
    void eachFieldDecodesToWhatGithubReads() {
        Map<String, String> query = new LinkedHashMap<>();
        for (String pair : URI.create(BackupToken.url("acme", "my-project")).getRawQuery().split("&")) {
            String[] kv = pair.split("=", 2);
            query.put(kv[0], URLDecoder.decode(kv[1], StandardCharsets.UTF_8));
        }
        assertThat(query).containsEntry("name", "qits-backup-acme")
                .containsEntry("description", "qits-egress backup git push and archive twin rename for project my-project")
                .containsEntry("target_name", "acme").containsEntry("contents", "write")
                .containsEntry("administration", "write").containsEntry("expires_in", "365");
    }

    @Test
    void theSettingIsTheProjectNamespacedEgressSecret() {
        assertThat(BackupToken.settingsKey("my-project")).isEqualTo("QITS_EGRESS_SECRET_PROJECT_MY_PROJECT_GITHUB_BACKUP");
        assertThat(BackupToken.settingsCommand("qits")).isEqualTo("qits deployments settings set --application "
                + "qits-egress-goservice --environment dev --key QITS_EGRESS_SECRET_PROJECT_QITS_GITHUB_BACKUP --secret");
    }

    @Test
    void neededOnARejectedOrMissingTokenOnly() throws Exception {
        String url = "\"https://github.com/acme/w.git\"";
        assertThat(BackupToken.needed(one(url, "{\"outcome\":\"AUTH_REQUIRED\"}"))).isTrue();
        assertThat(BackupToken.needed(one(url,
                "{\"outcome\":\"FAILED\",\"detail\":\"fatal: The requested URL returned error: 502\"}"))).isTrue();
        assertThat(BackupToken.needed(one(url, "{\"outcome\":\"FAILED\",\"detail\":\"non-fast-forward\"}"))).isFalse();
        assertThat(BackupToken.needed(one(url, "{\"outcome\":\"SUCCEEDED\"}"))).isFalse();
        assertThat(BackupToken.needed(one(url, "{\"outcome\":\"UNREACHABLE\"}"))).isFalse();
        assertThat(BackupToken.needed(one(url, "null"))).isFalse();
        assertThat(BackupToken.needed(one("null", "{\"outcome\":\"AUTH_REQUIRED\"}"))).as("no backup remote").isFalse();
    }

    @Test
    void theOrganisationIsTheWrappersElseAnyGithubOne() throws Exception {
        assertThat(BackupToken.organisation(answer("""
                {"entries":[{"repository":{"id":"a","backupUrl":"https://github.com/other/a.git"}},
                            {"repository":{"id":"w","backupUrl":"https://github.com/acme/w.git"}}],
                 "wrapper":{"repositoryId":"w"}}"""))).contains("acme");
        assertThat(BackupToken.organisation(answer("""
                {"entries":[{"repository":{"id":"w","backupUrl":null}},
                            {"repository":{"id":"a","backupUrl":"https://github.com/other/a.git"}}],
                 "wrapper":{"repositoryId":"w"}}"""))).contains("other");
        assertThat(BackupToken.organisation(one("\"https://forge.test/x/w.git\"", "null"))).isEmpty();
        assertThat(BackupToken.githubOrganisation("../a.git")).isEmpty();
        assertThat(BackupToken.githubOrganisation("http://github.com/acme/a.git")).isEmpty();
    }

    @Test
    void theHintIsEmptyWhileEveryBackupIsFine() throws Exception {
        assertThat(BackupToken.hint(one("\"https://github.com/acme/w.git\"", "{\"outcome\":\"SUCCEEDED\"}"), "qits"))
                .isEmpty();
        assertThat(BackupToken.hint(one("\"https://forge.test/x/w.git\"", "{\"outcome\":\"AUTH_REQUIRED\"}"), "qits"))
                .contains("  (no backup url names a GitHub organisation to prefill the token form for)",
                        "  " + BackupToken.settingsCommand("qits"));
    }
}
