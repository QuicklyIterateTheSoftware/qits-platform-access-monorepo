package eu.wohlben.qits.cli.access.targets;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.ArrayNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.HelpText;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import eu.wohlben.qits.cli.access.platform.Table;
import eu.wohlben.qits.cli.tui.api.Effect;
import eu.wohlben.qits.cli.tui.api.TuiCommand;
import picocli.CommandLine;

import java.time.Duration;
import java.time.Instant;
import java.time.OffsetDateTime;
import java.time.ZoneId;
import java.time.format.DateTimeFormatter;
import java.time.format.DateTimeParseException;
import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

import static eu.wohlben.qits.cli.access.projects.ProjectsApi.text;
import static eu.wohlben.qits.cli.access.targets.TargetsCommand.cell;

/**
 * {@code qits targets maintenance} (qits-3705): a target's maintenance windows, qits-system's {@code
 * /system/api/targets/{id}/maintenance} doors. While a window holds a target it is granted no new lease;
 * its running leases drain (the default) or, with {@code --end-leases}, are ended when the window
 * starts. {@code start} and {@code end} are the one ad hoc window; {@code schedule add|list|remove} are
 * the recurring ones, which always drain.
 * <p>
 * The static helpers here are also what {@code qits targets list} (the MAINTENANCE column) and {@code
 * qits targets show} (the maintenance rows) print. A target from an older service carries no {@code
 * maintenance} field, and reads as no maintenance at all.
 */
@CommandLine.Command(name = "maintenance", mixinStandardHelpOptions = true,
        subcommands = {TargetMaintenanceCommand.StartCommand.class, TargetMaintenanceCommand.EndCommand.class,
                TargetMaintenanceCommand.ScheduleCommand.class},
        description = {"A target's maintenance windows. While a window holds a target, it is granted no new "
                + "lease; its running leases finish (drain, the default) or are ended when the window starts "
                + "(--end-leases). `start` and `end` set and end the target's one ad hoc window, now or from a "
                + "time, until a time or until ended; `schedule add|list|remove` are its recurring windows "
                + "(days of the week, a start and an end in a time zone), which always drain.",
                "`qits targets list` and `qits targets show` say which window holds a target, until when, and "
                        + "when its schedules next start."},
        footerHeading = "%nNotes:%n",
        footer = {"- start, end, schedule add and schedule remove: " + Doors.MAINTENANCE,
                "- schedule list: " + Doors.READ})
public class TargetMaintenanceCommand implements Runnable {

    @CommandLine.ParentCommand
    TargetsCommand targets;

    @CommandLine.Spec
    CommandLine.Model.CommandSpec spec;

    @Override
    public void run() {
        throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
    }

    // --- reading the options --------------------------------------------------------------------

    private static final Pattern SHORT_DURATION =
            Pattern.compile("(?i)(?:(\\d+)d)?\\s*(?:(\\d+)h)?\\s*(?:(\\d+)m)?");

    /**
     * {@code --until} or {@code --starts-at}: an ISO-8601 instant ({@code 2026-12-17T18:00:00Z}), a date
     * and time with an offset ({@code 2026-12-17T19:00+01:00}), or a duration from {@code from}: {@code
     * 2h}, {@code 90m}, {@code 1d}, {@code 1h30m}, or ISO-8601's {@code PT2H}. Anything else, and a
     * duration of zero, is a usage error naming the option.
     */
    static Instant instant(String option, String given, Instant from) throws CliFailure {
        String value = given == null ? "" : given.strip();
        if (value.isEmpty()) {
            throw new CliFailure(option + " must be an instant such as 2026-12-17T18:00:00Z or a duration such as "
                    + "2h, not blank.", CliFailure.USAGE);
        }
        Duration duration = duration(value);
        if (duration != null) {
            if (duration.isZero() || duration.isNegative()) {
                throw new CliFailure(option + " must be a duration longer than zero, not '" + value + "'.",
                        CliFailure.USAGE);
            }
            return from.plus(duration);
        }
        try {
            return Instant.parse(value);
        } catch (DateTimeParseException notAnInstant) {
            try {
                return OffsetDateTime.parse(value).toInstant();
            } catch (DateTimeParseException notAnOffsetTime) {
                throw new CliFailure(option + " must be an instant such as 2026-12-17T18:00:00Z, or a duration such "
                        + "as 2h, 90m, 1d or 1h30m, not '" + value + "'.", CliFailure.USAGE);
            }
        }
    }

