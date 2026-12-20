package eu.wohlben.qits.cli.access.contracts;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import eu.wohlben.qits.pact.consumer.GoldenInteraction;
import eu.wohlben.qits.pact.consumer.GoldenMasters.Operation;
import eu.wohlben.qits.pact.consumer.Trigger;

import java.util.Map;
import java.util.Objects;

/**
 * <b>One (command, call) of a consumer pact</b> (ticket qits-1149): the recorded answer it is bound
 * to, the client method that makes the call, and the code that makes it.
 * <p>
 * {@link #interaction} is qits-pact-consumer's row: the provider state and operation, the command
 * as the {@code qits-trigger}, and what the command reads of the answer ({@code consumes}), which is
 * all the pact binds. {@link #reaches} names the client method the command calls, as {@code
 * Class#method}; {@code ClientCallsGuardTest} holds every door of every client to at least one row,
 * and the row's own test fails when the call it runs does not reach that method.
 * <p>
 * <b>A row the provider has not recorded yet</b> stays in the table, written in full, and its test
 * is skipped naming the provider state it needs. Its {@link #request} says which door it is, since
 * there is no recording to read that from; the day the provider records the state the row goes live
 * with no change here, and the pact file test fails until the file is written again.
 *
 * <b>A framework row</b> ({@link #framework}) is a call no class of the commands makes: the MCP
 * service's quarkus-oidc tenant reading the idp at startup (qits-708). It has no {@link #reaches},
 * its trigger is an event rather than a command, and {@code ClientCallsGuardTest} holds it to the
 * service's shipped configuration instead of to a client method.
 *
 * @param reaches the client method the call goes through: {@code ProjectsApi#work}; null on a
 *     {@linkplain #framework framework row}
 * @param request {@code METHOD /path/{param}}: the door, for a row the provider has not recorded;
 *     null otherwise, where the recording says it
 * @param fieldsMatching form fields of the request body held to a regex rather than to the recorded
 *     value, each with the regex: see {@link #fieldMatches}
 * @param unsent members of a recorded JSON request body the command does not send, a nested one
 *     by its dotted path: see {@link #sendsWithout}
 * @param orNull consumed paths of the answer that may also be null: see {@link #orNull(String...)}
 * @param notAnId consumed paths of the answer the recording freezes as ids that are any string: see
 *     {@link #notAnId(String...)}
 * @param added top-level members the command sends that the recorded JSON request body lacks, each with
 *     its value: see {@link #sendsWith}
 */
