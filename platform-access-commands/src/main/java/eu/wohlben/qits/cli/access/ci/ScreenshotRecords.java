package eu.wohlben.qits.cli.access.ci;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.ArrayNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.report.Git;

import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.DirectoryStream;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Base64;
import java.util.HexFormat;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * The work behind {@code qits ci screenshot-record} (ticket qits-3449): the key of a checkout, the
 * outputs a screenshot render left in it, and writing a recorded set of outputs back.
 * <p>
 * The outputs are the files the render writes: every path matching one of the kind's output globs
 * (git's {@code :(glob)} rules), tracked or untracked and not ignored. Under {@code refs} they are
 * blob-store references ({@code sha256:<hex> <size>}); elsewhere ({@code routes.json},
 * {@code renderer.txt}) plain files.
 * <p>
 * The key covers everything else: {@code sha256} of a fixed format line, the git tree id of the
 * commit with the outputs removed, and the sha256 of the kind script.
 */
final class ScreenshotRecords {

    /** The first line of every key. A new meaning of the key gets a new number. */
    static final String FORMAT = "qits screenshot record 1";

    static final String SUFFIX = ".ref";

    /** The most references and files a record may hold, and the largest file. qits-ci refuses more too. */
    static final int MAX_REFERENCES = 200_000;
    static final int MAX_FILES = 10;
    static final int MAX_FILE_BYTES = 4 * 1024 * 1024;

    /** The only plain files a record may write: the render's route ledger and renderer record. */
    private static final Pattern FILE = Pattern.compile("(?:[^/]+/)*testing/browser/(?:routes\\.json|renderer\\.txt)");

    private static final Pattern REFERENCE = Pattern.compile("sha256:([0-9a-f]{64}) (0|[1-9][0-9]{0,18})\n");
    private static final Pattern HEX64 = Pattern.compile("[0-9a-f]{64}");
    private static final Pattern COMMIT = Pattern.compile("[0-9a-f]{40}|[0-9a-f]{64}");

    /** A reference file: its path from the root ({@code .baselines/src/…/x.png.ref}) and what it names. */
    record Reference(String path, String sha256, long size) {

        String text() {
            return "sha256:" + sha256 + " " + size + "\n";
        }
    }

    /** Any other output file, with its bytes. */
    record OutputFile(String path, byte[] content) {
    }

    /** One render's outputs, both lists sorted by path. */
    record Outputs(List<Reference> references, List<OutputFile> files) {
    }

    /** What {@link #apply} changed. */
    record Applied(int written, int deleted, int unchanged) {
    }

    /** Refused input: a usage error or a record that does not fit this checkout. */
    static final class Refused extends Exception {
        Refused(String message) {
            super(message);
        }
    }

    private final Git git;
    private final Path root;
    private final List<String> outputs;
    private final List<Pattern> matchers;
    private final String refs;
    private final Pattern referencePath;

    ScreenshotRecords(Git git, Path root, List<String> outputs, String refs) throws Refused {
        if (outputs.isEmpty()) {
            throw new Refused("name the render's outputs: --output-glob <glob>, once per glob");
        }
        List<Pattern> compiled = new ArrayList<>();
        for (String glob : outputs) {
            compiled.add(globPattern(glob));
        }
        String dir = refs.strip();
        while (dir.endsWith("/")) {
            dir = dir.substring(0, dir.length() - 1);
        }
        if (dir.isEmpty() || !safe(dir)) {
            throw new Refused("--refs '" + refs + "' must be a directory under the root, with / between directories");
        }
        this.git = git;
        this.root = root;
        this.outputs = List.copyOf(outputs);
        this.matchers = List.copyOf(compiled);
        this.refs = dir;
        // A reference a record may write: a screenshot's or a freeze's, under the refs directory.
        this.referencePath = Pattern.compile(Pattern.quote(dir)
                + "/(?:[^/]+/)*(?:__screenshots__/[^/].*|testing/browser/freezes/[^/].*)\\.ref");
    }

    // --- the key ------------------------------------------------------------------------------------

    /** {@code sha256(FORMAT, sources <tree>, script <sha256>)}, as 64 hex. */
    static String key(String sourcesTree, String scriptSha256) {
        return sha256(FORMAT + "\nsources " + sourcesTree + "\nscript " + scriptSha256 + "\n");
    }

    /** The sha256 of the kind script's bytes. */
    static String scriptSha256(Path script) throws Refused {
        try {
            return sha256(Files.readAllBytes(script));
        } catch (IOException e) {
            throw new Refused("--script " + script + " cannot be read: " + e.getMessage());
        }
    }

    /**
     * Git's tree id of {@code rev} with every output path removed: {@code read-tree} into a scratch
     * index, {@code rm --cached} the outputs, {@code write-tree}. The checkout's own index is not
     * touched.
     */
    String sourcesTree(String rev) throws Git.Failure, InterruptedException {
        Path scratch;
        try {
            scratch = Files.createTempDirectory("qits-screenshot-record-");
        } catch (IOException e) {
            throw new Git.Failure("no scratch index could be made: " + e.getMessage());
        }
        try {
            Map<String, String> env = Map.of("GIT_INDEX_FILE", scratch.resolve("index").toString());
            must(git.run(env, "read-tree", rev), "read-tree " + rev);
            List<String> rm = new ArrayList<>(List.of("rm", "-r", "-q", "-f", "--cached", "--ignore-unmatch", "--"));
            rm.addAll(pathspecs());
            must(git.run(env, rm.toArray(String[]::new)), "rm --cached");
            return must(git.run(env, "write-tree"), "write-tree").text().strip();
        } finally {
            deleteTree(scratch);
        }
    }

    /** The tracked files outside the outputs that differ from HEAD in the worktree or the index. */
    List<String> changedSources() throws Git.Failure, InterruptedException {
        List<String> args = new ArrayList<>(List.of("status", "--porcelain=v1", "-z", "--untracked-files=no", "--",
                "."));
        for (String glob : outputs) {
            args.add(":(exclude,glob)" + glob);
        }
        String out = must(git.run(args.toArray(String[]::new)), "status").text();
        List<String> changed = new ArrayList<>();
        String[] entries = out.split("\0");
        for (int i = 0; i < entries.length; i++) {
            String entry = entries[i];
            if (entry.length() < 4) {
                continue;
            }
            changed.add(entry.substring(3));
            if (entry.charAt(0) == 'R' || entry.charAt(0) == 'C') {
                i++; // a rename's second entry is its old path
            }
        }
        return changed;
    }

    /** The commit {@code rev} names, or null when this repository does not have it. */
    String commit(String rev) throws Git.Failure, InterruptedException {
        Git.Result result = git.run("rev-parse", "--verify", "--quiet", rev + "^{commit}");
        return result.ok() ? result.text().strip() : null;
    }

    /** Fetches one commit from {@code url} by its id; false when the git host would not give it. */
    boolean fetch(String url, String sha) throws Git.Failure, InterruptedException {
        if (!COMMIT.matcher(sha).matches()) {
            return false;
        }
        return git.run("fetch", "-q", "--no-tags", "--no-write-fetch-head", url, sha).ok();
    }

    // --- the outputs in the worktree ------------------------------------------------------------------

    /** Every output file in the worktree: matching an output glob, tracked or untracked, not ignored. */
    List<String> outputPaths() throws Git.Failure, InterruptedException {
        List<String> args = new ArrayList<>(List.of("ls-files", "-z", "--cached", "--others", "--exclude-standard",
                "--"));
        args.addAll(pathspecs());
        String out = must(git.run(args.toArray(String[]::new)), "ls-files").text();
        Set<String> paths = new LinkedHashSet<>();
        for (String path : out.split("\0")) {
            if (!path.isEmpty() && Files.isRegularFile(root.resolve(path))) {
                paths.add(path);
            }
        }
        return paths.stream().sorted().toList();
    }

    /** The outputs as they are in the worktree now. A reference that does not parse is refused. */
    Outputs collect() throws Git.Failure, InterruptedException, Refused {
        List<Reference> references = new ArrayList<>();
        List<OutputFile> files = new ArrayList<>();
        for (String path : outputPaths()) {
            byte[] bytes = read(path);
            if (isReference(path)) {
                Matcher matcher = REFERENCE.matcher(new String(bytes, StandardCharsets.UTF_8));
                if (!matcher.matches()) {
                    throw new Refused(path + " is not a reference ('sha256:<64 hex> <size>')");
                }
                references.add(new Reference(path, matcher.group(1), Long.parseLong(matcher.group(2))));
            } else {
                files.add(new OutputFile(path, bytes));
            }
        }
        return new Outputs(references, files);
    }

    /**
     * The references whose file this render did not leave beside them with the hash and size they
     * name: {@code .baselines/x/y.png.ref} needs {@code x/y.png}. Empty when every reference was
     * rendered. A test that skipped itself keeps its reference without a file, so it shows here.
     */
    List<String> unrendered(Outputs outputs) {
        List<String> problems = new ArrayList<>();
        for (Reference reference : outputs.references()) {
            String file = reference.path().substring(refs.length() + 1,
                    reference.path().length() - SUFFIX.length());
            Path path = root.resolve(file);
            if (!Files.isRegularFile(path)) {
                problems.add(file + " is not there");
                continue;
            }
            try {
                long size = Files.size(path);
                if (size != reference.size() || !reference.sha256().equals(sha256(path))) {
                    problems.add(file + " differs from its reference");
                }
            } catch (IOException e) {
                problems.add(file + " cannot be read: " + e.getMessage());
            }
        }
        return problems;
    }

    // --- a record, written into the worktree ---------------------------------------------------------

    /**
     * Makes the worktree's outputs exactly {@code record}: writes each recorded file whose content
     * differs and deletes every other output file. Everything is checked before the first write.
     */
    Applied apply(Outputs record) throws Git.Failure, InterruptedException, Refused, IOException {
        if (record.references().size() > MAX_REFERENCES || record.files().size() > MAX_FILES) {
            throw new Refused("the record holds " + record.references().size() + " references and "
                    + record.files().size() + " files, more than " + MAX_REFERENCES + " and " + MAX_FILES);
        }
        Map<String, byte[]> wanted = new TreeMap<>();
        for (Reference reference : record.references()) {
            check(reference.path());
            if (!referencePath.matcher(reference.path()).matches()) {
                throw new Refused("the record's reference " + reference.path() + " is not a screenshot's or a "
                        + "freeze's " + SUFFIX + " under " + refs + "/");
            }
            if (!HEX64.matcher(reference.sha256()).matches() || reference.size() < 0) {
                throw new Refused("the record's reference " + reference.path() + " names no sha256 and size");
            }
            put(wanted, reference.path(), reference.text().getBytes(StandardCharsets.UTF_8));
        }
        for (OutputFile file : record.files()) {
            check(file.path());
            if (!FILE.matcher(file.path()).matches()) {
                throw new Refused("the record's file " + file.path() + " is not a routes.json or renderer.txt "
                        + "under testing/browser/");
            }
            if (file.content().length > MAX_FILE_BYTES) {
                throw new Refused("the record's file " + file.path() + " is larger than " + MAX_FILE_BYTES
                        + " bytes");
            }
            put(wanted, file.path(), file.content());
        }
        List<String> present = outputPaths();
        Path real = root.toRealPath();
        for (String path : wanted.keySet()) {
            contained(real, path);
        }
        for (String path : present) {
            if (!wanted.containsKey(path)) {
                contained(real, path);
            }
        }
        int deleted = 0;
        for (String path : present) {
            if (!wanted.containsKey(path)) {
                Files.deleteIfExists(root.resolve(path));
                deleted++;
            }
        }
        int written = 0;
        int unchanged = 0;
        for (Map.Entry<String, byte[]> entry : wanted.entrySet()) {
            if (writeIfDifferent(root.resolve(entry.getKey()), entry.getValue())) {
                written++;
            } else {
                unchanged++;
            }
        }
        pruneEmptyDirectories(root.resolve(refs));
        return new Applied(written, deleted, unchanged);
    }

    // --- the wire form ---------------------------------------------------------------------------------

    /** The body of {@code putRunScreenshotRecord}. */
    static ObjectNode body(String sourcesTree, String scriptSha256, Outputs outputs) {
        ObjectNode body = JsonNodeFactory.instance.objectNode();
        body.put("sourcesTree", sourcesTree).put("scriptSha256", scriptSha256);
        ArrayNode references = body.putArray("references");
        for (Reference reference : outputs.references()) {
            references.addObject().put("path", reference.path()).put("sha256", reference.sha256())
                    .put("size", reference.size());
        }
        ArrayNode files = body.putArray("files");
        for (OutputFile file : outputs.files()) {
            files.addObject().put("path", file.path())
                    .put("content", Base64.getEncoder().encodeToString(file.content()));
        }
        return body;
    }

    /** The outputs of a {@code getRunScreenshotRecord} answer. */
    static Outputs outputs(JsonNode answer) throws Refused {
        List<Reference> references = new ArrayList<>();
        for (JsonNode node : answer.path("references")) {
            JsonNode size = node.path("size");
            if (!node.path("path").isTextual() || !node.path("sha256").isTextual() || !size.canConvertToLong()) {
                throw new Refused("the record holds a reference without path, sha256 and size");
            }
            references.add(new Reference(node.path("path").asText(), node.path("sha256").asText(), size.asLong()));
        }
        List<OutputFile> files = new ArrayList<>();
        for (JsonNode node : answer.path("files")) {
            if (!node.path("path").isTextual() || !node.path("content").isTextual()) {
                throw new Refused("the record holds a file without path and content");
            }
            try {
                files.add(new OutputFile(node.path("path").asText(),
                        Base64.getDecoder().decode(node.path("content").asText())));
            } catch (IllegalArgumentException notBase64) {
                throw new Refused("the record's file " + node.path("path").asText() + " is not base64");
            }
        }
        return new Outputs(references, files);
    }

    // --- helpers -----------------------------------------------------------------------------------------

    private List<String> pathspecs() {
        return outputs.stream().map(glob -> ":(glob)" + glob).toList();
    }

    private boolean isReference(String path) {
        return path.startsWith(refs + "/") && path.endsWith(SUFFIX) && path.length() > refs.length() + 1 + SUFFIX.length();
    }

    /**
     * Refuses a path that a symbolic link would lead out of the checkout, or onto another file: no
     * directory on the way and not the file itself may be a link.
     */
    private void contained(Path real, String path) throws Refused, IOException {
        Path at = real;
        for (String segment : path.split("/")) {
            at = at.resolve(segment);
            if (Files.isSymbolicLink(at)) {
                throw new Refused("the record's path " + path + " goes through a symbolic link (" + real.relativize(at)
                        + ")");
            }
            if (!Files.exists(at, java.nio.file.LinkOption.NOFOLLOW_LINKS)) {
                break;
            }
        }
        if (!root.resolve(path).normalize().toAbsolutePath().startsWith(root.toAbsolutePath().normalize())) {
            throw new Refused("the record's path " + path + " is outside the checkout");
        }
    }

    private void check(String path) throws Refused {
        if (!safe(path)) {
            throw new Refused("the record names an unsafe path: " + path);
        }
        if (!matchesOutputs(path)) {
            throw new Refused("the record names " + path + ", which is not an output of this render");
        }
    }

    boolean matchesOutputs(String path) {
        for (Pattern matcher : matchers) {
            if (matcher.matcher(path).matches()) {
                return true;
            }
        }
        return false;
    }

    private static void put(Map<String, byte[]> wanted, String path, byte[] bytes) throws Refused {
        if (wanted.put(path, bytes) != null) {
            throw new Refused("the record names " + path + " twice");
        }
    }

    /**
     * Relative, with / between directories, no empty, {@code .} or {@code ..} segment, and nothing in
     * git's own files ({@code .git*}), {@code node_modules} or {@code .config}.
     */
    static boolean safe(String path) {
        if (path.isEmpty() || path.startsWith("/") || path.contains("\\") || path.indexOf('\0') >= 0) {
            return false;
        }
        for (String segment : path.split("/", -1)) {
            String lower = segment.toLowerCase(java.util.Locale.ROOT);
            if (segment.isEmpty() || segment.equals(".") || segment.equals("..") || lower.startsWith(".git")
                    || lower.equals("node_modules") || lower.equals(".config")) {
                return false;
            }
        }
        return true;
    }

    /**
     * A glob as git's {@code :(glob)} magic reads it: {@code **}{@code /} is any number of directories
     * (none too), {@code /**} at the end everything below, {@code *} and {@code ?} stay in one
     * directory. Character classes are refused: the kind's globs use none.
     */
    static Pattern globPattern(String glob) throws Refused {
        if (glob == null || glob.isBlank() || glob.startsWith("/") || glob.contains("\\") || glob.contains("[")
                || glob.startsWith(":")) {
            throw new Refused("--output-glob '" + glob + "' must be a glob relative to the root, without [ ], \\ or "
                    + "pathspec magic");
        }
        StringBuilder regex = new StringBuilder();
        int i = 0;
        while (i < glob.length()) {
            if (glob.startsWith("**/", i) && (i == 0 || glob.charAt(i - 1) == '/')) {
                regex.append("(?:.*/)?");
                i += 3;
            } else if (glob.startsWith("**", i) && i + 2 == glob.length() && (i == 0 || glob.charAt(i - 1) == '/')) {
                regex.append(".*");
                i += 2;
            } else if (glob.charAt(i) == '*') {
                regex.append("[^/]*");
                i++;
            } else if (glob.charAt(i) == '?') {
                regex.append("[^/]");
                i++;
            } else {
                regex.append(Pattern.quote(String.valueOf(glob.charAt(i))));
                i++;
            }
        }
        return Pattern.compile(regex.toString());
    }

    private byte[] read(String path) throws Refused {
        try {
            return Files.readAllBytes(root.resolve(path));
        } catch (IOException e) {
            throw new Refused(path + " cannot be read: " + e.getMessage());
        }
    }

    private static Git.Result must(Git.Result result, String what) throws Git.Failure {
        if (!result.ok()) {
            throw new Git.Failure("`git " + what + "` failed: " + Git.said(result));
        }
        return result;
    }

    private static boolean writeIfDifferent(Path file, byte[] bytes) throws IOException {
        if (Files.isRegularFile(file) && Arrays.equals(Files.readAllBytes(file), bytes)) {
            return false;
        }
        Files.createDirectories(file.getParent());
        Path temp = Files.createTempFile(file.getParent(), "." + file.getFileName(), ".tmp");
        try {
            Files.write(temp, bytes);
            Files.move(temp, file, StandardCopyOption.REPLACE_EXISTING);
        } finally {
            Files.deleteIfExists(temp);
        }
        return true;
    }

    private static void pruneEmptyDirectories(Path dir) throws IOException {
        if (!Files.isDirectory(dir)) {
            return;
        }
        try (DirectoryStream<Path> entries = Files.newDirectoryStream(dir)) {
            for (Path entry : entries) {
                if (Files.isDirectory(entry, java.nio.file.LinkOption.NOFOLLOW_LINKS)) {
                    pruneEmptyDirectories(entry);
                    try (DirectoryStream<Path> left = Files.newDirectoryStream(entry)) {
                        if (!left.iterator().hasNext()) {
                            Files.delete(entry);
                        }
                    }
                }
            }
        }
    }

    private static void deleteTree(Path dir) {
        try (var walk = Files.walk(dir)) {
            walk.sorted(java.util.Comparator.reverseOrder()).forEach(p -> {
                try {
                    Files.deleteIfExists(p);
                } catch (IOException ignored) {
                    // a scratch index left in the temp directory harms nothing
                }
            });
        } catch (IOException ignored) {
            // as above
        }
    }

    static String sha256(String text) {
        return sha256(text.getBytes(StandardCharsets.UTF_8));
    }

    static String sha256(byte[] bytes) {
        return HexFormat.of().formatHex(digest().digest(bytes));
    }

    static String sha256(Path file) throws IOException {
        MessageDigest digest = digest();
        try (InputStream in = Files.newInputStream(file)) {
            byte[] buffer = new byte[64 * 1024];
            int read;
            while ((read = in.read(buffer)) >= 0) {
                digest.update(buffer, 0, read);
            }
        }
        return HexFormat.of().formatHex(digest.digest());
    }

    private static MessageDigest digest() {
        try {
            return MessageDigest.getInstance("SHA-256");
        } catch (NoSuchAlgorithmException e) {
            throw new IllegalStateException("this JDK has no SHA-256", e);
        }
    }

    /** The first {@code limit} items, and how many more there are. */
    static String some(List<String> items, int limit) {
        List<String> shown = items.subList(0, Math.min(limit, items.size()));
        return String.join(", ", shown) + (items.size() > limit ? " and " + (items.size() - limit) + " more" : "");
    }
}
