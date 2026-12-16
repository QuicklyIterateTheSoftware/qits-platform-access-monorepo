package eu.wohlben.qits.cli.access.targets;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;

import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;

/** {@code qits targets usage} (qits-3963): how each node's figures read in the table. */
class TargetUsageCommandTest {

    private static final ObjectMapper JSON = new ObjectMapper();

    private static JsonNode json(String text) throws Exception {
        return JSON.readTree(text);
    }

    @Test
    void aNodeWithEveryFigureReadsInOneRow() throws Exception {
        JsonNode targets = json("""
                [{"name": "lab", "connected": true, "connectionState": "CONNECTED",
                  "cpu": {"busyPercent": 42.5, "cores": 16},
                  "memory": {"usedBytes": 12884901888, "totalBytes": 34359738368},
                  "storage": {"usedBytes": 214748364800, "totalBytes": 549755813888},
                  "releaseMemory": {"total": 8000, "used": 4000, "free": 4000},
                  "leases": {"running": 1, "queued": 2}, "sampledAt": null}]""");
        List<List<String>> rows = TargetUsageCommand.rows(targets);
        assertThat(rows).hasSize(1);
        assertThat(rows.getFirst()).containsExactly("lab", "yes", "42.5% of 16 cores", "12.0 GiB/32.0 GiB (38%)",
                "4000/8000 MB", "200.0 GiB/512.0 GiB (39%)", "1 running, 2 queued", "-");
    }

    @Test
    void whatTheRunnerHasNotSentIsADash() throws Exception {
        JsonNode node = json("""
                {"name": "far", "connectionState": "DISCONNECTED",
                 "cpu": {"busyPercent": null, "cores": null},
                 "memory": {"usedBytes": null, "totalBytes": null},
                 "storage": {"usedBytes": 1, "totalBytes": 0},
                 "releaseMemory": null, "leases": {"running": 0, "queued": 0}}""");
        assertThat(TargetUsageCommand.online(node)).isEqualTo("no");
        assertThat(TargetUsageCommand.cpu(node.path("cpu"))).isEqualTo("-");
        assertThat(TargetUsageCommand.usedOfTotal(node.path("memory"))).isEqualTo("-");
        assertThat(TargetUsageCommand.usedOfTotal(node.path("storage"))).isEqualTo("-");
        assertThat(TargetsCommand.releaseMemory(node)).isEqualTo("-");
    }

    @Test
    void theCpuSaysWhatItKnows() throws Exception {
        assertThat(TargetUsageCommand.cpu(json("{\"cores\": 1}"))).isEqualTo("1 core");
        assertThat(TargetUsageCommand.cpu(json("{\"busyPercent\": 3}"))).isEqualTo("3.0%");
        assertThat(TargetUsageCommand.cpu(json("{\"busyPercent\": 99.96, \"cores\": 4}")))
                .isEqualTo("100.0% of 4 cores");
    }
}
