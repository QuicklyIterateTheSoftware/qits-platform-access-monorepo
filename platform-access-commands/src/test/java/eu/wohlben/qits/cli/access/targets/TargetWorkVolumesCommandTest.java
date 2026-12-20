package eu.wohlben.qits.cli.access.targets;

import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.cli.access.FakeIdp;
import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.FakeTime;
import eu.wohlben.qits.cli.access.TestCli;
import eu.wohlben.qits.cli.access.idp.TokenClient;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.session.Session;
import eu.wohlben.qits.cli.access.session.SessionFile;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.TuiCommands;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import java.time.Duration;
import java.time.Instant;
import java.util.HashMap;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/** {@code qits targets work-volumes list|purge} (qits-3212) as a person types them, against a fake edge. */
class TargetWorkVolumesCommandTest {

    private static final Instant T0 = Instant.parse("2026-12-07T10:00:00Z");
    private static final ObjectMapper JSON = new ObjectMapper();
    private static final String TARGET = "00000000-0000-4000-8000-000000000030";
    private static final String GONE = "00000000-0000-4000-8000-000000000099";
    private static final String KEY = "agent-00000000-0000-4000-8000-000000000003";

    @TempDir
    Path home;

    private FakeIdp idp;
    private FakePlatform platform;
    private FakeTime time;
    private final Map<String, String> env = new HashMap<>();

    record Result(int exit, String out, String err) {
    }

    @BeforeEach
    void start() throws Exception {
        idp = new FakeIdp();
        platform = new FakePlatform();
        time = new FakeTime(T0);
        env.put("XDG_CONFIG_HOME", home.toString());
        env.put("QITS_SYSTEM_URL", platform.url());
        new SessionFile(home.resolve("qits")).write(new Session(idp.url(), "qits-cli", FakeIdp.SECRET + "access-0",
                T0.plus(Duration.ofMinutes(10)), idp.issueRefreshToken(), T0.plus(Duration.ofDays(30))));
    }

    @AfterEach
    void stop() {
        platform.close();
        idp.close();
    }

    private Result run(String... args) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        CliContext context = new CliContext(Map.copyOf(env), InputStream.nullInputStream(),
                new PrintStream(out, true, StandardCharsets.UTF_8), new PrintStream(err, true, StandardCharsets.UTF_8),
                time, time, TokenClient::new, stop -> { });
        int exit = TestCli.execute(context, args);
        Result result = new Result(exit, out.toString(StandardCharsets.UTF_8), err.toString(StandardCharsets.UTF_8));
        assertThat(result.out() + result.err()).doesNotContain(FakeIdp.SECRET);
        return result;
    }

    private static String volume(String owner, String key, String target, String purgeRequestedAt) {
        return """
                {"ownerApp":"%s","workKey":"%s","targetId":"%s","volumeName":"qits-system-runner-work-%s",
                 "purgeRequestedAt":%s}
                """.formatted(owner, key, target, key,
                purgeRequestedAt == null ? "null" : "\"" + purgeRequestedAt + "\"");
    }

    @Test
    void theListNamesEachTargetItCanAndShowsTheIdOtherwise() throws Exception {
        platform.answer("GET", "/system/api/work-volumes", "[" + volume("qits-workspaces", KEY, TARGET, null) + ","
                + volume("qits-projects", "desk-17", GONE, "2026-12-07T09:30:00Z") + "]");
        platform.answer("GET", "/system/api/targets", "[{\"id\":\"" + TARGET + "\",\"name\":\"buildbox\"}]");

        Result table = run("targets", "work-volumes", "list");

        assertThat(table.exit()).as(table.err()).isZero();
        assertThat(table.out()).containsPattern("OWNER\\s+WORK KEY\\s+TARGET\\s+VOLUME\\s+PURGING SINCE")
                .containsPattern("qits-workspaces\\s+" + KEY + "\\s+buildbox\\s+qits-system-runner-work-" + KEY + "\\s+-")
                .containsPattern("qits-projects\\s+desk-17\\s+" + GONE);
        assertThat(platform.requests("GET", "/system/api/work-volumes").getFirst().query()).isNull();

        Result json = run("targets", "work-volumes", "list", "-o", "json");
        assertThat(JSON.readTree(json.out()).get(0).path("workKey").asText()).isEqualTo(KEY);
    }

    @Test
    void theListShowsIdsWhenTheTargetsCannotBeRead() {
        platform.answer("GET", "/system/api/work-volumes", "[" + volume("qits-workspaces", KEY, TARGET, null) + "]");
        platform.answer("GET", "/system/api/targets", 403, "{\"message\":\"no\"}");

        Result table = run("targets", "work-volumes", "list");

        assertThat(table.exit()).as(table.err()).isZero();
        assertThat(table.out()).contains(TARGET);
    }

    @Test
    void theFiltersGoOnTheQueryAndATargetNameIsResolved() {
        platform.answer("GET", "/system/api/targets", "[{\"id\":\"" + TARGET + "\",\"name\":\"buildbox\"}]");
        platform.answer("GET", "/system/api/work-volumes", "[]");

        Result result = run("targets", "work-volumes", "list", "--owner", "qits-workspaces", "--target", "buildbox");

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(result.out()).contains("No work volumes.");
        assertThat(platform.requests("GET", "/system/api/work-volumes").getFirst().query())
                .isEqualTo("ownerApp=qits-workspaces&targetId=" + TARGET);
    }

    @Test
    void aPurgeMarksTheVolumeAndSaysWhatHappensNext() throws Exception {
        String path = "/system/api/work-volumes/qits-workspaces/" + KEY;
        platform.answer("DELETE", path, 202, volume("qits-workspaces", KEY, TARGET, "2026-12-07T10:00:00Z"));

        Result result = run("targets", "work-volumes", "purge", "qits-workspaces", KEY);

        assertThat(result.exit()).as(result.err()).isZero();
        assertThat(platform.requests("DELETE", path)).hasSize(1);
        assertThat(result.out()).contains("Work volume qits-system-runner-work-" + KEY + " (qits-workspaces " + KEY
                + ") on target " + TARGET + " is marked for purge since ")
                .contains("Its runner removes it");

        Result json = run("targets", "work-volumes", "purge", "qits-workspaces", KEY, "-o", "json");
        assertThat(JSON.readTree(json.out()).path("purgeRequestedAt").asText()).isEqualTo("2026-12-07T10:00:00Z");
    }

    @Test
    void aVolumeInUseIsRefused() {
        platform.answer("DELETE", "/system/api/work-volumes/qits-workspaces/ws-17", 409,
                "{\"code\":\"WORK_VOLUME_IN_USE\",\"message\":\"WORK_VOLUME_IN_USE: lease 1 is RUNNING\"}");

        Result result = run("targets", "work-volumes", "purge", "qits-workspaces", "ws-17");

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("HTTP 409").contains("WORK_VOLUME_IN_USE");
        assertThat(result.out()).isEmpty();
    }

    @Test
    void theListIsAReadAndThePurgeAWrite() {
        assertThat(TuiCommands.effectOf(new TargetWorkVolumesCommand.ListCommand())).isEqualTo(Effect.READ);
        assertThat(TuiCommands.effectOf(new TargetWorkVolumesCommand.PurgeCommand())).isEqualTo(Effect.WRITE);
    }
}
