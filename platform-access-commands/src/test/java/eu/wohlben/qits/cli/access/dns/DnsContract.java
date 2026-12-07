package eu.wohlben.qits.cli.access.dns;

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
 * <b>What {@code qits dns} asks qits-dns, and why</b> (qits-3268, epic qits-3256), through {@link
 * DnsApi}, written to {@code pacts/qits-platform-access-monorepo_qits-dns-service.json}.
 * <p>
 * The two reads in {@code a platform with public and private names}, and the override's set and
 * delete in {@code an application with a private host} (application qits-ci). A record's {@code
 * environment}, {@code application} and zone answer are null on the platform's own names and a
 * value on the others, and the shadow report's {@code expected} is there only on a known
 * difference: qits-pact-consumer cannot bind a field that is null or absent in some elements, so
 * the command reads them where they are and no row binds them.
 */
public final class DnsContract {

    static final String PLATFORM = "a platform with public and private names";
    static final String PRIVATE_HOST = "an application with a private host";

    private static final CliPact BASE = CliPact.of("qits-dns-service", "qits-dns");

    @FunctionalInterface
    interface Call {
        void run(DnsApi api, Map<String, String> params, Operation recorded) throws Exception;
    }

    private static CliRow.Call api(Call call) {
        return (url, recorded) -> call.run(new DnsApi(new PlatformClient(Reached.CREDENTIAL), url),
                recorded.params(), recorded);
    }

    private static final Call RECORDS = (api, params, recorded) -> {
        JsonNode records = api.records();
        assertThat(records).isNotEmpty().allSatisfy(r -> {
            assertThat(r.path("name").asText()).isNotBlank();
            assertThat(r.path("answers").path("tunnel").asText()).isNotBlank();
        });
        List<JsonNode> all = new ArrayList<>();
        records.forEach(all::add);
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DnsCommand.printRecords(new PrintStream(bytes, true, StandardCharsets.UTF_8), all);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).startsWith("NAME");
    };

    private static final Call SHADOW = (api, params, recorded) -> {
        JsonNode shadow = api.shadow();
        assertThat(shadow.path("zoneMode").asText()).isIn("shadow", "write");
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        DnsCommand.printShadow(new PrintStream(bytes, true, StandardCharsets.UTF_8), shadow);
        assertThat(bytes.toString(StandardCharsets.UTF_8)).contains("zone: ");
    };

    private static final Call SET = (api, params, recorded) -> {
        JsonNode sent = CliRow.exampleBody(recorded);
        api.setTarget(params.get("application"), null, sent.path("target").asText(), sent.path("reason").asText());
    };

    private static final Call CLEAR = (api, params, recorded) -> api.clearTarget(params.get("application"), null);

    private static final String CHANGE = "zone.%s[].%s";

    static final List<CliRow> ROWS = List.of(
            row("qits dns records", PLATFORM, "listRecords", "records", RECORDS)
                    .consumes(BASE.held(PLATFORM, "listRecords", List.of("[].name", "[].exposure", "[].target",
                            "[].source", "[].answers.tunnel", "[].answers.overlay")))
                    .request("GET /dns/api/records"),
            row("qits dns shadow", PLATFORM, "getShadow", "shadow", SHADOW)
                    .consumes(BASE.held(PLATFORM, "getShadow", List.of("zoneMode", "at",
                            CHANGE.formatted("create", "name"), CHANGE.formatted("create", "type"),
                            CHANGE.formatted("create", "values"), CHANGE.formatted("create", "exposure"),
                            CHANGE.formatted("set", "name"), CHANGE.formatted("set", "type"),
                            CHANGE.formatted("delete", "name"), CHANGE.formatted("delete", "type"),
                            "answers[].name", "answers[].view", "answers[].dns", "answers[].edge")))
                    .request("GET /dns/api/shadow"),
            row("qits dns targets set", PRIVATE_HOST, "setTarget", "setTarget", SET)
                    .request("PUT /dns/api/targets/{application}"),
            row("qits dns targets delete", PRIVATE_HOST, "clearTarget", "clearTarget", CLEAR)
                    .request("DELETE /dns/api/targets/{application}"));

    public static final CliPact CONTRACT = BASE.client(DnsApi.class).rows(ROWS);

    private static CliRow row(String command, String state, String operationId, String method, Call call) {
        return CliRow.of(command, state, operationId, "DnsApi#" + method, api(call));
    }

    private DnsContract() {
    }
}
