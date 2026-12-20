package eu.wohlben.qits.cli.access.maintenance;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.pact.consumer.GoldenMasters.Operation;

import java.io.ByteArrayOutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * <b>What the commands ask qits-maintenance, and why</b> (ticket qits-1149): {@code qits maintenance
 * bump}, {@code sbom}, {@code artifacts}, {@code qits userflows trace}, and {@code qits artifacts fetch
 * deployed-pacts}'s one read (qits-1765), through {@link MaintenanceApi}, written to
 * {@code pacts/qits-platform-access-monorepo_qits-maintenance-service.json}.
 * <p>
 * {@code qits maintenance sbom versions} and {@code sbom reread} (ticket qits-2490, {@link
 * SbomCommand}) are {@code listArtifactVersions} and {@code ingestArtifactSbom}: an artifact with
 * released versions, one with none, and a reread queued on a repository's manifests.
 * <p>
 * {@code qits userflows trace} (task qits-3317, epic qits-3178) is {@code listUserflowTraces}: a
 * consumer whose UI interactions reach two providers and an event, a cycle and a golden master that
 * could not be read among them, so the recording carries every marker the tree prints.
 * <p>
 * {@code qits maintenance artifacts} (qits-3659) is {@code listArtifacts}, in the states the landing
 * app's Components page reads it in: released artifacts, some behind, and none released.
 * <p>
 * {@code qits maintenance bumps} (qits-4019) is {@code getBumpStanding}, in the states the landing
 * app's bumps menu reads it in: a bump in flight beside one waiting on it, one owed, and none owed.
 * <p>
 * {@code qits maintenance adoption latest} and {@code adoption release} (qits-3741) are {@code
 * listLatestAdoption} and {@code getAdoptionByRelease}, in the states the landing app reads them in:
 * released libraries some of whose consumers adopted them, a release some consumers adopted, and one
 * nobody consumes.
 * <p>
 * {@code qits observe memory --limits} (qits-3831) is {@code getMemoryLimits}, in the state the landing
 * app's component Memory card reads it in: the decision of one repository's one application.
 */
public final class MaintenanceContract {

    static final String PENDING_BUMPS = "pending bumps";
    /** listDeployedPacts for {@code qits artifacts fetch deployed-pacts} (qits-1765). */
    static final String DEPLOYED_PACTS = "a provider whose deployed consumers publish pacts";
    /** listArtifactVersions with a state param (ecosystem, name): {@code qits maintenance sbom versions}. */
    static final String AN_ARTIFACT_WITH_VERSIONS = "an artifact released in several versions";
    /** listArtifactVersions with no param: the ecosystem and name are the recorded request's own literals. */
    static final String NO_RELEASED_ARTIFACTS = "no released artifacts";
    /** ingestArtifactSbom: {@code qits maintenance sbom reread}. */
    static final String MANIFESTS_PIN_ARTIFACTS = "manifests that pin artifacts";
    /** listUserflowTraces: {@code qits userflows trace} (qits-3317, epic qits-3178). */
    static final String A_UI_INTERACTION_TRACED = "a consumer whose ui interaction reaches two providers and an event";

    /** listArtifacts: {@code qits maintenance artifacts} (qits-3659), the landing Components page's state. */
    static final String RELEASED_SOME_BEHIND = "released artifacts, some behind";

    /** getBumpStanding: {@code qits maintenance bumps} (qits-4019), the landing bumps menu's states. */
    static final String BUMPS_HELD_AND_BLOCKED = "bumps held and blocked";
    static final String BUMPS_OWED = "bumps owed to a repository";
    static final String NOTHING_OWED = "nothing owed a bump";

    /** listLatestAdoption: {@code qits maintenance adoption latest --project} (qits-3741). */
    static final String RELEASED_LIBRARIES_SOME_ADOPTED = "released libraries, some adopted";
    /** getAdoptionByRelease: {@code qits maintenance adoption release} (qits-3741). */
    static final String A_RELEASE_SOME_CONSUMERS_ADOPTED = "a release some consumers adopted";
    static final String A_RELEASE_NOBODY_CONSUMES = "a release nobody consumes";

    /** getMemoryLimits: {@code qits observe memory --limits --repository} (qits-3831), the landing Memory card's state. */
    static final String ONE_REPOSITORY_MEMORY_LIMIT = "the memory-limit decision of one repository";

    private static final CliPact BASE = CliPact.of("qits-maintenance-service", "qits-maintenance");

