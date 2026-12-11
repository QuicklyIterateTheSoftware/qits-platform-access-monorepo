package eu.wohlben.qits.cli.access.contracts;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;

import java.io.IOException;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;

/**
 * Reads {@code golden-masters/index.json} ({@code formatVersion: 1}) for {@code qits contracts
 * coverage} (qits-1940).
 */
final class GoldenMasterIndex {

    static final int FORMAT_VERSION = 1;
    private static final ObjectMapper JSON = new ObjectMapper();

    private GoldenMasterIndex() {
    }

    /**
     * Every call the index records, state by state in file order, duplicates kept: what {@code qits
     * contracts coverage} holds a provider's OpenAPI document against (qits-1940). A member that is not
     * a string is null.
     *
     * @throws IOException when the file does not parse or is not a {@code formatVersion: 1} index
     */
    static List<RecordedOperation> operations(Path file) throws IOException {
        List<RecordedOperation> operations = new ArrayList<>();
        for (JsonNode state : read(file).path("states")) {
            for (JsonNode operation : state.path("operations")) {
                operations.add(new RecordedOperation(text(operation.path("operationId")),
                        text(operation.path("method")), text(operation.path("path"))));
            }
        }
        return operations;
    }

    private static JsonNode read(Path file) throws IOException {
        JsonNode index = JSON.readTree(file.toFile());
        if (index == null || !index.isObject()) {
            throw new IOException("not a golden-master index: not a JSON object");
        }
        JsonNode version = index.path("formatVersion");
        if (!version.canConvertToInt() || version.asInt() != FORMAT_VERSION) {
            throw new IOException("golden-master index formatVersion " + (version.isMissingNode() ? "missing"
                    : version.asText()) + ", only " + FORMAT_VERSION + " is read");
        }
        JsonNode provider = index.path("provider");
        if (!provider.isTextual() || provider.asText().isBlank()) {
            throw new IOException("not a golden-master index: no provider");
        }
        return index;
    }

    private static String text(JsonNode node) {
        return node.isTextual() ? node.asText() : null;
    }
}
