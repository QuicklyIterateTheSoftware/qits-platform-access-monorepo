package eu.wohlben.qits.cli.access.workspaces;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.cli.access.platform.PlatformUrls;
import eu.wohlben.qits.cli.access.projects.ProjectsApi;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

/**
 * qits-workspaces as the landing app's workspace pages call it (epic qits-1230, qits-1261): its JSON
 * API under {@code /workspaces/api}, and a slot's workspace-daemon through the container proxy,
 * {@code /workspaces/container/{slot row id}/…}, whose paths below the prefix are the daemon's own.
 * <p>
 * Each method is one door, with the method, path, query and body the landing app sends, so a command
 * and the page that offers the same action are one call apart, never two shapes. The answers are
 * read as JSON trees.
 */
public final class WorkspacesApi {

    /**
     * Caller identity returned by {@code GET /workspaces/api/agents/me}: a standing agent or a
     * workspace agent. Missing or null fields are empty strings.
     */
    public record Me(String id, String kind, String project, String projectId, String name, String workId) {
    }

    static final String API = "/workspaces/api";
    static final String CONTAINER = "/workspaces/container/";
    /** The agent proxy (epic qits-1667): the daemon of whatever slot the agent is placed in now. */
    static final String AGENT_PROXY = "/workspaces/agent/";

    private final PlatformClient client;
    private final String base;

    public WorkspacesApi(PlatformClient client, String base) {
        this.client = client;
        this.base = base;
    }

    /** Takes this home's credential and finds the service: --workspaces-url, else QITS_WORKSPACES_URL, else the idp's sibling. */
    public static WorkspacesApi connect(CliContext context, String workspacesUrl)
            throws CliFailure, InterruptedException {
        return new WorkspacesApi(new PlatformClient(context.credential()),
                PlatformUrls.workspaces(workspacesUrl, context.env(), context.idpUrl()));
    }

    // --- slots ---

    /** {@code listWorkspaces}: the ACTIVE slots, of one repository when it is given. */
    JsonNode workspaces(String repositoryId) throws CliFailure, InterruptedException {
        return client.get(uri(API + "/workspaces" + query("repositoryId", repositoryId)));
    }

    /** {@code getWorkspace}. */
    JsonNode workspace(long slot) throws CliFailure, InterruptedException {
        return client.get(uri(API + "/workspaces/" + slot));
    }

    /** {@code getWorkspaceActiveProcess}: the start running against the slot, if one is live. */
    JsonNode activeProcess(long slot) throws CliFailure, InterruptedException {
        return client.get(uri(API + "/workspaces/" + slot + "/active-process"));
    }

    /** {@code listWorkspaceAgents}: the live agents placed in the slot, oldest first (epic qits-1667). */
    JsonNode workspaceAgents(long slot) throws CliFailure, InterruptedException {
        return client.get(uri(API + "/workspaces/" + slot + "/agents"));
    }

    /** {@code ensureWorkspaceContainer}, {@code stopWorkspaceContainer}, {@code recreateWorkspaceContainer}: no body. */
    JsonNode containerVerb(long slot, String verb) throws CliFailure, InterruptedException {
        return client.post(uri(API + "/workspaces/" + slot + "/" + verb));
    }

    /** {@code listOpenWorkspaces}: the ACTIVE workspaces bound to a work item. */
    JsonNode openWorkspaces() throws CliFailure, InterruptedException {
        return client.get(uri(API + "/work/workspaces"));
    }

    /** {@code listWorkItemWorkspaces}: one item's workspaces in every state, newest first. */
    JsonNode workItemWorkspaces(String workRef) throws CliFailure, InterruptedException {
        return client.get(uri(API + "/work/" + segment(workRef) + "/workspaces"));
    }

    /** The replayable log stream of one technical process (Server-Sent Events). */
    URI processEvents(String processId) throws CliFailure {
        return uri(API + "/technical-processes/" + segment(processId) + "/events");
    }

    // --- agents ---