    /** One bump as {@code MaintenanceCommand.printBump} prints it, each field only where the service sends it. */
    static final List<String> BUMP = List.of("id", "mode", "repository", "branch", "status", "message", "resultSha",
            "releaseRequestId", "ciRunId", "startedAt", "finishedAt");

    @FunctionalInterface
    interface Call {
        void run(MaintenanceApi api, Map<String, String> params, Operation recorded) throws Exception;
    }

    private static CliRow.Call api(Call call) {
        return (url, recorded) -> call.run(new MaintenanceApi(new PlatformClient(Reached.CREDENTIAL), url),
                recorded.params(), recorded);
    }

    private static final Call BUMP_READ = (api, params, recorded) -> {
        String id = recorded.examplePath().substring(recorded.examplePath().lastIndexOf('/') + 1);
        JsonNode bump = api.bump(id);
        assertThat(bump.path("id").asText()).isEqualTo(id);
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        MaintenanceCommand.printBump(new PrintStream(bytes, true, StandardCharsets.UTF_8), bump);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("status");
    };

    /** What {@code qits artifacts fetch deployed-pacts} reads of each pact: the coordinate, where it goes, the line. */
    static final List<String> DEPLOYED = List.of("pacts[].consumerRepository", "pacts[].groupId",
            "pacts[].artifactId", "pacts[].pactVersion", "pacts[].deployedVersions");

    private static final Call DEPLOYED_PACTS_READ = (api, params, recorded) -> {
        JsonNode answer = api.deployedPacts(params.get("provider"));
        assertThat(answer.path("pacts")).isNotEmpty().allSatisfy(p -> {
            assertThat(p.path("consumerRepository").asText()).isNotBlank();
            assertThat(p.path("groupId").asText()).isNotBlank();
            assertThat(p.path("artifactId").asText()).isNotBlank();
            assertThat(p.path("pactVersion").asText()).isNotBlank();
            assertThat(p.path("deployedVersions").isArray()).isTrue();
        });
    };

    /** The versions table {@code SbomCommand.printVersions} prints: version, status, repository, released, error. */
    static final List<String> VERSIONS = List.of("[].version", "[].sbomStatus", "[].repository", "[].occurredAt",
            "[].sbomError");

    /** {@code qits maintenance sbom versions}, with a state naming the ecosystem and name as params. */
    private static final Call ARTIFACT_VERSIONS = (api, params, recorded) -> {
        JsonNode answer = api.listArtifactVersions(params.get("ecosystem"), params.get("name"));
        List<JsonNode> versions = new ArrayList<>();
        answer.forEach(versions::add);
        assertThat(versions).isNotEmpty().allSatisfy(v -> {
            assertThat(v.path("version").asText()).isNotBlank();
            assertThat(v.path("sbomStatus").asText()).isNotBlank();
        });
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        SbomCommand.printVersions(new PrintStream(bytes, true, StandardCharsets.UTF_8), versions);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("STATUS");
    };

    /**
     * {@code no released artifacts}: an empty array, for an artifact the platform has never seen
     * released. The state names no param, so the ecosystem and name are the recorded request's own
     * literals, read off its query rather than a state param.
     */
    private static final Call NO_VERSIONS = (api, params, recorded) -> {
        JsonNode answer = api.listArtifactVersions(recorded.query().get("ecosystem").getFirst(),
                recorded.query().get("name").getFirst());
        assertThat(answer.isArray()).isTrue();
        assertThat(answer).isEmpty();
    };

    /**
     * {@code qits maintenance sbom reread}: the ecosystem, name and version are the recorded
     * request's own literals (the state names a repository, not these), so the call reads them off
     * the recorded body rather than a state param.
     */
    private static final Call REREAD_SBOM = (api, params, recorded) -> {
        JsonNode body = CliRow.exampleBody(recorded);
        assertThat(api.ingestArtifactSbom(body.path("ecosystem").asText(), body.path("name").asText(),
                body.path("version").asText()).path("id").asText()).isNotBlank();
    };

    /**
     * What {@code UserflowsCommand.printTraces} reads of a trace, two levels deep: the interaction and
     * its routes, each call's line and markers, what it publishes and the calls reacting to that, and
     * the calls it makes. Deeper levels are the same shape and read the same way.
     */
    static final List<String> TRACES = List.of("traces[].interaction", "traces[].routes",
            "traces[].calls[].method", "traces[].calls[].provider", "traces[].calls[].operationId",
            "traces[].calls[].eventsRecorded", "traces[].calls[].cycle",
            "traces[].calls[].publishes[].event", "traces[].calls[].publishes[].cycle",
            "traces[].calls[].publishes[].reactions[].consumer", "traces[].calls[].publishes[].reactions[].method",
            "traces[].calls[].publishes[].reactions[].provider",
            "traces[].calls[].publishes[].reactions[].operationId",
            "traces[].calls[].calls[].method", "traces[].calls[].calls[].provider",
            "traces[].calls[].calls[].operationId", "traces[].calls[].calls[].eventsRecorded",
            "traces[].calls[].calls[].cycle", "traces[].calls[].calls[].unresolved", "unresolved");