    /** {@code 2h}, {@code 1h30m}, {@code 1d}, {@code PT2H}; null when the value is no duration. */
    static Duration duration(String value) {
        if (value.toUpperCase(Locale.ROOT).startsWith("P")) {
            try {
                return Duration.parse(value);
            } catch (DateTimeParseException notADuration) {
                return null;
            }
        }
        Matcher m = SHORT_DURATION.matcher(value);
        if (!m.matches() || (m.group(1) == null && m.group(2) == null && m.group(3) == null)) {
            return null;
        }
        Duration d = Duration.ZERO;
        if (m.group(1) != null) {
            d = d.plusDays(Long.parseLong(m.group(1)));
        }
        if (m.group(2) != null) {
            d = d.plusHours(Long.parseLong(m.group(2)));
        }
        if (m.group(3) != null) {
            d = d.plusMinutes(Long.parseLong(m.group(3)));
        }
        return d;
    }

    private static final List<String> DAYS =
            List.of("MONDAY", "TUESDAY", "WEDNESDAY", "THURSDAY", "FRIDAY", "SATURDAY", "SUNDAY");

    /**
     * {@code --days}: MON..SUN or MONDAY..SUNDAY, any case, as the service names them: {@code SAT,SUN} is
     * {@code ["SATURDAY", "SUNDAY"]}. A day named twice is sent once; an unknown one is a usage error.
     */
    static List<String> days(List<String> given) throws CliFailure {
        Set<String> days = new LinkedHashSet<>();
        for (String each : given) {
            String value = each == null ? "" : each.strip().toUpperCase(Locale.ROOT);
            String day = value.length() < 3 ? null
                    : DAYS.stream().filter(d -> d.equals(value) || d.substring(0, 3).equals(value)).findFirst()
                    .orElse(null);
            if (day == null) {
                throw new CliFailure("--days takes MON, TUE, WED, THU, FRI, SAT or SUN (or the whole name), not '"
                        + (each == null ? "" : each.strip()) + "'.", CliFailure.USAGE);
            }
            days.add(day);
        }
        return List.copyOf(days);
    }

    private static final Pattern TIME = Pattern.compile("([01]?\\d|2[0-3]):([0-5]\\d)");

    /** {@code --start} and {@code --end}: HH:mm, 00:00 to 23:59; {@code 6:00} is sent as {@code 06:00}. */
    static String time(String option, String given) throws CliFailure {
        String value = given == null ? "" : given.strip();
        Matcher m = TIME.matcher(value);
        if (!m.matches()) {
            throw new CliFailure(option + " must be a time of day as HH:mm, such as 22:00, not '" + value + "'.",
                    CliFailure.USAGE);
        }
        return String.format(Locale.ROOT, "%02d:%s", Integer.parseInt(m.group(1)), m.group(2));
    }

    // --- what list and show print -----------------------------------------------------------------

    private static final DateTimeFormatter SHORT = DateTimeFormatter.ofPattern("MMM d HH:mm z", Locale.ENGLISH);

    /** A time for the list column: {@code Dec 17 18:00 UTC}, in {@code zone}; a dash for nothing. */
    static String shortTime(String value, ZoneId zone) {
        if (value == null || value.isBlank()) {
            return "-";
        }
        try {
            return SHORT.format(Instant.parse(value).atZone(zone));
        } catch (DateTimeParseException notATime) {
            return SafeText.line(value);
        }
    }

    /** The heading of {@code qits targets list}'s column. */
    static final String COLUMN = "MAINTENANCE";

