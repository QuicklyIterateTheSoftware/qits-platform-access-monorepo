package eu.wohlben.qits.cli.access.report.locate;

import java.util.ArrayList;
import java.util.List;

/**
 * Go source as tokens, by hand and character by character: identifiers, numbers, literals and single
 * punctuation characters, each with its line. Comments are stepped over, and so is every bracket
 * inside a string, a raw string or a rune literal. A string's value is kept, unescaped for the simple
 * escapes, as the locator matches subtest names against it. No parser, so the native binary gains
 * nothing.
 */
final class GoScanner {

    private final String s;
    private final int n;
    private int i;
    private int line = 1;

    private GoScanner(String source) {
        this.s = source;
        this.n = source.length();
    }

    static List<Token> scan(String source) {
        return new GoScanner(source).tokens();
    }

    private List<Token> tokens() {
        List<Token> out = new ArrayList<>();
        while (i < n) {
            char c = s.charAt(i);
            if (c == '\n') {
                line++;
                i++;
            } else if (Character.isWhitespace(c)) {
                i++;
            } else if (c == '/' && at(i + 1) == '/') {
                while (i < n && s.charAt(i) != '\n') {
                    i++;
                }
            } else if (c == '/' && at(i + 1) == '*') {
                blockComment();
            } else if (c == '`') {
                out.add(raw());
            } else if (c == '"' || c == '\'') {
                out.add(quoted(c));
            } else if (Character.isLetter(c) || c == '_') {
                int start = i;
                while (i < n && (Character.isLetterOrDigit(s.charAt(i)) || s.charAt(i) == '_')) {
                    i++;
                }
                out.add(new Token(Token.Kind.IDENT, s.substring(start, i), line, null));
            } else if (Character.isDigit(c) || c == '.' && Character.isDigit(at(i + 1))) {
                int start = i;
                while (i < n && (Character.isLetterOrDigit(s.charAt(i)) || s.charAt(i) == '.'
                        || s.charAt(i) == '_')) {
                    i++;
                }
                out.add(new Token(Token.Kind.NUMBER, s.substring(start, i), line, null));
            } else {
                out.add(Token.symbol(c, line));
                i++;
            }
        }
        return out;
    }

    private char at(int index) {
        return index < n ? s.charAt(index) : '\0';
    }

    private void blockComment() {
        i += 2;
        while (i < n && !(s.charAt(i) == '*' && at(i + 1) == '/')) {
            if (s.charAt(i) == '\n') {
                line++;
            }
            i++;
        }
        i = Math.min(n, i + 2);
    }

    /** A raw string, to its closing backquote, over lines; its value as written. */
    private Token raw() {
        int start = line;
        i++;
        StringBuilder value = new StringBuilder();
        while (i < n && s.charAt(i) != '`') {
            char c = s.charAt(i);
            if (c == '\n') {
                line++;
            }
            if (c != '\r') {
                value.append(c);
            }
            i++;
        }
        i = Math.min(n, i + 1);
        return new Token(Token.Kind.STRING, null, start, List.of(value.toString()));
    }

    /** A string or rune literal; one left open ends at the line's end, as the compiler would complain there. */
    private Token quoted(char quote) {
        int start = line;
        i++;
        StringBuilder value = new StringBuilder();
        while (i < n) {
            char c = s.charAt(i);
            if (c == '\n') {
                break;
            }
            i++;
            if (c == '\\') {
                char e = at(i);
                if (i < n && e != '\n') {
                    i++;
                }
                value.append(switch (e) {
                    case 'n' -> '\n';
                    case 't' -> '\t';
                    case 'r' -> '\r';
                    default -> e;
                });
            } else if (c == quote) {
                break;
            } else {
                value.append(c);
            }
        }
        return new Token(Token.Kind.STRING, null, start, List.of(value.toString()));
    }
}
