package eu.wohlben.qits.cli.access.projects;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.session.Credential;

import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * <b>What {@code qits projects agent-sessions} asks a project's desk daemon, and why</b> (qits-3038):
 * the doors qits-projects-daemon answers through qits-projects' container proxy, {@code
 * /projects/container/{projectId}/…}, through {@link ProjectsDaemonApi}, written to {@code
 * pacts/qits-platform-access-monorepo_qits-projects-daemon.json}. The daemon's golden masters record
 * the paths with that prefix, as the landing app's refinement room calls them, so the pact names the
 * daemon as the provider and holds the CLI to the landing app's operation (qits-2465's parity).
 * <p>
 * The daemon demands {@code Authorization: Bearer <apiToken>}, a state param: on the platform the
 * proxy swaps the caller's bearer for that token, so the row sends the state's token as its bearer,
 * as qits-projects-service's own pact with the daemon does.
 */
public final class ProjectsDaemonContract {

    static final String DROVE_ONE_SESSION = "a daemon that drove one agent session";

    private static final CliPact BASE = CliPact.of("qits-projects-daemon", "qits-projects-daemon");

    /** Everything the table and the JSON form's reader take of a session: the landing app's list. */
    static final List<String> SESSION_FIELDS = List.of("sessions[].sessionId", "sessions[].firstRecordedAt",
            "sessions[].forkedFromSessionId", "sessions[].messageCount", "sessions[].newestCommandId",
            "sessions[].sessionKey", "sessions[].subagents[].agentId", "sessions[].subagents[].messageCount",
            "sessions[].subagents[].agentType", "sessions[].subagents[].description",
            "sessions[].subagents[].firstTimestamp", "sessions[].children[]");

    private static final CliRow.Call SESSIONS = (url, recorded) -> {
        String token = recorded.params().get("apiToken");
        Credential credential = () -> {
            Reached.CREDENTIAL.bearer();
            return token;
        };
        JsonNode answer = new ProjectsDaemonApi(new PlatformClient(credential), url)
                .agentSessions(recorded.params().get("projectId"));
        JsonNode first = answer.path("sessions").path(0);
        assertThat(first.path("sessionId").asText()).isNotBlank();
        List<List<String>> rows = ProjectsCommand.AgentSessionsCommand.sessionRows(answer);
        assertThat(rows).isNotEmpty();
        assertThat(rows.getFirst()).startsWith("session", first.path("sessionId").asText());
    };

    static final List<CliRow> ROWS = List.of(
            CliRow.of("qits projects agent-sessions", DROVE_ONE_SESSION, "listAgentSessions",
                            "ProjectsDaemonApi#agentSessions", SESSIONS)
                    .header("Authorization", "Bearer {apiToken}")
                    .consumes(BASE.held(DROVE_ONE_SESSION, "listAgentSessions", SESSION_FIELDS))
                    // Sessions come and go with every run the desk makes.
                    .anyLength("sessions"));

    public static final CliPact CONTRACT = BASE.client(ProjectsDaemonApi.class).rows(ROWS);

    private ProjectsDaemonContract() {
    }
}