    /**
     * Who the calling bearer is, when it is a project's standing agent (or a workspace agent):
     * {@code GET /workspaces/api/agents/me} returning {@code {id, kind, project, projectId, name, workId}}.
     * HTTP 404 for any other bearer.
     */
    public Me me() throws CliFailure, InterruptedException {
        // No role hint on a refusal: the door answers every bearer, and 404 is its "not one of mine".
        JsonNode node = client.get(uri(API + "/agents/me"), false);
        return new Me(
                ProjectsApi.text(node, "id"),
                ProjectsApi.text(node, "kind"),
                ProjectsApi.text(node, "project"),
                ProjectsApi.text(node, "projectId"),
                ProjectsApi.text(node, "name"),
                ProjectsApi.text(node, "workId"));
    }

    /** {@code listAgents}: newest first; each filter is left out when it is null. */
    JsonNode agents(String workId, Long slot, String state, String projectId) throws CliFailure, InterruptedException {
        List<String> query = new ArrayList<>();
        add(query, "workId", workId);
        add(query, "workspaceId", slot == null ? null : String.valueOf(slot));
        add(query, "state", state);
        add(query, "projectId", projectId);
        return client.get(uri(API + "/agents" + (query.isEmpty() ? "" : "?" + String.join("&", query))));
    }

    /** {@code getAgent}: one agent, in any state. */
    JsonNode agent(String agentId) throws CliFailure, InterruptedException {
        return client.get(uri(agentPath(agentId)));
    }

