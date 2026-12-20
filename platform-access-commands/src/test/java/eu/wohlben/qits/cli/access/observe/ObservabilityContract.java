package eu.wohlben.qits.cli.access.observe;

import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.InPlatformCli;

import java.util.ArrayList;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * <b>What {@code qits observe} asks qits-observability over REST, and why</b> (ticket qits-1149):
 * the records search of {@code observe query} and the buffer reads of {@code observe sources|errors|
 * slow-spans|metrics}, each row the real command against a pact mock server, written to {@code
 * pacts/qits-platform-access-monorepo_qits-observability-goservice.json}. The live stream is a WebSocket
 * ({@code ObserveStream}) and no part of this pact.
 * <p>
 * {@code observe slow-spans} always sends its {@code --threshold-ms} (500 by default), which
 * qits-observability records with the one service's telemetry ({@code thresholdMs=500}).
 * <p>
 * {@code observe rules list|show} and {@code observe metrics --history} (qits-3215) read the metric rules and a
 * metric's series, recorded since qits-observability-service 2026.1210.170745.
 * <p>
 * {@code observe memory} (qits-3830) reads the daily memory table, recorded since
 * qits-observability-goservice 2026.1219.210944, and its peak anon memory ({@code workingSetPeakBytes},
 * qits-4289, recorded since 2026.1220.160711), which a service whose days predate it answers null.
 * <p>
 * {@code observe issues list|show|dismiss} (epic qits-2538) read and dismiss the stored error
 * issues in {@link #STORED_ISSUES}, pending until the pin reaches qits-observability-service
 * 2026.1126.34016. Each sends only the options given, as the recordings carry no query. {@code
 * show}'s second call, the tickets made from the issue, is a row of the qits-projects contract:
 * here it goes to an address nobody answers, and the command says the tickets could not be read.
 * The hourly counts and the issue list grow and shrink, so their length is left open; the nulls a
 * recording holds (a dismissal not made, a regression not seen) are bound nowhere.
 */
public final class ObservabilityContract {

    static final String ONE_SERVICE = "telemetry from one platform service";
    static final String EVERY_KIND = "telemetry records of every kind";
    static final String STORED_ISSUES = "stored error issues";
    static final String METRIC_HISTORY = "metric history from one platform service";
    static final String METRIC_RULES = "metric rules of a deployed repository";
    static final String DAILY_MEMORY = "daily memory of two platform services";
    /** Where {@code observe issues show} looks for the tickets in a row: a closed port, so the read fails at once. */
    static final String NO_PROJECTS = "http://127.0.0.1:9";

    private static final CliPact BASE = CliPact.of("qits-observability-goservice", "qits-observability");

    private static CliRow.Call command(String... args) {
        return (url, recorded) -> {
            List<String> argv = new ArrayList<>();
            for (String arg : args) {
                argv.add(recorded.example(arg));
            }
            InPlatformCli.Result result = InPlatformCli.run(Map.of("QITS_OBSERVABILITY_URL", url,
                            "QITS_PROJECTS_URL", NO_PROJECTS),
                    argv.toArray(String[]::new));
            assertThat(result.exit()).as(result.err()).isZero();
            assertThat(result.out()).isNotBlank();
        };
    }

    static final List<CliRow> ROWS = List.of(
            CliRow.of("qits observe query", EVERY_KIND, "searchTelemetryRecords", "ObserveQueryCommand#execute",
                            command("observe", "query", "--filter", "*", "--since", "{since}", "--until", "{until}",
                                    "--limit", "100", "--source", "{source}"))
                    .consumes(BASE.held(EVERY_KIND, "searchTelemetryRecords", List.of("records[].kind",
                            "records[].receivedAtMillis", "records[].source", "records[].record", "truncated",
                            "bufferedSince"))),
            read("qits observe sources", ONE_SERVICE, "listTelemetrySources", command("observe", "sources"))
                    .consumes("sources[].key", "sources[].kind", "sources[].label", "sources[].spans",
                            "sources[].logs", "sources[].metricSeries", "sources[].newestReceivedAt"),
            read("qits observe errors", ONE_SERVICE, "listTelemetryErrors",
                    command("observe", "errors", "--source", "{source}"))
                    .consumes(BASE.held(ONE_SERVICE, "listTelemetryErrors", List.of("groups[].traceId",
                            "groups[].serviceName", "groups[].errorSpans[].name", "groups[].errorSpans[].statusMessage",
                            "groups[].errorLogs[].body", "truncated", "total"))),
            read("qits observe slow-spans", ONE_SERVICE, "listSlowSpans",
                    command("observe", "slow-spans", "--source", "{source}"))
                    .consumes(BASE.held(ONE_SERVICE, "listSlowSpans", List.of("spans[].durationMs",
                            "spans[].serviceName", "spans[].name", "spans[].status", "spans[].traceId", "truncated",
                            "total"))),
            read("qits observe metrics", ONE_SERVICE, "listTelemetryMetrics",
                    command("observe", "metrics", "--source", "{source}"))
                    .consumes(BASE.held(ONE_SERVICE, "listTelemetryMetrics", List.of("metrics[].name",
                            "metrics[].type", "metrics[].temporality", "metrics[].value", "metrics[].unit",
                            "metrics[].serviceName", "metrics[].attributes"))),
            CliRow.of("qits observe metrics --history", METRIC_HISTORY, "listTelemetryMetricSeries",
                            "ObserveTelemetryCommands$TelemetryRead#get",
                            command("observe", "metrics", "--source", "{source}", "--history", "--name", "{name}"))
                    .consumes(BASE.held(METRIC_HISTORY, "listTelemetryMetricSeries", List.of("series[].name",
                            "series[].type", "series[].temporality", "series[].unit", "series[].serviceName",
                            "series[].attributes", "series[].points[].epochNanos", "series[].points[].value")))
                    .anyLength("series", "series[].points"),
            CliRow.of("qits observe rules list", METRIC_RULES, "listMetricRules",
                            "ObserveTelemetryCommands$TelemetryRead#rules", command("observe", "rules", "list"))
                    .consumes(BASE.held(METRIC_RULES, "listMetricRules", List.of("rules[].repositoryId",
                            "rules[].repoName", "rules[].ruleId", "rules[].description", "rules[].state",
                            "rules[].since", "rules[].value", "rules[].warn", "rules[].crit", "rules[].warmingUp",
                            "rules[].note", "rules[].error")))
                    .anyLength("rules"),
            CliRow.of("qits observe rules show", METRIC_RULES, "getMetricRule",
                            "ObserveTelemetryCommands$TelemetryRead#rules",
                            command("observe", "rules", "show", "{repositoryId}", "{ruleId}"))
                    .consumes(BASE.held(METRIC_RULES, "getMetricRule", List.of("rule.repositoryId", "rule.repoName",
                            "rule.ruleId", "rule.description", "rule.state", "rule.since", "rule.value",
                            "rule.warn", "rule.crit", "rule.metric", "rule.aggregation", "rule.window",
                            "rule.direction", "rule.where", "rule.warmingUp", "transitions[].at",
                            "transitions[].from", "transitions[].to", "transitions[].value", "points[].at",
                            "points[].value", "points[].state")))
                    .anyLength("transitions", "points"),
            CliRow.of("qits observe memory", DAILY_MEMORY, "getMemoryReport",
                            "ObserveTelemetryCommands$TelemetryRead#memory",
                            command("observe", "memory", "--days", "{days}"))
                    .consumes(BASE.held(DAILY_MEMORY, "getMemoryReport", List.of("from", "until",
                            "services[].service", "services[].limitBytes", "services[].peakBytes",
                            "services[].workingSetPeakBytes", "services[].peakDay", "services[].oomKills", "services[].limitHits",
                            "services[].versions")))
                    .anyLength("services", "services[].versions", "services[].daily")
                    .orNull("services[].limitBytes", "services[].workingSetPeakBytes"),
            issues("qits observe issues list", "listErrorIssues", "issues", command("observe", "issues", "list"))
                    .consumes(BASE.held(STORED_ISSUES, "listErrorIssues", List.of("issues[].fingerprint",
                            "issues[].state", "issues[].serviceName", "issues[].occurrences", "issues[].lastSeen",
                            "issues[].message", "truncated", "total")))
                    .anyLength("issues")
                    .request("GET /observability/api/error-issues"),
            issues("qits observe issues show", "getErrorIssue", "issues",
                    command("observe", "issues", "show", "{fingerprint}"))
                    .consumes(BASE.held(STORED_ISSUES, "getErrorIssue", List.of("state", "serviceName",
                            "exceptionType", "location", "message", "sampleMessage", "sampleTraceId", "firstSeen",
                            "lastSeen", "firstVersion", "lastVersion", "occurrences", "regressions",
                            "sampleStacktrace", "hourly[].hour", "hourly[].count")))
                    .anyLength("hourly")
                    .request("GET /observability/api/error-issues/{fingerprint}"),
            issues("qits observe issues dismiss", "dismissErrorIssue", "dismiss",
                    command("observe", "issues", "dismiss", "{fingerprint}"))
                    .request("POST /observability/api/error-issues/{fingerprint}/dismiss"));

    public static final CliPact CONTRACT = BASE
            .client(ObserveQueryCommand.class, "execute")
            .client(ObserveTelemetryCommands.TelemetryRead.class, "get", "issues", "rules", "memory", "dismiss")
            .rows(ROWS);

    private static CliRow read(String command, String state, String operationId, CliRow.Call call) {
        return CliRow.of(command, state, operationId, "ObserveTelemetryCommands$TelemetryRead#get", call);
    }

    private static CliRow issues(String command, String operationId, String method, CliRow.Call call) {
        return CliRow.of(command, STORED_ISSUES, operationId, "ObserveTelemetryCommands$TelemetryRead#" + method,
                call);
    }

    private ObservabilityContract() {
    }
}
