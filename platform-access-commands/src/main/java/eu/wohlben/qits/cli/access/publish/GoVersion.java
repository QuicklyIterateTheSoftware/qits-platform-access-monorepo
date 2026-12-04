package eu.wohlben.qits.cli.access.publish;

import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * A release version in Go's spelling (epic qits-3101): calver {@code YYYY.MDD.HMMSS} becomes
 * {@code v0.YYYYMMDD.HMMSS}. Month and day are padded inside the date number; the time part stays
 * unpadded, because semver forbids leading zeros: {@code 2026.1204.81632} is
 * {@code v0.20261204.81632}, never {@code v0.20261204.081632}. No {@code /vN} path ever follows,
 * since the major version is always 0.
 */
final class GoVersion {

    private static final Pattern CALVER = Pattern.compile("([1-9][0-9]{3})\\.([1-9][0-9]{2,3})\\.(0|[1-9][0-9]*)");

    private GoVersion() {
    }

    /** {@code v0.<YYYYMMDD>.<time>}, or a refusal naming what is wrong with {@code calver}. */
    static String of(String calver) {
        Matcher m = CALVER.matcher(calver);
        if (!m.matches()) {
            throw CliException.policy("--version '" + calver + "' is not a release version (YYYY.MDD.HMMSS, "
                    + "for example 2026.1204.81632); the Go version v0.YYYYMMDD.HMMSS is made from it here");
        }
        String monthDay = m.group(2);
        int month = Integer.parseInt(monthDay.substring(0, monthDay.length() - 2));
        int day = Integer.parseInt(monthDay.substring(monthDay.length() - 2));
        if (month < 1 || month > 12 || day < 1 || day > 31) {
            throw CliException.policy("--version '" + calver + "' has no valid month and day in '" + monthDay + "'");
        }
        return "v0." + m.group(1) + String.format("%02d%02d", month, day) + "." + m.group(3);
    }
}