    /** {@code qits userflows trace --consumer <repository>}: the door's answer, printed as the tree. */
    private static final Call USERFLOW_TRACES = (api, params, recorded) -> {
        JsonNode answer = api.userflowTraces(params.get("consumer"), null);
        assertThat(answer.path("traces")).isNotEmpty();
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        eu.wohlben.qits.cli.access.userflows.UserflowsCommand.printTraces(
                new PrintStream(bytes, true, StandardCharsets.UTF_8), answer, params.get("consumer"), null);
        // The mock answers the pact's example, one element per array: the tree's lines, not every marker.
        assertThat(bytes.toString(StandardCharsets.UTF_8))
                .contains(answer.path("traces").get(0).path("interaction").asText())
                .contains("publishes ").contains("calls ").contains("unresolved: ");
    };

    /**
     * What {@code qits maintenance artifacts} prints of each artifact. {@code latest} is printed but
     * not bound: it is null in most recorded elements and a version in one.
     */
    static final List<String> ARTIFACT = List.of("[].name", "[].ecosystem", "[].repository", "[].version",
            "[].occurredAt", "[].sbomStatus", "[].dependentCount", "[].behindCount");

    /** {@code qits maintenance artifacts}: every recorded artifact, printed as the table prints it. */
    private static final Call ARTIFACTS = (api, params, recorded) -> {
        JsonNode answer = api.listArtifacts();
        assertThat(answer.isArray()).isTrue();
        assertThat(answer).isNotEmpty().allSatisfy(a -> {
            assertThat(a.path("name").asText()).isNotBlank();
            assertThat(a.path("repository").asText()).isNotBlank();
        });
        var rows = ArtifactsCommand.rows(answer, null);
        assertThat(rows).hasSize(answer.size());
        assertThat(ArtifactsCommand.rows(answer, answer.get(0).path("repository").asText())).isNotEmpty();
    };

    /** {@code qits maintenance artifacts} where nothing is released: an empty list. */
    private static final Call NO_ARTIFACTS = (api, params, recorded) -> {
        JsonNode answer = api.listArtifacts();
        assertThat(answer.isArray()).isTrue();
        assertThat(answer).isEmpty();
    };

    /** What {@code BumpsCommand.print} reads of the standing. */
    static final List<String> STANDING = List.of("summary", "owed", "held", "standing[].repository",
            "standing[].reason", "standing[].blockedBy", "standing[].changes[].name",
            "standing[].changes[].from", "standing[].changes[].to");