    /**
     * {@code qits targets list}'s MAINTENANCE column: what holds the target now ({@code until Dec 17 18:00
     * UTC (kernel upgrade)}, {@code until ended (…)}, {@code scheduled until …}); else when the next window
     * starts ({@code from …} for an ad hoc window still to start, {@code next …} for the soonest schedule);
     * else a dash, which is also what a target from an older service shows.
     */
    static String column(JsonNode target, ZoneId zone) {
        JsonNode now = target.path("maintenance");
        if (now.path("active").asBoolean(false)) {
            String until = text(now, "until");
            String reason = text(now, "reason");
            return (text(now, "kind").equals("SCHEDULED") ? "scheduled " : "")
                    + (until.isEmpty() ? "until ended" : "until " + shortTime(until, zone))
                    + (reason.isEmpty() ? "" : " (" + Table.cell(reason, 30) + ")");
        }
        JsonNode window = target.path("maintenanceWindow");
        String starts = window.isObject() ? text(window, "startsAt") : "";
        String next = nextScheduled(target);
        Instant from = parsed(starts);
        if (from != null && (next == null || from.isBefore(Instant.parse(next)))) {
            return "from " + shortTime(starts, zone);
        }
        return next == null ? "-" : "next " + shortTime(next, zone);
    }

    /** The instant, or null when the value is blank or no instant. */
    private static Instant parsed(String instant) {
        try {
            return instant == null || instant.isBlank() ? null : Instant.parse(instant);
        } catch (DateTimeParseException notATime) {
            return null;
        }
    }

    /** The soonest {@code nextStartsAt} of the target's schedules; null when it has none. */
    private static String nextScheduled(JsonNode target) {
        Instant soonest = null;
        for (JsonNode schedule : target.path("maintenanceSchedules")) {
            Instant next = parsed(text(schedule, "nextStartsAt"));
            if (next != null && (soonest == null || next.isBefore(soonest))) {
                soonest = next;
            }
        }
        return soonest == null ? null : soonest.toString();
    }

    /**
     * {@code qits targets show}'s rows: {@code maintenance} (whether a window holds it now, which, since
     * and until when, what it does to leases, who set it and why), {@code maintenance window} (the ad hoc
     * window as set, or {@code none}) and {@code maintenance schedules} (one row each, with its next
     * start, or {@code none}). None of them when the target carries no {@code maintenance} field, an older
     * service.
     */
    static List<List<String>> rows(JsonNode target) {
        List<List<String>> rows = new ArrayList<>();
        JsonNode now = target.path("maintenance");
        if (!now.isObject()) {
            return rows;
        }
        rows.add(List.of("maintenance", now(now)));
        JsonNode window = target.path("maintenanceWindow");
        if (!window.isMissingNode()) {
            rows.add(List.of("maintenance window", window.isObject() ? window(window) : "none"));
        }
        JsonNode schedules = target.path("maintenanceSchedules");
        if (schedules.isArray()) {
            if (schedules.isEmpty()) {
                rows.add(List.of("maintenance schedules", "none"));
            }
            String label = "maintenance schedules";
            for (JsonNode schedule : schedules) {
                rows.add(List.of(label, schedule(schedule)));
                label = "";
            }
        }
        return rows;
    }

    /** {@code yes, ad hoc since <t> until <t|ended>, leases drain, set by <who>: <reason>}, or {@code no}. */
    static String now(JsonNode now) {
        if (!now.path("active").asBoolean(false)) {
            return "no";
        }
        boolean scheduled = text(now, "kind").equals("SCHEDULED");
        String until = text(now, "until");
        String leases = text(now, "leases");
        String by = text(now, "startedBy");
        String reason = text(now, "reason");
        return "yes, " + (scheduled ? "scheduled" + (text(now, "scheduleId").isEmpty() ? ""
                : " (" + cell(now, "scheduleId", 40) + ")") : "ad hoc")
                + " since " + Table.time(text(now, "startedAt"))
                + (until.isEmpty() ? ", until ended" : ", until " + Table.time(until))
                + (leases.isEmpty() ? "" : ", leases " + leases.toLowerCase(Locale.ROOT))
                + (by.isEmpty() ? "" : ", set by " + Table.cell(by, 60))
                + (reason.isEmpty() ? "" : ": " + Table.cell(reason, 160));
    }

