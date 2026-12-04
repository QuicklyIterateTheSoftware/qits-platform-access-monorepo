package eu.wohlben.qits.cli.access.report.locate;

import eu.wohlben.qits.cli.access.report.LineRange;
import eu.wohlben.qits.cli.access.report.TestCaseLocator;
import eu.wohlben.qits.cli.access.report.TestCoordinates;

import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.Optional;

/**
 * A Go test in its {@code _test.go}: the {@code func TestX(} declaration to its closing brace. For a
 * subtest ({@code TestX/sub_case}) each further segment narrows that to the {@code t.Run("sub case", ...)}
 * call whose literal name {@code go test} spells as the segment (spaces as underscores, a {@code #01}
 * suffix for a repeated name ignored); a subtest whose name is not a literal there (a table's
 * {@code tc.name}) stays at the nearest test that is. No such function, or more than one, locates
 * nothing.
 */
public final class GoTestCaseLocator implements TestCaseLocator {

    @Override
    public boolean supports(String language, String tool) {
        return "go".equals(language) && "gotestsum".equals(tool);
    }

    @Override
    public Optional<LineRange> locate(Path root, TestCoordinates test) {
        try {
            return find(root, test);
        } catch (Exception | StackOverflowError unreadable) {
            return Optional.empty();
        }
    }

    private static Optional<LineRange> find(Path root, TestCoordinates test) throws Exception {
        String name = test.testName();
        if (name == null || name.isBlank()) {
            return Optional.empty();
        }
        String[] segments = name.split("/", -1);
        Optional<String> source = SourceFiles.read(root, test.file());
        if (source.isEmpty()) {
            return Optional.empty();
        }
        List<Token> tokens = GoScanner.scan(source.get());
        int[] partner = Brackets.match(tokens);
        if (partner == null) {
            return Optional.empty();
        }
        List<int[]> functions = new ArrayList<>();
        for (int k = 0; k + 2 < tokens.size(); k++) {
            if (tokens.get(k).isIdent("func") && tokens.get(k + 1).isIdent(segments[0]) && tokens.get(k + 2).is('(')) {
                int body = partner[k + 2] + 1;
                while (body < tokens.size() && !tokens.get(body).is('{')) {
                    body++;
                }
                if (body < tokens.size()) {
                    functions.add(new int[]{k, partner[body]});
                }
            }
        }
        if (functions.size() != 1) {
            return Optional.empty();
        }
        int from = functions.getFirst()[0];
        int to = functions.getFirst()[1];
        for (int s = 1; s < segments.length; s++) {
            int[] run = subtest(tokens, partner, from, to, segments[s]);
            if (run == null) {
                break;
            }
            from = run[0];
            to = run[1];
        }
        return Optional.of(new LineRange(tokens.get(from).line(), tokens.get(to).line()));
    }

    /**
     * The one {@code .Run("name", ...)} in {@code (from, to)} whose name {@code go test} spells as
     * {@code segment}: the index of {@code Run} and of its closing parenthesis; null for none or several.
     */
    private static int[] subtest(List<Token> tokens, int[] partner, int from, int to, String segment) {
        String wanted = segment.replaceFirst("#\\d{2,}$", "");
        int[] found = null;
        int count = 0;
        for (int k = from + 1; k + 3 < to; k++) {
            if (tokens.get(k - 1).is('.') && tokens.get(k).isIdent("Run") && tokens.get(k + 1).is('(')
                    && tokens.get(k + 2).kind() == Token.Kind.STRING && tokens.get(k + 3).is(',')
                    && spelled(tokens.get(k + 2).parts().getFirst()).equals(wanted)) {
                found = new int[]{k, partner[k + 1]};
                count++;
            }
        }
        return count == 1 ? found : null;
    }

    /** A subtest name as {@code go test} reports it: spaces as underscores, unprintable characters quoted. */
    static String spelled(String name) {
        StringBuilder out = new StringBuilder();
        name.codePoints().forEach(cp -> {
            if (Character.isWhitespace(cp)) {
                out.append('_');
            } else if (Character.isISOControl(cp)) {
                out.append(String.format("\\x%02x", cp));
            } else {
                out.appendCodePoint(cp);
            }
        });
        return out.toString();
    }
}
