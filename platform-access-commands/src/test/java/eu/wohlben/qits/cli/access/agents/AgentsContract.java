package eu.wohlben.qits.cli.access.agents;

import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.InPlatformCli;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.projects.ProjectsApi;
import eu.wohlben.qits.cli.access.projects.WorkCommand;
import eu.wohlben.qits.cli.session.Credential;
import com.fasterxml.jackson.databind.JsonNode;

import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * <b>What the commands ask qits-agents-service, and why</b> (epic qits-2520), through {@link
 * AgentsApi}, written to {@code pacts/qits-platform-access-monorepo_qits-agents-service.json}.
 * <p>
 * One door: {@code qits work list --assigned-to-me} (and {@code --unassigned} without a project) asks
 * {@code GET /agents/api/me} who the caller is, for the name it lists the items of and the project it
 * lists them in. The provider records it with the agent's own bearer ({@code authorization}), which
 * the row sends as its {@code Authorization} header.
 * <p>
 * {@code qits agents migrate} (qits-3212) asks for a move ({@code requestAgentMigration}, in {@link
 * #TO_MIGRATE}, with {@code --target} by id and {@code --force}, the body the provider records) and
 * reads the newest one with {@code --status} ({@code getAgentMigration}, in {@link
 * #REQUESTED_MIGRATION}). Each row runs the command itself against the mock ({@link InPlatformCli},
 * {@code QITS_AGENTS_URL} at it) and binds what the table form prints, but {@code findings}, an
 * empty list in both recordings. Both states wait as pending until {@code
 * qits.agents-golden-masters.version} reaches the qits-agents-service release that records them.
 */
public final class AgentsContract {

    static final String CALLING_AS_ITSELF = "a running agent calling as itself";
    /** qits-3212: an agent an operator may move, and one whose move was asked for. Pending at the pin. */
    static final String TO_MIGRATE = "a running agent to migrate";
    static final String REQUESTED_MIGRATION = "a running agent with a requested migration";

    private static final CliPact BASE = CliPact.of("qits-agents-service", "qits-agents");

    /** What {@code MigrateCommand.print} reads of a move; {@code findings} is empty in every recording. */
    static final List<String> MIGRATION = List.of("id", "state", "pinTargetId", "avoidTargetId", "fromTargetId",
            "force", "detail", "bundleSessionId", "hasBundle", "requestedBy", "requestedAt", "updatedAt");

    /** {@code qits agents <args>} against the mock, the recorded params put in for {@code {name}}. */
    private static CliRow.Call migrate(String[] args, String... expected) {
        return (url, recorded) -> {
            Map<String, String> params = recorded.params();
            String[] all = new String[args.length + 1];
            all[0] = "agents";
            for (int i = 0; i < args.length; i++) {
                all[i + 1] = expand(args[i], params);
            }
            InPlatformCli.Result result = InPlatformCli.run(Map.of("QITS_AGENTS_URL", url), all);
            assertThat(result.exit()).as(result.err()).isZero();
            for (String each : expected) {
                assertThat(result.out()).contains(expand(each, params));
            }
        };
    }

    private static String expand(String text, Map<String, String> params) {
        String out = text;
        for (var param : params.entrySet()) {
            out = out.replace("{" + param.getKey() + "}", param.getValue());
        }
        return out;
    }

    /** {@code /me} as the command reads it: the name it lists by, the project it lists in. */
    private static final CliRow.Call ME = (url, recorded) -> {
        String bearer = recorded.params().get("authorization").substring("Bearer ".length());
        Credential credential = () -> {
            Reached.CREDENTIAL.bearer();
            return bearer;
        };
        JsonNode me = new AgentsApi(new PlatformClient(credential), url).me();
        assertThat(ProjectsApi.text(me, "name")).isEqualTo(recorded.params().get("name"));
        assertThat(WorkCommand.ListCommand.ownProject(me)).isNotBlank();
    };

    static final List<CliRow> ROWS = List.of(
            CliRow.of("qits work list", CALLING_AS_ITSELF, "getMe", "AgentsApi#me", ME)
                    .consumes("name", "projectId", "project")
                    .header("Authorization", "{authorization}"),
            CliRow.of("qits agents migrate", TO_MIGRATE, "requestAgentMigration", "AgentsApi#requestMigration",
                            migrate(new String[] {"migrate", "--project", "{project}", "--name", "{name}", "--target",
                                    "{targetId}", "--force"}, "Asked to move agent {name} of project {project}",
                                    "REQUESTED", "{targetId}", "forced"))
                    .consumes(BASE.held(TO_MIGRATE, "requestAgentMigration", MIGRATION))
                    .request("POST /agents/api/projects/{project}/agents/{name}/migration"),
            CliRow.of("qits agents migrate", REQUESTED_MIGRATION, "getAgentMigration", "AgentsApi#migration",
                            migrate(new String[] {"migrate", "--project", "{project}", "--name", "{name}",
                                    "--status"}, "REQUESTED", "an-operator"))
                    .consumes(BASE.held(REQUESTED_MIGRATION, "getAgentMigration", MIGRATION))
                    .request("GET /agents/api/projects/{project}/agents/{name}/migration"));

    public static final CliPact CONTRACT = BASE.client(AgentsApi.class).rows(ROWS);

    private AgentsContract() {
    }
}