public record CliRow(GoldenInteraction interaction, String reaches, String request, Call call,
        Map<String, String> fieldsMatching, java.util.List<String> unsent, java.util.List<String> orNull,
        java.util.List<String> notAnId, Map<String, String> added) {

    private static final ObjectMapper JSON = new ObjectMapper();

    /** The real client, pointed at {@code baseUrl}, making the call and asserting what the command reads. */
    @FunctionalInterface
    public interface Call {
        void run(String baseUrl, Operation recorded) throws Exception;
    }

    public CliRow(GoldenInteraction interaction, String reaches, String request, Call call) {
        this(interaction, reaches, request, call, Map.of(), java.util.List.of(), java.util.List.of(), java.util.List.of(), Map.of());
    }

    public CliRow {
        fieldsMatching = Map.copyOf(fieldsMatching);
        unsent = java.util.List.copyOf(unsent);
        orNull = java.util.List.copyOf(orNull);
        notAnId = java.util.List.copyOf(notAnId);
        added = java.util.Collections.unmodifiableMap(new java.util.LinkedHashMap<>(added));
        Objects.requireNonNull(interaction, "interaction");
        Objects.requireNonNull(call, "call");
        if (reaches == null && "command".equals(interaction.trigger().kind())) {
            throw new IllegalArgumentException("a command's row names the client method it reaches");
        }
        if (reaches != null && !reaches.matches("[A-Za-z0-9$]+#[A-Za-z0-9]+")) {
            throw new IllegalArgumentException("reaches is Class#method, got '" + reaches + "'");
        }
        if (request != null && !request.matches("(GET|HEAD|POST|PUT|PATCH|DELETE) /\\S*")) {
            throw new IllegalArgumentException("request is 'METHOD /path', got '" + request + "'");
        }
    }

    /** {@code command}'s call of {@code operationId} in {@code state}, through {@code reaches}; reads the status only. */
    public static CliRow of(String command, String state, String operationId, String reaches, Call call) {
        return new CliRow(GoldenInteraction.of(Trigger.command(command), state, operationId), reaches, null, call);
    }

    /**
     * A call the FRAMEWORK makes on {@code trigger}, not a command: the MCP service's quarkus-oidc
     * tenant reading the idp at startup. {@code call} reads the answer as the framework does.
     */
    public static CliRow framework(Trigger trigger, String state, String operationId, Call call) {
        return new CliRow(GoldenInteraction.of(trigger, state, operationId), null, null, call);
    }

    /** Whether this is a {@link #framework} row, which reaches no client method. */
    public boolean isFramework() {
        return reaches == null;
    }

    /** The same row, reading {@code paths} of the answer: see {@link GoldenInteraction#consumes}. */
    public CliRow consumes(String... paths) {
        return new CliRow(interaction.consumes(paths), reaches, request, call, fieldsMatching, unsent, orNull, notAnId, added);
    }

    /** {@link #consumes(String...)} over a list. */
    public CliRow consumes(java.util.List<String> paths) {
        return new CliRow(interaction.consumes(paths), reaches, request, call, fieldsMatching, unsent, orNull, notAnId, added);
    }

    /** The same row, not pinning the length of the arrays at {@code patterns}. */
    public CliRow anyLength(String... patterns) {
        return new CliRow(interaction.anyLength(patterns), reaches, request, call, fieldsMatching, unsent, orNull, notAnId, added);
    }

    /** The same row, binding the recorded values at {@code paths} exactly. */
    public CliRow exact(String... paths) {
        return new CliRow(interaction.exact(paths), reaches, request, call, fieldsMatching, unsent, orNull, notAnId, added);
    }

    /** The same row, sending {@code name: value}; a {@code {param}} in the value comes from the state. */
    public CliRow header(String name, String value) {
        return new CliRow(interaction.header(name, value), reaches, request, call, fieldsMatching, unsent, orNull, notAnId, added);
    }

    /** The same row, reading the response headers {@code names}. */
    public CliRow readsHeader(String... names) {
        return new CliRow(interaction.readsHeader(names), reaches, request, call, fieldsMatching, unsent, orNull, notAnId, added);
    }

    /** The same row, naming its door: {@code GET /ci/api/runs/{runId}}. Required while it is not recorded. */
    public CliRow request(String door) {
        return new CliRow(interaction, reaches, door, call, fieldsMatching, unsent, orNull, notAnId, added);
    }

    /**
     * The same row, holding the form field {@code name} of the request to {@code regex} instead of
     * the recorded value, which stays the example the provider is sent. For a value the command
     * derives from the address it reaches the provider at ({@code qits login}'s {@code redirect_uri},
     * {@code <idp>/connect/cli}): the provider records its own address, the mock serves another.
     */
    public CliRow fieldMatches(String name, String regex) {
        java.util.LinkedHashMap<String, String> all = new java.util.LinkedHashMap<>(fieldsMatching);
        all.put(name, regex);
        return new CliRow(interaction, reaches, request, call, all, unsent, orNull, notAnId, added);
    }

    /**
     * The same row, sending the recorded JSON request body without its members {@code names}: a
     * field the provider still records its own request with, but has deprecated and ignores
     * (qits-1673: {@code summary} on create). A nested member goes by its dotted path ({@code
     * reservations.ci}, qits-4010). The pact then holds the body without them, so the provider may
     * drop them, and the mock refuses a command that still sends one. A name the recording does not
     * hold is no error: the provider has dropped it already.
     */
    public CliRow sendsWithout(String... names) {
        java.util.List<String> all = new java.util.ArrayList<>(unsent);
        all.addAll(java.util.List.of(names));
        return new CliRow(interaction, reaches, request, call, fieldsMatching, all, orNull, notAnId, added);
    }

    /**
     * The same row, sending {@code name: value} in the JSON request body besides what the recording
     * holds: a top-level member the provider takes but recorded its state without, for a caller that
     * names itself (qits-4233: the redeem's {@code client}, {@code qits-cli}, which the provider records
     * only for the qits app). The pact holds the body with it, so the provider is verified against the
     * request the command really sends, and the mock refuses a command that leaves it out.
     */
    public CliRow sendsWith(String name, String value) {
        java.util.LinkedHashMap<String, String> all = new java.util.LinkedHashMap<>(added);
        all.put(name, value);
        return new CliRow(interaction, reaches, request, call, fieldsMatching, unsent, orNull, notAnId, all);
    }

    /**
     * The same row, accepting null at the consumed answer {@code paths} ({@code
     * applications[].environmentName}) as well as the recorded type. For a field the recording
     * holds in every element but the provider sends null in some: the state's own application is
     * deployed in an environment, while the listing also carries every application that is not
     * (qits-3185), so the provider's verification meets elements the recording never showed. The
     * command must then read the null as absent, and the pact says so with a type-or-null matcher.
     */
    public CliRow orNull(String... paths) {
        java.util.List<String> all = new java.util.ArrayList<>(orNull);
        all.addAll(java.util.List.of(paths));
        return new CliRow(interaction, reaches, request, call, fieldsMatching, unsent, all, notAnId, added);
    }

    /**
     * The same row, accepting any string at the consumed answer {@code paths} ({@code [].ownerRef})
     * where the recording's index freezes them as ids, which the pact holds to a UUID regex. For a
     * field whose recorded values are not all UUIDs: a lease's {@code ownerRef} is an agent's id, a
     * workspace's number ({@code 17}) or a run key, and qits-system-goservice's index named it an id
     * without naming it a string too (qits-4069). A path the index does not freeze as an id is left
     * as it is, so the row holds once the pin reaches a corrected index.
     */
    public CliRow notAnId(String... paths) {
        java.util.List<String> all = new java.util.ArrayList<>(notAnId);
        all.addAll(java.util.List.of(paths));
        return new CliRow(interaction, reaches, request, call, fieldsMatching, unsent, orNull, all, added);
    }

    /**
     * {@link #exampleBody}, without the members {@link #sendsWithout} names and with those {@link
     * #sendsWith} adds: what the command sends.
     */
    public JsonNode sentBody(Operation recorded) {
        JsonNode body = exampleBody(recorded);
        if (body != null && body.isObject()) {
            for (String name : unsent) {
                remove((com.fasterxml.jackson.databind.node.ObjectNode) body, name);
            }
            added.forEach(((com.fasterxml.jackson.databind.node.ObjectNode) body)::put);
        }
        return body;
    }

    /** {@code body} without the member at the dotted {@code path}; nothing when it holds none. */
    public static void remove(com.fasterxml.jackson.databind.node.ObjectNode body, String path) {
        int dot = path.lastIndexOf('.');
        JsonNode parent = dot < 0 ? body : body.at("/" + path.substring(0, dot).replace('.', '/'));
        if (parent instanceof com.fasterxml.jackson.databind.node.ObjectNode object) {
            object.remove(path.substring(dot + 1));
        }
    }

    public String state() {
        return interaction.state();
    }

    public String operationId() {
        return interaction.operationId();
    }

    public String command() {
        return interaction.trigger().value();
    }

    public String description() {
        return interaction.description();
    }

    /**
     * The recorded request body with every {@code "{param}"}, in a value or a member name, the
     * state's frozen example: what the command must send, since pact matches a request body
     * exactly. Null when the operation takes none.
     */
    public static JsonNode exampleBody(Operation recorded) {
        return recorded.body() == null ? null : expand(recorded.body(), recorded);
    }

    private static JsonNode expand(JsonNode node, Operation op) {
        if (node.isTextual()) {
            return JSON.getNodeFactory().textNode(op.example(node.asText()));
        }
        if (node.isObject()) {
            var out = JSON.createObjectNode();
            node.properties().forEach(e -> out.set(op.example(e.getKey()), expand(e.getValue(), op)));
            return out;
        }
        if (node.isArray()) {
            var out = JSON.createArrayNode();
            node.forEach(e -> out.add(expand(e, op)));
            return out;
        }
        return node.deepCopy();
    }
}