    /** The ad hoc window: {@code <starts> until <t|ended>, leases drain, active|to start, set by <who> at <t>: <reason>}. */
    static String window(JsonNode window) {
        String until = text(window, "until");
        String leases = text(window, "leases");
        String by = text(window, "setBy");
        String at = text(window, "setAt");
        String reason = text(window, "reason");
        return "from " + Table.time(text(window, "startsAt"))
                + (until.isEmpty() ? " until ended" : " until " + Table.time(until))
                + (leases.isEmpty() ? "" : ", leases " + leases.toLowerCase(Locale.ROOT))
                + (window.path("active").asBoolean(false) ? ", active" : ", not started")
                + (by.isEmpty() ? "" : ", set by " + Table.cell(by, 60) + (at.isEmpty() ? "" : " at " + Table.time(at)))
                + (reason.isEmpty() ? "" : ": " + Table.cell(reason, 160));
    }

    /** One schedule: {@code Sat,Sun 22:00-06:00 Europe/Berlin, next <t>: <reason> (<id>)}. */
    static String schedule(JsonNode schedule) {
        String reason = text(schedule, "reason");
        return dayList(schedule) + " " + cell(schedule, "start", 5) + "-" + cell(schedule, "end", 5) + " "
                + cell(schedule, "zone", 40) + ", next " + Table.time(text(schedule, "nextStartsAt"))
                + (reason.isEmpty() ? "" : ": " + Table.cell(reason, 120)) + " (" + cell(schedule, "id", 40) + ")";
    }

    /** {@code Sat,Sun}, or {@code every day} when the schedule names all seven or none. */
    static String dayList(JsonNode schedule) {
        List<String> days = new ArrayList<>();
        for (JsonNode day : schedule.path("days")) {
            String name = SafeText.line(day.asText());
            days.add(name.length() < 3 ? name
                    : name.substring(0, 1).toUpperCase(Locale.ROOT) + name.substring(1, 3).toLowerCase(Locale.ROOT));
        }
        return days.isEmpty() || days.size() == 7 ? "every day" : String.join(",", days);
    }

    /** The columns of {@code schedule list}. */
    static final List<String> HEADERS = List.of("ID", "DAYS", "START", "END", "ZONE", "NEXT START", "REASON",
            "CREATED BY");

    static List<List<String>> scheduleRows(JsonNode schedules) {
        List<List<String>> rows = new ArrayList<>();
        if (schedules == null) {
            return rows;
        }
        for (JsonNode schedule : schedules) {
            rows.add(List.of(cell(schedule, "id", 36), dayList(schedule), cell(schedule, "start", 5),
                    cell(schedule, "end", 5), cell(schedule, "zone", 40), Table.time(text(schedule, "nextStartsAt")),
                    cell(schedule, "reason", 60), cell(schedule, "createdBy", 40)));
        }
        return rows;
    }

    /** The name a target is called by in a message: the answer's name, else what was given. */
    private static String named(JsonNode answer, String given) {
        String name = answer == null ? "" : text(answer, "name");
        return SafeText.line(name.isEmpty() ? (given == null ? "" : given.strip()) : name);
    }

    // --- start ------------------------------------------------------------------------------------