    /** {@code qits maintenance bumps}: the standing printed as the table prints it, one row per owed repository. */
    private static final Call STANDING_READ = (api, params, recorded) -> {
        JsonNode answer = api.bumpStanding();
        assertThat(answer.path("standing")).isNotEmpty();
        assertThat(BumpsCommand.rows(answer)).hasSize(answer.path("standing").size());
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        BumpsCommand.print(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("REPOSITORY").contains(" owed, ");
    };

    /** {@code qits maintenance bumps} where nothing is owed. */
    private static final Call NOTHING_OWED_READ = (api, params, recorded) -> {
        JsonNode answer = api.bumpStanding();
        assertThat(answer.path("standing").isArray()).isTrue();
        assertThat(answer.path("standing")).isEmpty();
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        BumpsCommand.print(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("No version bump is owed.");
    };

    /** What {@code AdoptionCommand.LatestCommand} prints of each library. */
    static final List<String> LATEST = List.of("repositories[].repository", "repositories[].version",
            "repositories[].adopted", "repositories[].adopters");

    /** {@code qits maintenance adoption latest --project <project>}: the table, one row per library. */
    private static final Call LATEST_READ = (api, params, recorded) -> {
        JsonNode answer = api.latestAdoption(params.get("projectId"));
        assertThat(answer.path("repositories")).isNotEmpty();
        assertThat(AdoptionCommand.LatestCommand.rows(answer)).hasSize(answer.path("repositories").size());
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        AdoptionCommand.LatestCommand.print(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer, null);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("ADOPTERS")
                .contains(answer.path("repositories").get(0).path("repository").asText());
    };

    /**
     * What {@code AdoptionCommand.ReleaseCommand} prints of a journey. {@code adoptedVersion} and
     * {@code adoptedAt} are null for a repository that has not adopted it yet, so they take null too.
     */
    static final List<String> JOURNEY = List.of("repository", "version", "packages[].ecosystem", "packages[].name",
            "adopters[].repository", "adopters[].state", "adopters[].depth", "adopters[].adoptedVersion",
            "adopters[].adoptedAt", "adopters[].archetype", "adopters[].via");

    /** {@code qits maintenance adoption release <repository> <version>}: the header and one row per adopter. */
    private static final Call JOURNEY_READ = (api, params, recorded) -> {
        JsonNode answer = api.adoptionByRelease(params.get("repoName"), params.get("version"));
        assertThat(answer.path("adopters")).isNotEmpty();
        assertThat(AdoptionCommand.ReleaseCommand.rows(answer)).hasSize(answer.path("adopters").size());
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        AdoptionCommand.ReleaseCommand.print(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains(params.get("repoName"))
                .contains(" downstream repositories adopted it").contains("STATE");
    };

    /** {@code qits maintenance adoption release} of a release no repository consumes. */
    private static final Call NOBODY_CONSUMES_READ = (api, params, recorded) -> {
        JsonNode answer = api.adoptionByRelease(params.get("repoName"), params.get("version"));
        assertThat(answer.path("adopters").isArray()).isTrue();
        assertThat(answer.path("adopters")).isEmpty();
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        AdoptionCommand.ReleaseCommand.print(new PrintStream(bytes, true, StandardCharsets.UTF_8), answer);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("No repository consumes it.");
    };

    /**
     * What {@code ObserveMemoryLimits.print} reads of the decisions. {@code heldBecause}, {@code problem}
     * and {@code floor} are printed when set but not bound: they are null in every recording, as is
     * every element of {@code unclaimed}, which is recorded empty here.
     */
    static final List<String> MEMORY_LIMITS = List.of("evaluatedAt", "window.from", "window.until",
            "decisions[].application", "decisions[].repository", "decisions[].file", "decisions[].current",
            "decisions[].currentBytes", "decisions[].proposed", "decisions[].reason", "decisions[].explanation",
            "decisions[].workingSetPeakBytes", "decisions[].headroomBytes", "decisions[].oomKills",
            "budget.declaredBytes", "budget.afterRaisesBytes", "budget.budgetBytes", "budget.percent",
            "budget.nodeBytes", "budget.maxLimitBytes");

    /** {@code qits observe memory --limits --repository <repository>}: one row per application, then why. */
    private static final Call MEMORY_LIMITS_READ = (api, params, recorded) -> {
        JsonNode answer = api.memoryLimits(params.get("repository"));
        assertThat(answer.path("decisions")).isNotEmpty();
        assertThat(eu.wohlben.qits.cli.access.observe.ObserveMemoryLimits.rows(answer))
                .hasSize(answer.path("decisions").size());
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        eu.wohlben.qits.cli.access.observe.ObserveMemoryLimits.print(
                new PrintStream(bytes, true, StandardCharsets.UTF_8), answer);
        JsonNode first = answer.path("decisions").get(0);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("DECISION").contains("HEADROOM")
                .contains(first.path("application").asText()).contains(first.path("explanation").asText())
                .contains("Budget: declared limits ");
    };

    static final List<CliRow> ROWS = List.of(
            row("qits maintenance adoption latest", RELEASED_LIBRARIES_SOME_ADOPTED, "listLatestAdoption",
                    "latestAdoption", LATEST_READ)
                    .consumes(BASE.held(RELEASED_LIBRARIES_SOME_ADOPTED, "listLatestAdoption", LATEST))
                    .anyLength("repositories")
                    .request("GET /maintenance/api/adoption/latest"),
            row("qits maintenance adoption release", A_RELEASE_SOME_CONSUMERS_ADOPTED, "getAdoptionByRelease",
                    "adoptionByRelease", JOURNEY_READ)
                    .consumes(BASE.held(A_RELEASE_SOME_CONSUMERS_ADOPTED, "getAdoptionByRelease", JOURNEY))
                    .orNull("adopters[].adoptedVersion", "adopters[].adoptedAt")
                    .anyLength("packages", "adopters", "adopters[].via")
                    .request("GET /maintenance/api/adoption/by-release"),
            row("qits maintenance adoption release", A_RELEASE_NOBODY_CONSUMES, "getAdoptionByRelease",
                    "adoptionByRelease", NOBODY_CONSUMES_READ)
                    .consumes(BASE.held(A_RELEASE_NOBODY_CONSUMES, "getAdoptionByRelease",
                            List.of("repository", "version", "packages[].ecosystem", "packages[].name", "adopters")))
                    .anyLength("packages")
                    .request("GET /maintenance/api/adoption/by-release"),
            row("qits maintenance bumps", BUMPS_HELD_AND_BLOCKED, "getBumpStanding", "bumpStanding", STANDING_READ)
                    .consumes(BASE.held(BUMPS_HELD_AND_BLOCKED, "getBumpStanding", STANDING))
                    .anyLength("standing", "standing[].blockedBy", "standing[].changes")
                    .request("GET /maintenance/api/bumps/standing"),
            row("qits maintenance bumps", BUMPS_OWED, "getBumpStanding", "bumpStanding", STANDING_READ)
                    .consumes(BASE.held(BUMPS_OWED, "getBumpStanding", STANDING))
                    // It waits on nothing: blockedBy is recorded empty, so its length is bound as is.
                    .anyLength("standing", "standing[].changes")
                    .request("GET /maintenance/api/bumps/standing"),
            row("qits maintenance bumps", NOTHING_OWED, "getBumpStanding", "bumpStanding", NOTHING_OWED_READ)
                    .consumes("summary", "owed", "held", "standing")
                    .request("GET /maintenance/api/bumps/standing"),
            row("qits observe memory --limits", ONE_REPOSITORY_MEMORY_LIMIT, "getMemoryLimits", "memoryLimits",
                    MEMORY_LIMITS_READ)
                    .consumes(BASE.held(ONE_REPOSITORY_MEMORY_LIMIT, "getMemoryLimits", MEMORY_LIMITS))
                    // An application with no limit or no history answers these null; the command prints that.
                    .orNull("decisions[].current", "decisions[].currentBytes", "decisions[].proposed",
                            "decisions[].workingSetPeakBytes", "decisions[].headroomBytes")
                    .anyLength("decisions")
                    .request("GET /maintenance/api/memory-limits"),
            row("qits maintenance bump", PENDING_BUMPS, "getBump", "bump", BUMP_READ)
                    .consumes(BASE.held(PENDING_BUMPS, "getBump", BUMP)),
            CliRow.of("qits artifacts fetch deployed-pacts", DEPLOYED_PACTS, "listDeployedPacts",
                            "MaintenanceApi#deployedPacts", api(DEPLOYED_PACTS_READ)).consumes(DEPLOYED)
                    .request("GET /maintenance/api/deployed-pacts"),
            row("qits maintenance sbom versions", AN_ARTIFACT_WITH_VERSIONS, "listArtifactVersions",
                    "listArtifactVersions", ARTIFACT_VERSIONS).consumes(VERSIONS)
                    .request("GET /maintenance/api/artifacts/versions"),
            row("qits maintenance sbom versions", NO_RELEASED_ARTIFACTS, "listArtifactVersions",
                    "listArtifactVersions", NO_VERSIONS).consumes("$")
                    .request("GET /maintenance/api/artifacts/versions"),
            row("qits maintenance sbom reread", MANIFESTS_PIN_ARTIFACTS, "ingestArtifactSbom", "ingestArtifactSbom",
                    REREAD_SBOM).consumes("id")
                    .request("POST /maintenance/api/artifacts/ingest"),
            row("qits maintenance artifacts", RELEASED_SOME_BEHIND, "listArtifacts", "listArtifacts", ARTIFACTS)
                    .consumes(BASE.held(RELEASED_SOME_BEHIND, "listArtifacts", ARTIFACT)).anyLength("$")
                    .request("GET /maintenance/api/artifacts"),
            row("qits maintenance artifacts", NO_RELEASED_ARTIFACTS, "listArtifacts", "listArtifacts", NO_ARTIFACTS)
                    .consumes("$")
                    .request("GET /maintenance/api/artifacts"),
            row("qits userflows trace", A_UI_INTERACTION_TRACED, "listUserflowTraces", "userflowTraces",
                    USERFLOW_TRACES).consumes(TRACES)
                    .anyLength("traces", "traces[].routes", "traces[].calls", "traces[].calls[].publishes",
                            "traces[].calls[].publishes[].reactions", "traces[].calls[].calls", "unresolved")
                    .request("GET /maintenance/api/userflows/traces"));

    public static final CliPact CONTRACT = BASE.client(MaintenanceApi.class).rows(ROWS);

    private static CliRow row(String command, String state, String operationId, String method, Call call) {
        return CliRow.of(command, state, operationId, "MaintenanceApi#" + method, api(call));
    }

    private MaintenanceContract() {
    }
}
