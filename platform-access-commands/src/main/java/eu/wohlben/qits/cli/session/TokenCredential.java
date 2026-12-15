package eu.wohlben.qits.cli.session;

import eu.wohlben.qits.cli.access.platform.CliFailure;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;

/**
 * The credential of a workspace handed a token of its own — a runner node, or an admin or editor
 * workspace placed directly on qits-containers: the token it was handed in {@code QITS_TOKEN}, sent
 * as it is.
 * <p>
 * Or handed as a file: with {@code QITS_TOKEN} unset or blank, {@code QITS_TOKEN_FILE} names one
 * whose content, stripped, is the token exactly as if {@code QITS_TOKEN} held it — a release step's
 * runner hands it that way, to keep it out of {@code /proc/*}{@code /environ}. The file is read once
 * per process and the token kept in memory; a file that cannot be read, or holds nothing, is an
 * error naming its path, never a fall back to the session.
 * <p>
 * Nothing is minted, refreshed or written anywhere. The token is the workspace's own and lives as
 * long as the workspace does, so there is nothing to keep fresh — and it never touches the session
 * file or the agent's config folder.
 * <p>
 * <b>No message here holds the token.</b>
 */
public final class TokenCredential implements Credential {

    /** Who the token was issued to, when the container was told. Only ever shown, never sent. */
    static final String SUBJECT = "QITS_TOKEN_SUBJECT";

    /** Each token file's content, read once per process and held in memory only. */
    private static final Map<Path, String> READ = new ConcurrentHashMap<>();

    private final String token;
    private final String file;
    private final String subject;

    public TokenCredential(Map<String, String> env) {
        String told = env.get(Mode.TOKEN);
        this.token = told == null ? "" : told.strip();
        String path = env.get(Mode.TOKEN_FILE);
        this.file = path == null ? "" : path.strip();
        String named = env.get(SUBJECT);
        this.subject = named == null || named.isBlank() ? "workspace" : named.strip();
    }

    @Override
    public String bearer() throws CliFailure {
        if (!token.isEmpty()) {
            return token;
        }
        if (!file.isEmpty()) {
            return fromFile(Path.of(file));
        }
        throw new CliFailure("There is no workspace token in this environment (" + Mode.TOKEN + " or "
                + Mode.TOKEN_FILE + ").", CliFailure.USAGE);
    }

    /** The file's token, read on first use; a failure is not remembered, a token is. */
    private static String fromFile(Path path) throws CliFailure {
        String held = READ.get(path);
        if (held != null) {
            return held;
        }
        String content;
        try {
            content = Files.readString(path, StandardCharsets.UTF_8).strip();
        } catch (IOException | SecurityException e) {
            throw new CliFailure("The workspace token file " + path + " (" + Mode.TOKEN_FILE
                    + ") cannot be read: " + reason(e), CliFailure.USAGE);
        }
        if (content.isEmpty()) {
            throw new CliFailure("The workspace token file " + path + " (" + Mode.TOKEN_FILE + ") is empty.",
                    CliFailure.USAGE);
        }
        READ.putIfAbsent(path, content);
        return READ.get(path);
    }

    /** Why, without the content: the exception's class for a missing or refused file, never bytes. */
    private static String reason(Exception e) {
        return switch (e) {
            case java.nio.file.NoSuchFileException ignored -> "no such file";
            case java.nio.file.AccessDeniedException ignored -> "permission denied";
            default -> e.getClass().getSimpleName();
        };
    }

    /** {@code agent (qits:agent) via token workspace-352}. */
    @Override
    public String who() {
        return "agent (" + AgentToken.AGENT_ROLE + ") via token " + subject;
    }

    /**
     * The 403 is the agent's, word for word. The 401 is this credential's own: the token is not
     * minted and cannot expire on the way, so a service refusing it means the platform no longer
     * knows it — the workspace token was deleted, which is what happens when its container is
     * deleted or recreated.
     */
    @Override
    public String explain(int status) {
        if (status == 401) {
            return "401 - the workspace token (" + Mode.TOKEN + ") was not accepted: it has been deleted,"
                    + " which happens when the workspace's container is deleted or recreated";
        }
        return AgentToken.explain(status, null);
    }

    @Override
    public String toString() {
        return "TokenCredential[" + subject + "]";
    }
}