    @CommandLine.Command(name = "start", mixinStandardHelpOptions = true,
            description = {"Put a target in maintenance: set its ad hoc window, now or from --starts-at, until "
                    + "--until or until `qits targets maintenance end`. While it holds, the target is granted no new "
                    + "lease; its running leases finish (drain), or with --end-leases are ended when the window "
                    + "starts. A target has one ad hoc window: starting another replaces it.",
                    "POST /system/api/targets/{id}/maintenance with {startsAt?, until?, reason?, leases?} (HTTP 200, "
                            + "the target). " + Doors.MAINTENANCE},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets maintenance start --target lab --until 2h --reason 'kernel upgrade'",
                    "  qits targets maintenance start --target lab --starts-at 2026-12-18T22:00:00Z --until 4h",
                    "  qits targets maintenance start --target lab --end-leases",
                    "",
                    "- --until and --starts-at take an instant (2026-12-17T18:00:00Z, or with an offset) or a "
                            + "duration (2h, 90m, 1d, 1h30m, PT2H). A duration in --until counts from --starts-at "
                            + "when given, else from now.",
                    "- Without --end-leases no leases field is sent, which the service reads as DRAIN.",
                    "- HTTP 400: a malformed time, an --until not after the start and now, or a reason over 1024 "
                            + "characters.",
                    "- -o json prints the target as the service answers it."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class StartCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetMaintenanceCommand maintenance;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @CommandLine.Option(names = "--until", paramLabel = "<instant|duration>",
                description = "When the window ends by itself: an instant, or a duration such as 2h. Left out, it "
                        + "holds until `qits targets maintenance end`.")
        String until;

        @CommandLine.Option(names = "--starts-at", paramLabel = "<instant|duration>",
                description = "When the window starts: an instant, or a duration from now such as 30m. Left out, "
                        + "now.")
        String startsAt;

        @CommandLine.Option(names = "--reason", paramLabel = "<text>",
                description = "Why, at most 1024 characters; shown to whoever reads the target.")
        String reason;

        @CommandLine.Option(names = "--end-leases",
                description = "End the target's running leases when the window starts (leases END), rather than "
                        + "letting them finish (DRAIN, the default).")
        boolean endLeases;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            TargetsCommand targets = maintenance.targets;
            boolean json = targets.json();
            Instant now = context.clock().instant();
            ObjectNode body = JsonNodeFactory.instance.objectNode();
            Instant start = null;
            if (startsAt != null) {
                start = instant("--starts-at", startsAt, now);
                body.put("startsAt", start.toString());
            }
            if (until != null) {
                body.put("until", instant("--until", until, start == null ? now : start).toString());
            }
            if (reason != null) {
                body.put("reason", reason);
            }
            if (endLeases) {
                body.put("leases", "END");
            }
            String id = targets.targetId(context, target);
            JsonNode answer = targets.api(context).setTargetMaintenance(id, body);
            if (json) {
                TargetsCommand.Json.print(context.out(), answer);
                return 0;
            }
            String name = named(answer, target);
            JsonNode window = answer == null ? JsonNodeFactory.instance.objectNode() : answer.path("maintenanceWindow");
            JsonNode held = answer == null ? JsonNodeFactory.instance.objectNode() : answer.path("maintenance");
            String windowUntil = text(window, "until");
            String leases = text(window, "leases").isEmpty() ? (endLeases ? "END" : "DRAIN") : text(window, "leases");
            String ending = (windowUntil.isEmpty() ? "until `qits targets maintenance end`"
                    : "until " + Table.time(windowUntil))
                    + (leases.equals("END") ? "; its running leases are ended" : "; its running leases finish")
                    + " and it is granted no new lease.";
            if (held.path("active").asBoolean(false)) {
                context.out().println("Target " + name + " is in maintenance " + ending);
            } else {
                context.out().println("Target " + name + " goes into maintenance at "
                        + Table.time(text(window, "startsAt")) + ", " + ending);
            }
            return 0;
        }
    }

    // --- end --------------------------------------------------------------------------------------

    @CommandLine.Command(name = "end", mixinStandardHelpOptions = true,
            description = {"End a target's ad hoc maintenance window now, whether it is active or still to start. "
                    + "Its schedules stay: `qits targets maintenance schedule remove` removes one.",
                    "DELETE /system/api/targets/{id}/maintenance (HTTP 200, the target). " + Doors.MAINTENANCE},
            footerHeading = HelpText.EXAMPLES,
            footer = {"  qits targets maintenance end --target lab",
                    "",
                    "- A target with no ad hoc window is answered the same, and nothing changes.",
                    "- -o json prints the target as the service answers it."},
            exitCodeListHeading = HelpText.EXIT_CODES,
            exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
    public static class EndCommand extends PlatformCommand {

        @CommandLine.ParentCommand
        TargetMaintenanceCommand maintenance;

        @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                description = "The target's name or id.")
        String target;

        @Override
        protected int execute(CliContext context) throws CliFailure, InterruptedException {
            TargetsCommand targets = maintenance.targets;
            boolean json = targets.json();
            String id = targets.targetId(context, target);
            JsonNode answer = targets.api(context).clearTargetMaintenance(id);
            if (json) {
                TargetsCommand.Json.print(context.out(), answer);
                return 0;
            }
            String name = named(answer, target);
            JsonNode held = answer == null ? JsonNodeFactory.instance.objectNode() : answer.path("maintenance");
            if (held.path("active").asBoolean(false)) {
                String until = text(held, "until");
                context.out().println("Ended target " + name + "'s ad hoc maintenance window. A scheduled window "
                        + "still holds it" + (until.isEmpty() ? "" : ", until " + Table.time(until)) + ".");
            } else {
                context.out().println("Ended target " + name + "'s ad hoc maintenance window: it is out of "
                        + "maintenance.");
            }
            return 0;
        }
    }

    // --- schedule ---------------------------------------------------------------------------------

    @CommandLine.Command(name = "schedule", mixinStandardHelpOptions = true,
            subcommands = {ScheduleCommand.AddCommand.class, ScheduleCommand.ListCommand.class,
                    ScheduleCommand.RemoveCommand.class},
            description = {"A target's recurring maintenance windows: on the given days of the week, from a start "
                    + "to an end time in a time zone. A scheduled window always drains: running leases finish, and "
                    + "nothing new is granted while it holds."},
            footerHeading = "%nNotes:%n",
            footer = {"- add and remove: " + Doors.MAINTENANCE, "- list: " + Doors.READ})
    public static class ScheduleCommand implements Runnable {

        @CommandLine.ParentCommand
        TargetMaintenanceCommand maintenance;

        @CommandLine.Spec
        CommandLine.Model.CommandSpec spec;

        @Override
        public void run() {
            throw new CommandLine.ParameterException(spec.commandLine(), "Name a command.");
        }

        @CommandLine.Command(name = "add", mixinStandardHelpOptions = true,
                description = {"Add a recurring maintenance window to a target: on --days (every day when left "
                        + "out), from --start to --end, local time in --zone. An --end at or before --start ends "
                        + "the next day (22:00 to 06:00 runs over midnight); equal to --start is a whole day.",
                        "POST /system/api/targets/{id}/maintenance/schedules with {days?, start, end, zone, reason?} "
                                + "(HTTP 201, the schedule). " + Doors.MAINTENANCE},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  qits targets maintenance schedule add --target lab --days SAT,SUN --start 22:00 "
                        + "--end 06:00 --zone Europe/Berlin --reason 'nightly backups'",
                        "  qits targets maintenance schedule add --target lab --start 03:00 --end 04:00 --zone UTC",
                        "",
                        "- --days takes MON..SUN or the whole names, any case, comma-separated.",
                        "- HTTP 400: an unknown zone, or a target that holds 32 schedules already.",
                        "- -o json prints the schedule as the service answers it."},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
        public static class AddCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            ScheduleCommand schedule;

            @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                    description = "The target's name or id.")
            String target;

            @CommandLine.Option(names = "--days", paramLabel = "<day>", split = ",",
                    description = "The days a window starts on: MON, TUE, WED, THU, FRI, SAT, SUN. Left out, every "
                            + "day.")
            List<String> days;

            @CommandLine.Option(names = "--start", paramLabel = "<HH:mm>", required = true,
                    description = "When each window starts, local time in --zone.")
            String start;

            @CommandLine.Option(names = "--end", paramLabel = "<HH:mm>", required = true,
                    description = "When each window ends, local time in --zone.")
            String end;

            @CommandLine.Option(names = "--zone", paramLabel = "<IANA zone>", required = true,
                    description = "The time zone the times are read in, such as Europe/Berlin or UTC.")
            String zone;

            @CommandLine.Option(names = "--reason", paramLabel = "<text>", description = "Why, at most 1024 "
                    + "characters.")
            String reason;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                TargetsCommand targets = schedule.maintenance.targets;
                boolean json = targets.json();
                ObjectNode body = JsonNodeFactory.instance.objectNode();
                if (days != null && !days.isEmpty()) {
                    ArrayNode list = body.putArray("days");
                    days(days).forEach(list::add);
                }
                body.put("start", time("--start", start));
                body.put("end", time("--end", end));
                String tz = zone == null ? "" : zone.strip();
                if (tz.isEmpty()) {
                    throw new CliFailure("--zone must name a time zone, such as Europe/Berlin, not blank.",
                            CliFailure.USAGE);
                }
                body.put("zone", tz);
                if (reason != null) {
                    body.put("reason", reason);
                }
                String id = targets.targetId(context, target);
                JsonNode answer = targets.api(context).addTargetMaintenanceSchedule(id, body);
                if (json) {
                    TargetsCommand.Json.print(context.out(), answer);
                    return 0;
                }
                context.out().println("Added maintenance schedule " + cell(answer, "id", 40) + " to target "
                        + SafeText.line(target.strip()) + ": " + dayList(answer) + " " + cell(answer, "start", 5) + "-"
                        + cell(answer, "end", 5) + " " + cell(answer, "zone", 40) + ", next starts "
                        + Table.time(text(answer, "nextStartsAt")) + ".");
                return 0;
            }
        }

        @TuiCommand(effect = Effect.READ)
        @CommandLine.Command(name = "list", mixinStandardHelpOptions = true,
                description = {"A target's recurring maintenance windows, oldest first: each one's id, days, start, "
                        + "end, zone, next start, reason and who added it.",
                        "GET /system/api/targets/{id}/maintenance/schedules. " + Doors.READ},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  qits targets maintenance schedule list --target lab",
                        "  qits targets maintenance schedule list --target lab -o json"},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
        public static class ListCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            ScheduleCommand schedule;

            @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                    description = "The target's name or id.")
            String target;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                TargetsCommand targets = schedule.maintenance.targets;
                boolean json = targets.json();
                String id = targets.targetId(context, target);
                JsonNode answer = targets.api(context).maintenanceSchedules(id);
                if (json) {
                    TargetsCommand.Json.print(context.out(), answer);
                    return 0;
                }
                List<List<String>> rows = scheduleRows(answer);
                if (rows.isEmpty()) {
                    context.out().println("Target " + SafeText.line(target.strip()) + " has no maintenance schedules.");
                    return 0;
                }
                Table.print(context.out(), "", HEADERS, rows);
                return 0;
            }
        }

        @CommandLine.Command(name = "remove", mixinStandardHelpOptions = true,
                description = {"Remove one of a target's recurring maintenance windows. A window of it that holds "
                        + "the target now ends with it.",
                        "DELETE /system/api/targets/{id}/maintenance/schedules/{scheduleId} (HTTP 204). "
                                + Doors.MAINTENANCE},
                footerHeading = HelpText.EXAMPLES,
                footer = {"  qits targets maintenance schedule remove --target lab "
                        + "--schedule 3f2a9c1e-0000-4000-8000-000000000003",
                        "", "- `qits targets maintenance schedule list` shows each schedule's id. HTTP 404: no such "
                        + "schedule on that target."},
                exitCodeListHeading = HelpText.EXIT_CODES,
                exitCodeList = {HelpText.DONE, HelpText.REFUSED, HelpText.USAGE})
        public static class RemoveCommand extends PlatformCommand {

            @CommandLine.ParentCommand
            ScheduleCommand schedule;

            @CommandLine.Option(names = "--target", paramLabel = "<name|id>", required = true,
                    description = "The target's name or id.")
            String target;

            @CommandLine.Option(names = "--schedule", paramLabel = "<id>", required = true,
                    description = "The schedule's id.")
            String scheduleId;

            @Override
            protected int execute(CliContext context) throws CliFailure, InterruptedException {
                TargetsCommand targets = schedule.maintenance.targets;
                boolean json = targets.json();
                String wanted = scheduleId == null ? "" : scheduleId.strip();
                if (wanted.isEmpty()) {
                    throw new CliFailure("Name the schedule: --schedule <id> (`qits targets maintenance schedule "
                            + "list` shows it).", CliFailure.USAGE);
                }
                String id = targets.targetId(context, target);
                targets.api(context).removeTargetMaintenanceSchedule(id, wanted);
                if (!json) {
                    context.out().println("Removed maintenance schedule " + SafeText.line(wanted) + " from target "
                            + SafeText.line(target.strip()) + ".");
                }
                return 0;
            }
        }
    }
}