    /**
     * {@code promptAgent}: {@code {text, compactFirst}}, said to this one agent (epic qits-1667). A
     * stopped agent starts again with it.
     */
    JsonNode promptAgent(String agentId, String text, boolean compactFirst) throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        body.put("text", text);
        body.put("compactFirst", compactFirst);
        return client.post(uri(agentPath(agentId) + "/prompt"), body);
    }

    /**
     * {@code interruptAgent}, {@code stopAgent}, {@code restartAgent}, {@code yieldAgent}: no body,
     * as the provider records each (epic qits-1667).
     */
    JsonNode agentVerb(String agentId, String verb) throws CliFailure, InterruptedException {
        return client.post(uri(agentPath(agentId) + "/" + verb));
    }

    /** {@code listAgentSessions}: the agent's harness sessions, oldest first; a removed agent's too. */
    JsonNode agentSessions(String agentId) throws CliFailure, InterruptedException {
        return client.get(uri(agentPath(agentId) + "/sessions"));
    }

    /** {@code getAgentTranscript}: one session's raw JSONL lines. */
    JsonNode agentTranscript(String agentId, String sessionId) throws CliFailure, InterruptedException {
        return client.get(uri(agentPath(agentId) + "/sessions/" + segment(sessionId) + "/transcript"));
    }

    private static String agentPath(String agentId) {
        return API + "/agents/" + segment(agentId);
    }

    /** {@code discardAgent}: {@code {"force": …}}, sent either way. */
    JsonNode discardAgent(String agentId, boolean force) throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        body.put("force", force);
        return client.post(uri(API + "/agents/" + segment(agentId) + "/discard"), body);
    }

    /** {@code getAgentPromptDraft}. */
    JsonNode draft(String agentId) throws CliFailure, InterruptedException {
        return client.get(uri(draftPath(agentId)));
    }

    /** {@code saveAgentPromptDraft}: {@code {content, serializedPrompt}}. */
    JsonNode saveDraft(String agentId, JsonNode body) throws CliFailure, InterruptedException {
        return client.put(uri(draftPath(agentId)), body);
    }

    /** {@code deleteAgentPromptDraft}: a 204. */
    JsonNode deleteDraft(String agentId) throws CliFailure, InterruptedException {
        return client.delete(uri(draftPath(agentId)));
    }

    private static String draftPath(String agentId) {
        return API + "/agents/" + segment(agentId) + "/prompt-draft";
    }

    // --- a slot's daemon, through the container proxy ---

    /** {@code refinePrompt}: {@code {transcript, preamble?}}. */
    JsonNode refine(long slot, String transcript, String preamble) throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        body.put("transcript", transcript);
        if (preamble != null) {
            body.put("preamble", preamble);
        }
        return client.post(uri(container(slot) + "/prompt-refinements"), body);
    }

    /** {@code availableAgents}: whether anybody signed each harness in. */
    JsonNode signInReport(long slot) throws CliFailure, InterruptedException {
        return client.get(uri(container(slot) + "/agents/available"));
    }

    /** {@code openSignInTerminal}: {@code {agentType}} for a harness, {@code {}} for the daemon's default. */
    JsonNode openSignIn(long slot, String harness) throws CliFailure, InterruptedException {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        if (harness != null) {
            body.put("agentType", harness);
        }
        return client.post(uri(container(slot) + "/agents/sign-in"), body);
    }

    /** {@code listPlugins}. */
    JsonNode plugins(long slot) throws CliFailure, InterruptedException {
        return client.get(uri(container(slot) + "/agent-plugins"));
    }

    /** {@code installPlugin}: an empty JSON object, as the daemon's recording and the page send it. */
    JsonNode installPlugin(long slot, String pluginId) throws CliFailure, InterruptedException {
        return client.post(uri(container(slot) + "/agent-plugins/" + segment(pluginId) + "/install"),
                JsonNodeFactory.instance.objectNode());
    }

    /**
     * The daemon's terminal socket for one command, {@code WS /terminal/commands/{id}}: the landing
     * app's {@code terminalSocketUrl}, {@code ws} for an http base and {@code wss} for https.
     */
    URI terminalSocket(long slot, String commandId) throws CliFailure {
        return socket(container(slot) + "/terminal/commands/" + segment(commandId));
    }

    /** {@code path} as a socket address: {@code ws} for an http base and {@code wss} for https. */
    private URI socket(String path) throws CliFailure {
        URI http = uri(path);
        String scheme = switch (http.getScheme().toLowerCase(Locale.ROOT)) {
            case "https", "wss" -> "wss";
            case "http", "ws" -> "ws";
            default -> throw new CliFailure("'" + base + "' is not a usable workspaces address. Give an http or "
                    + "https base URL.", CliFailure.USAGE);
        };
        return URI.create(scheme + http.toString().substring(http.getScheme().length()));
    }

    // --- an agent's daemon, through the agent proxy (epic qits-1667) ---

    /**
     * The agent's harness log with {@code channel=TRANSCRIPT}: the daemon's {@code getCommandLog} of
     * the agent's last command, found by the proxy rather than by the caller.
     */
    JsonNode agentLog(String agentId) throws CliFailure, InterruptedException {
        return client.get(uri(AGENT_PROXY + segment(agentId) + "/log?channel=TRANSCRIPT"));
    }

    /** The agent's worktree: the daemon's {@code listFiles}, whole without a path, one directory with one. */
    JsonNode agentFiles(String agentId, String path) throws CliFailure, InterruptedException {
        return client.get(uri(AGENT_PROXY + segment(agentId) + "/files" + query("path", path)));
    }

    /** One file of the agent's worktree: the daemon's {@code readFile}. */
    JsonNode agentFile(String agentId, String path) throws CliFailure, InterruptedException {
        return client.get(uri(AGENT_PROXY + segment(agentId) + "/files/content" + query("path", path)));
    }

    /** The frameworks and test links of the agent's worktree: the daemon's {@code detect}. */
    JsonNode agentDetection(String agentId) throws CliFailure, InterruptedException {
        return client.get(uri(AGENT_PROXY + segment(agentId) + "/detection"));
    }

    /** The agent's harness terminal, {@code WS /workspaces/agent/{id}/terminal}: RUNNING agents only. */
    URI agentTerminalSocket(String agentId) throws CliFailure {
        return socket(AGENT_PROXY + segment(agentId) + "/terminal");
    }

    /** The client the doors are called with; a socket opened beside them carries the same credential. */
    PlatformClient client() {
        return client;
    }

    static String container(long slot) {
        return CONTAINER + slot;
    }

    // --- addresses ---

    URI uri(String path) throws CliFailure {
        try {
            URI uri = URI.create(base + path);
            if (uri.getScheme() == null || uri.getHost() == null) {
                throw new IllegalArgumentException("no scheme or host");
            }
            return uri;
        } catch (IllegalArgumentException e) {
            throw new CliFailure("'" + base + "' is not a usable workspaces address.", CliFailure.USAGE);
        }
    }

    private static String query(String name, String value) {
        return value == null ? "" : "?" + name + "=" + segment(value);
    }

    private static void add(List<String> query, String name, String value) {
        if (value != null) {
            query.add(name + "=" + segment(value));
        }
    }

    static String segment(String value) {
        return URLEncoder.encode(value, StandardCharsets.UTF_8).replace("+", "%20");
    }
}
