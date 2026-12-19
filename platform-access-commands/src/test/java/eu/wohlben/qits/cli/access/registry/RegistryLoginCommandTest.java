package eu.wohlben.qits.cli.access.registry;

import eu.wohlben.qits.cli.access.FakeIdp;
import eu.wohlben.qits.cli.access.FakePlatform;
import eu.wohlben.qits.cli.access.FakeTime;
import eu.wohlben.qits.cli.access.AccessCli;
import eu.wohlben.qits.cli.access.platform.PlatformCommand;
import picocli.CommandLine;
import eu.wohlben.qits.cli.access.idp.TokenClient;
import eu.wohlben.qits.cli.access.platform.CliContext;
import eu.wohlben.qits.cli.access.session.Session;
import eu.wohlben.qits.cli.access.session.SessionFile;
import eu.wohlben.qits.cli.access.session.Times;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.PrintStream;
import java.io.PrintWriter;
import java.nio.file.attribute.PosixFilePermissions;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.time.Instant;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Optional;

import static org.assertj.core.api.Assertions.assertThat;

/** {@code qits registry-login} as a person types it, against a fake qits-artifacts and qits-mirror. */
class RegistryLoginCommandTest {

    private static final Instant T0 = Instant.parse("2026-10-27T10:00:00Z");

    @TempDir
    Path home;

    private FakeIdp idp;
    private FakePlatform platform;
    private FakeTime time;
    private final Map<String, String> env = new HashMap<>();

    record Result(int exit, String out, String err) {
    }

    @BeforeEach
    void start() throws Exception {
        idp = new FakeIdp();
        platform = new FakePlatform();
        time = new FakeTime(T0);
        env.put("HOME", home.toString());
        env.put("XDG_CONFIG_HOME", home.resolve(".config").toString());
        env.put("QITS_ARTIFACTS_URL", platform.url());
        env.put("QITS_MIRROR_URL", platform.url());
        new SessionFile(home.resolve(".config/qits")).write(new Session(idp.url(), "qits-cli",
                FakeIdp.SECRET + "access-0", T0.plus(Duration.ofMinutes(10)), idp.issueRefreshToken(),
                T0.plus(Duration.ofDays(30))));
        platform.answer("GET", "/artifacts/api/repositories", """
                {"repositories":[{"name":"npm","type":"npm-packages"},{"name":"maven","type":"maven-packages"},
                 {"name":"qits","type":"oci-images"}]}""");
        platform.answer("GET", "/artifacts/api/mirror/repositories", """
                {"repositories":[{"name":"central","type":"maven-proxy"},{"name":"npmjs","type":"npm-proxy"}]}""");
    }

    @AfterEach
    void stop() {
        platform.close();
        idp.close();
    }

    /** The qits binary the command believes it runs from; empty, as in any JVM, unless a test sets it. */
    private Optional<Path> binary = Optional.empty();

    /** Whether the command finds a qits session-daemon running. */
    private boolean daemon = false;

    /** Whether `systemctl --user show-environment` answers 0. */
    private boolean systemd = false;

    /** Every systemctl command the command ran, in order; no test reaches the real one. */
    private final List<List<String>> systemctl = new ArrayList<>();

    /** The exit code each systemctl command after the probe answers. */
    private int systemctlExit = 0;

    /** What `docker info --format {{.OperatingSystem}}` answers; empty: docker does not answer. */
    private Optional<String> dockerOs = Optional.of("Ubuntu 24.04.1 LTS");

    /** Every format the command asked docker info for; no test reaches a real docker. */
    private final List<String> dockerAsked = new ArrayList<>();

    /**
     * The temporary directories --configure refuses. None by default: every test's home is under the
     * real /tmp, and the tests that prove the refusal name their own.
     */
    private List<Path> temporary = List.of();

    private Result run(String... args) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        CliContext context = new CliContext(Map.copyOf(env), InputStream.nullInputStream(),
                new PrintStream(out, true, StandardCharsets.UTF_8), new PrintStream(err, true, StandardCharsets.UTF_8),
                time, time, TokenClient::new, stop -> { });
        CommandLine cli = new CommandLine(new AccessCli(), new CommandLine.IFactory() {
            @Override
            public <K> K create(Class<K> type) throws Exception {
                K made = CommandLine.defaultFactory().create(type);
                if (made instanceof PlatformCommand command) {
                    command.useContext(context);
                }
                if (made instanceof RegistryLoginCommand login) {
                    Optional<Path> self = binary;
                    login.binary = () -> self;
                    boolean running = daemon;
                    login.daemonRunning = store -> running;
                    login.systemctl = argv -> {
                        systemctl.add(argv);
                        if (argv.equals(SessionDaemonUnit.PROBE)) {
                            return new SessionDaemonUnit.Ran(systemd ? 0 : 1, "");
                        }
                        return new SessionDaemonUnit.Ran(systemctlExit, systemctlExit == 0 ? "" : "Failed to connect");
                    };
                    List<Path> scratch = temporary;
                    login.temporaryDirectories = environment -> scratch;
                    Optional<String> os = dockerOs;
                    login.dockerInfo = (environment, format) -> {
                        dockerAsked.add(format);
                        return os;
                    };
                }
                return made;
            }
        });
        cli.setOut(new PrintWriter(context.out(), true, StandardCharsets.UTF_8));
        cli.setErr(new PrintWriter(context.err(), true, StandardCharsets.UTF_8));
        int exit = cli.execute(args);
        Result result = new Result(exit, out.toString(StandardCharsets.UTF_8), err.toString(StandardCharsets.UTF_8));
        assertThat(result.out() + result.err()).doesNotContain(FakeIdp.SECRET);
        return result;
    }

    private String key() {
        return "//" + platform.url().substring("http://".length());
    }

    @Test
    void configureWritesTheRegistriesThePlatformLists() throws Exception {
        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isZero();
        assertThat(result.out()).contains("Updated " + home.resolve(".npmrc"))
                .contains("Updated " + home.resolve(".m2/settings.xml"));
        assertThat(Files.readString(home.resolve(".npmrc")))
                .contains(key() + "/artifacts/npm/npm/:_authToken=" + FakeIdp.SECRET)
                .contains(key() + "/artifacts/npm/npmjs/:_authToken=" + FakeIdp.SECRET)
                .doesNotContain("central").doesNotContain("qits/");
        assertThat(Files.readString(home.resolve(".m2/settings.xml")))
                .contains("<url>" + platform.url() + "/artifacts/maven/maven</url>")
                .contains("Bearer " + FakeIdp.SECRET);
        assertThat(home.resolve(".config/qits/registries.json")).exists();
        assertThat(platform.requests("GET", "/artifacts/api/repositories").getFirst().authorization())
                .startsWith("Bearer " + FakeIdp.SECRET);
        // Ten minutes left is more than the five a registry needs: no refresh.
        assertThat(idp.grants("refresh_token")).isZero();
    }

    @Test
    void aShortLivedTokenIsRefreshedFirst() throws Exception {
        time.jump(Duration.ofMinutes(7));

        assertThat(run("registry-login", "--configure").exit()).isZero();

        assertThat(idp.grants("refresh_token")).isEqualTo(1);
    }

    @Test
    void anUnreadableListFallsBackToTheDefaults() throws Exception {
        platform.answer("GET", "/artifacts/api/mirror/repositories", 500, "{}");

        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isZero();
        assertThat(result.err()).contains("using the default registries");
        assertThat(Files.readString(home.resolve(".npmrc"))).contains(key() + "/artifacts/npm/npmjs/:_authToken=");
    }

    @Test
    void withoutConfigureItRefreshesTheSetUpFilesOnce() throws Exception {
        assertThat(run("registry-login").exit()).isEqualTo(2);

        run("registry-login", "--configure");
        Files.writeString(home.resolve(".npmrc"), Files.readString(home.resolve(".npmrc"))
                .replace(FakeIdp.SECRET + "access-0", FakeIdp.SECRET + "stale"));
        Result again = run("registry-login");

        assertThat(again.exit()).isZero();
        assertThat(again.out()).contains("Updated " + home.resolve(".npmrc"))
                .contains("Up to date: " + home.resolve(".m2/settings.xml"));
        assertThat(Files.readString(home.resolve(".npmrc"))).doesNotContain("stale");
        // The list is read only by --configure.
        assertThat(platform.requests("GET", "/artifacts/api/repositories")).hasSize(1);
    }

    @Test
    void aDryRunPrintsARedactedDiffAndWritesNothing() throws Exception {
        Files.writeString(home.resolve(".npmrc"), "//registry.dev.localhost:8080/artifacts/npm/npm/:_auth="
                + FakeIdp.SECRET + "basic\n");

        Result result = run("registry-login", "--configure", "--remove-stale", "--dry-run");

        assertThat(result.exit()).isZero();
        assertThat(result.out()).contains("--- " + home.resolve(".npmrc") + "\n+++ " + home.resolve(".npmrc"))
                .contains("-//registry.dev.localhost:8080/artifacts/npm/npm/:_auth=<token>")
                .contains("+" + key() + "/artifacts/npm/npm/:_authToken=<token>")
                .contains("--- " + home.resolve(".m2/settings.xml"));
        assertThat(Files.readString(home.resolve(".npmrc"))).contains("dev.localhost");
        assertThat(home.resolve(".m2")).doesNotExist();
        assertThat(home.resolve(".config/qits/registries.json")).doesNotExist();
    }

    @Test
    void aDryRunWithNothingToDoSaysSo() {
        run("registry-login", "--configure");

        Result result = run("registry-login", "--dry-run");

        assertThat(result.exit()).isZero();
        assertThat(result.out()).isEqualTo("No changes\n");
    }

    @Test
    void itIsAWorkstationCommand() {
        env.put("QITS_TOKEN", FakeIdp.SECRET + "workspace");

        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("for a workstation");
        assertThat(home.resolve(".npmrc")).doesNotExist();
    }

    // ---------------------------------------------------------------- a one-off login (qits-3660)

    private Path registries() {
        return home.resolve(".config/qits/registries.json");
    }

    @Test
    void urlFlagsNeedConfigureOrAFile() {
        Result result = run("registry-login", "--artifacts-url", platform.url());

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("--artifacts-url and --mirror-url need --configure");
    }

    @Test
    void pathFlagsWithoutConfigureWriteOnlyThoseFilesAndRecordNothing() throws Exception {
        Path npmrc = home.resolve("scratch/npmrc");
        Path settings = home.resolve("scratch/settings.xml");

        Result result = run("registry-login", "--npmrc", npmrc.toString(), "--maven-settings", settings.toString());

        assertThat(result.exit()).isZero();
        assertThat(Files.readString(npmrc)).contains(key() + "/artifacts/npm/npm/:_authToken=" + FakeIdp.SECRET);
        assertThat(Files.readString(settings)).contains("Bearer " + FakeIdp.SECRET);
        assertThat(registries()).doesNotExist();
        assertThat(home.resolve(".npmrc")).doesNotExist();
        assertThat(home.resolve(".m2")).doesNotExist();
        assertThat(dockerConfig()).doesNotExist();
        assertThat(result.out()).contains("Updated " + npmrc).contains("Updated " + settings)
                .contains("One-off login: nothing recorded, and `qits session-daemon` does not renew it. The token in "
                        + npmrc + " and " + settings + " stops working at "
                        + Times.local(T0.plus(Duration.ofMinutes(10))) + "; run this again for a new one.")
                .doesNotContain("Docker:").doesNotContain("The token is good until");
        // A one-off is never renewed, so there is no daemon to advise on, and systemd is not asked.
        assertThat(result.err()).doesNotContain("session-daemon");
        assertThat(systemctl).isEmpty();
    }

    @Test
    void aOneOffLeavesTheRecordedSetupAsItIs() throws Exception {
        run("registry-login", "--configure");
        byte[] recorded = Files.readAllBytes(registries());
        String npmrcBefore = Files.readString(home.resolve(".npmrc"));

        Path scratch = home.resolve("scratch/settings.xml");
        Result result = run("registry-login", "--maven-settings", scratch.toString());

        assertThat(result.exit()).isZero();
        assertThat(Files.readString(scratch)).contains("Bearer " + FakeIdp.SECRET);
        assertThat(Files.readAllBytes(registries())).isEqualTo(recorded);
        assertThat(Files.readString(home.resolve(".npmrc"))).isEqualTo(npmrcBefore);
        assertThat(result.out()).doesNotContain(home.resolve(".npmrc").toString()).doesNotContain("Replaced");
        // A plain run afterwards still renews the recorded files, never the scratch one.
        Files.writeString(scratch, Files.readString(scratch).replace(FakeIdp.SECRET + "access-0", FakeIdp.SECRET + "old"));
        assertThat(run("registry-login").out()).doesNotContain(scratch.toString());
        assertThat(Files.readString(scratch)).contains(FakeIdp.SECRET + "old");
    }

    @Test
    void aOneOffDryRunWritesNothing() {
        Path npmrc = home.resolve("scratch/npmrc");

        Result result = run("registry-login", "--npmrc", npmrc.toString(), "--dry-run");

        assertThat(result.exit()).isZero();
        assertThat(result.out()).contains("+++ " + npmrc).contains("One-off login: nothing recorded");
        assertThat(npmrc).doesNotExist();
        assertThat(registries()).doesNotExist();
    }

    @Test
    void aOneOffGoLoginWritesTheNamedGoFilesOnly() throws Exception {
        env.put("QITS_URL_LANDING", "https://qits.example.test");
        Path netrc = home.resolve("scratch/netrc");

        Result netrcOnly = run("registry-login", "--netrc", netrc.toString());

        assertThat(netrcOnly.exit()).isZero();
        assertThat(Files.readString(netrc)).contains("login oauth2 password " + FakeIdp.SECRET);
        assertThat(home.resolve(".config/go/env")).doesNotExist();
        assertThat(home.resolve(".npmrc")).doesNotExist();
        assertThat(netrcOnly.out()).contains("; the token for go in " + netrc).doesNotContain("npm registries")
                .doesNotContain("Maven:");

        Path goEnv = home.resolve("scratch/goenv");
        Result both = run("registry-login", "--go-env", goEnv.toString(), "--netrc", netrc.toString());

        assertThat(both.exit()).isZero();
        assertThat(Files.readString(goEnv)).contains("GONOSUMDB=qits.example.test");
        assertThat(registries()).doesNotExist();

        Path goEnvOnly = home.resolve("scratch/goenv-only");
        Result envOnly = run("registry-login", "--go-env", goEnvOnly.toString());
        assertThat(envOnly.exit()).isZero();
        assertThat(goEnvOnly).exists();
        assertThat(envOnly.out()).contains("Go: GOPROXY=").doesNotContain("the token for go in")
                .contains("One-off login: nothing recorded, and `qits session-daemon` does not renew it.\n");
    }

    @Test
    void aOneOffDockerLoginWritesTheNamedConfig() throws Exception {
        Path docker = home.resolve("scratch/docker.json");

        Result result = run("registry-login", "--docker-config", docker.toString());

        assertThat(result.exit()).isZero();
        assertThat(Files.readString(docker)).contains("\"" + registryHost() + "\": \"qits\"");
        assertThat(dockerConfig()).doesNotExist();
        assertThat(home.resolve(".npmrc")).doesNotExist();
        assertThat(registries()).doesNotExist();
        assertThat(result.out()).contains("Docker: " + registryHost());
    }

    @Test
    void configureRefusesAPathInsideATemporaryDirectory() throws Exception {
        Path scratch = home.resolve("scratch");
        temporary = List.of(scratch);

        for (String option : List.of("--npmrc", "--maven-settings", "--go-env", "--netrc", "--docker-config")) {
            Result result = run("registry-login", "--configure", option, scratch.resolve("file").toString());

            assertThat(result.exit()).as(option).isEqualTo(2);
            assertThat(result.err()).contains("--configure records " + option + " " + scratch.resolve("file"))
                    .contains("inside the temporary directory " + scratch)
                    .contains("drop --configure: the path options then write the token once and record nothing");
        }
        assertThat(scratch).doesNotExist();
        assertThat(registries()).doesNotExist();
        assertThat(home.resolve(".npmrc")).doesNotExist();

        // The same file without --configure is the one-off form, and is written.
        assertThat(run("registry-login", "--npmrc", scratch.resolve("npmrc").toString()).exit()).isZero();
        assertThat(scratch.resolve("npmrc")).exists();
        // And --configure outside it is fine.
        assertThat(run("registry-login", "--configure", "--npmrc", home.resolve("npmrc").toString()).exit()).isZero();
    }

    @Test
    void theTemporaryDirectoriesAreTmpdirTmpVarTmpAndTheJvms() {
        assertThat(RegistryLoginCommand.temporaryDirectories(Map.of("TMPDIR", "/scratch/me/")))
                .contains(Path.of("/scratch/me"), Path.of("/tmp"), Path.of("/var/tmp"),
                        Path.of(System.getProperty("java.io.tmpdir")).normalize())
                .doesNotHaveDuplicates();
        assertThat(RegistryLoginCommand.temporaryDirectories(Map.of("TMPDIR", "relative")))
                .doesNotContain(Path.of("relative"));
        assertThat(RegistryLoginCommand.temporaryDirectories(Map.of())).contains(Path.of("/tmp"));
    }

    @Test
    void aTemporaryDirectoryIsFoundThroughSymbolicLinks() throws Exception {
        Path scratch = Files.createDirectories(home.resolve("real-tmp"));
        Path link = Files.createSymbolicLink(home.resolve("tmp-link"), scratch);
        Path elsewhere = Files.createDirectories(home.resolve("elsewhere"));

        assertThat(RegistryLoginCommand.temporaryRoot(link.resolve("a/settings.xml"), List.of(scratch)))
                .contains(scratch);
        assertThat(RegistryLoginCommand.temporaryRoot(scratch.resolve("netrc"), List.of(link))).contains(link);
        assertThat(RegistryLoginCommand.temporaryRoot(elsewhere.resolve("netrc"), List.of(scratch))).isEmpty();
        assertThat(RegistryLoginCommand.temporaryRoot(home.resolve("real-tmp-not/x"), List.of(scratch))).isEmpty();
        assertThat(RegistryLoginCommand.temporaryRoot(Path.of("/nowhere/at/all"), List.of(Path.of("/also/none"))))
                .isEmpty();
    }

    @Test
    void configureNamesTheRecordedPathsItReplaces() throws Exception {
        run("registry-login", "--configure");
        Path other = home.resolve("other/npmrc");

        Result dry = run("registry-login", "--configure", "--npmrc", other.toString(), "--dry-run");
        assertThat(dry.out()).contains("Would replace the recorded npm user config " + home.resolve(".npmrc")
                + " with " + other + ".");

        Result moved = run("registry-login", "--configure", "--npmrc", other.toString());
        assertThat(moved.exit()).isZero();
        assertThat(moved.out()).contains("Replaced the recorded npm user config " + home.resolve(".npmrc")
                + " with " + other + ".").doesNotContain("Maven settings");

        // Going back to the defaults names the file it drops, the repair after a wrong --configure.
        Result back = run("registry-login", "--configure");
        assertThat(back.out()).contains("Replaced the recorded npm user config " + other + " with "
                + home.resolve(".npmrc") + ".");
        // The same setup again replaces nothing.
        assertThat(run("registry-login", "--configure").out()).doesNotContain("Replaced");
    }

    @Test
    void configureNamesEveryKindOfFileItReplaces() {
        env.put("QITS_URL_LANDING", "https://qits.example.test");
        run("registry-login", "--configure");

        Result result = run("registry-login", "--configure", "--maven-settings", home.resolve("m.xml").toString(),
                "--go-env", home.resolve("goenv").toString(), "--netrc", home.resolve("netrc").toString(),
                "--docker-config", home.resolve("docker.json").toString());

        assertThat(result.exit()).isZero();
        assertThat(result.out()).contains("Replaced the recorded Maven settings ")
                .contains("Replaced the recorded go env file ").contains("Replaced the recorded netrc ")
                .contains("Replaced the recorded Docker config ").doesNotContain("npm user config");
    }

    @Test
    void configureWritesOverARecordedSetupItCannotRead() throws Exception {
        Files.createDirectories(registries().getParent());
        Files.writeString(registries(), "not json");

        assertThat(run("registry-login").exit()).isEqualTo(1);
        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isZero();
        assertThat(result.out()).doesNotContain("Replaced");
        assertThat(Files.readString(registries())).contains("npmrc");
    }

    // ---------------------------------------------------------------- Go

    @Test
    void withoutAPlatformDomainGoIsLeftOutWithAWarning() {
        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isZero();
        assertThat(result.err()).contains("Go was not set up");
        assertThat(home.resolve(".netrc")).doesNotExist();
        assertThat(home.resolve(".config/go/env")).doesNotExist();
    }

    @Test
    void configureWritesGoSettingsAndTheNetrc() throws Exception {
        env.put("QITS_URL_LANDING", "https://qits.example.test");

        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isZero();
        String proxy = platform.url() + "/artifacts/go/go," + platform.url() + "/artifacts/go/golang,off";
        assertThat(Files.readString(home.resolve(".config/go/env"))).contains("GOPROXY=" + proxy + "\n")
                .contains("GONOSUMDB=qits.example.test\n").contains("GOAUTH=netrc\n");
        String host = java.net.URI.create(platform.url()).getHost();
        assertThat(Files.readString(home.resolve(".netrc")))
                .contains("machine " + host + " login oauth2 password " + FakeIdp.SECRET + "access-0");
        assertThat(PosixFilePermissions.toString(Files.getPosixFilePermissions(home.resolve(".netrc"))))
                .isEqualTo("rw-------");
        assertThat(result.out()).contains("Updated " + home.resolve(".netrc"))
                .contains("Go: GOPROXY=" + proxy + ", GONOSUMDB=qits.example.test");

        // The token is renewed in the netrc like in the other files.
        Files.writeString(home.resolve(".netrc"), Files.readString(home.resolve(".netrc"))
                .replace(FakeIdp.SECRET + "access-0", FakeIdp.SECRET + "stale"));
        Result again = run("registry-login");
        assertThat(again.out()).contains("Updated " + home.resolve(".netrc"))
                .contains("Up to date: " + home.resolve(".config/go/env"));
        assertThat(Files.readString(home.resolve(".netrc"))).doesNotContain("stale");
    }

    @Test
    void goenvAndNetrcNameTheFiles() throws Exception {
        env.put("QITS_URL_LANDING", "https://qits.example.test");
        env.put("GOENV", home.resolve("goenv").toString());
        env.put("NETRC", home.resolve("netrc").toString());

        assertThat(run("registry-login", "--configure").exit()).isZero();

        assertThat(Files.readString(home.resolve("goenv"))).contains("GONOSUMDB=qits.example.test");
        assertThat(home.resolve("netrc")).exists();
        assertThat(home.resolve(".netrc")).doesNotExist();
    }

    // ---------------------------------------------------------------- Docker

    private String registryHost() {
        return platform.url().substring("http://".length());
    }

    private Path dockerConfig() {
        return home.resolve(".docker/config.json");
    }

    @Test
    void configureCreatesTheDockerConfigWithTheHelper() throws Exception {
        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isZero();
        assertThat(Files.readString(dockerConfig())).isEqualTo(
                "{\n\t\"credHelpers\": {\n\t\t\"" + registryHost() + "\": \"qits\"\n\t}\n}\n");
        assertThat(PosixFilePermissions.toString(Files.getPosixFilePermissions(dockerConfig()))).isEqualTo("rw-------");
        assertThat(result.out()).contains("Updated " + dockerConfig())
                .contains("Docker: " + registryHost() + " via docker-credential-qits");
        assertThat(Files.readString(home.resolve(".config/qits/registries.json")))
                .contains("\"dockerConfig\" : \"" + dockerConfig() + "\"");
        // Not the binary: no shim, and the person is told what to do.
        assertThat(result.err()).contains("docker-credential-qits was not written").contains("install.sh");
    }

    @Test
    void dockerConfigFollowsDockerConfigVariableAndTheFlag() throws Exception {
        env.put("DOCKER_CONFIG", home.resolve("dc").toString());
        assertThat(run("registry-login", "--configure").exit()).isZero();
        assertThat(home.resolve("dc/config.json")).exists();

        Path flagged = home.resolve("elsewhere/docker.json");
        assertThat(run("registry-login", "--configure", "--docker-config", flagged.toString()).exit()).isZero();
        assertThat(Files.readString(flagged)).contains("\"" + registryHost() + "\": \"qits\"");
    }

    @Test
    void anExistingDockerConfigKeepsEveryOtherEntryInItsOrder() throws Exception {
        Files.createDirectories(dockerConfig().getParent());
        Files.writeString(dockerConfig(), """
                {
                	"auths": {
                		"ghcr.io": {
                			"auth": "%sghcr"
                		}
                	},
                	"credsStore": "desktop",
                	"credHelpers": {
                		"gcr.io": "gcloud"
                	},
                	"currentContext": "colima",
                	"plugins": {"x": {"enabled": true, "list": [1, 2]}}
                }
                """.formatted(FakeIdp.SECRET));

        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isZero();
        assertThat(Files.readString(dockerConfig())).isEqualTo("""
                {
                	"auths": {
                		"ghcr.io": {
                			"auth": "%sghcr"
                		}
                	},
                	"credsStore": "desktop",
                	"credHelpers": {
                		"gcr.io": "gcloud",
                		"%s": "qits"
                	},
                	"currentContext": "colima",
                	"plugins": {
                		"x": {
                			"enabled": true,
                			"list": [
                				1,
                				2
                			]
                		}
                	}
                }
                """.formatted(FakeIdp.SECRET, registryHost()));
        assertThat(result.err()).doesNotContain("auths");

        // Already there: the file is not written again.
        Files.writeString(dockerConfig(), Files.readString(dockerConfig()).replace("\t\"currentContext\"",
                "  \"currentContext\""));
        String touched = Files.readString(dockerConfig());
        Result again = run("registry-login", "--configure");
        assertThat(again.out()).contains("Up to date: " + dockerConfig());
        assertThat(Files.readString(dockerConfig())).isEqualTo(touched);
    }

    @Test
    void aStoredLoginForTheRegistryIsKeptWithAWarning() throws Exception {
        Files.createDirectories(dockerConfig().getParent());
        Files.writeString(dockerConfig(), "{\"auths\":{\"" + registryHost() + "\":{\"auth\":\"" + FakeIdp.SECRET
                + "basic\"}}}");

        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isZero();
        assertThat(result.err()).contains("credHelpers takes precedence")
                .contains("`docker logout " + registryHost() + "`").contains("--remove-stale drops it");
        assertThat(Files.readString(dockerConfig())).contains(FakeIdp.SECRET + "basic")
                .contains("\"" + registryHost() + "\": \"qits\"");
    }

    @Test
    void removeStaleDropsTheStoredLoginForTheRegistry() throws Exception {
        Files.createDirectories(dockerConfig().getParent());
        Files.writeString(dockerConfig(), "{\"auths\":{\"" + registryHost() + "\":{\"auth\":\"" + FakeIdp.SECRET
                + "basic\"},\"ghcr.io\":{\"auth\":\"" + FakeIdp.SECRET + "ghcr\"}}}");

        Result result = run("registry-login", "--configure", "--remove-stale");

        assertThat(result.exit()).isZero();
        assertThat(result.err()).doesNotContain("auths");
        assertThat(result.out()).contains("Removed the stored login for " + registryHost() + " from "
                + dockerConfig() + ".");
        assertThat(Files.readString(dockerConfig())).isEqualTo("""
                {
                	"auths": {
                		"ghcr.io": {
                			"auth": "%sghcr"
                		}
                	},
                	"credHelpers": {
                		"%s": "qits"
                	}
                }
                """.formatted(FakeIdp.SECRET, registryHost()));
    }

    /** auths for the old registries, beside entries that are not the CLI's. */
    private String staleDockerConfig() {
        return """
                {
                	"auths": {
                		"https://registry.dev.localhost:8080/v1/": {
                			"auth": "%1$sold"
                		},
                		"ghcr.io": {
                			"auth": "%1$sghcr"
                		},
                		"mirror.dev.localhost:8080": {
                			"auth": "%1$smirror"
                		}
                	},
                	"credsStore": "desktop",
                	"credHelpers": {
                		"gcr.io": "gcloud"
                	}
                }
                """.formatted(FakeIdp.SECRET);
    }

    @Test
    void staleDockerLoginsAreWarnedAboutAndKeptWithoutRemoveStale() throws Exception {
        Files.createDirectories(dockerConfig().getParent());
        Files.writeString(dockerConfig(), staleDockerConfig());

        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isZero();
        assertThat(result.err()).contains("Warning: " + dockerConfig() + " has a stored login for "
                        + "https://registry.dev.localhost:8080/v1/ under auths, an old *.dev.localhost registry; "
                        + "--remove-stale drops it.")
                .contains("stored login for mirror.dev.localhost:8080 under auths").doesNotContain("ghcr.io");
        assertThat(result.out()).doesNotContain("Removed");
        assertThat(Files.readString(dockerConfig())).contains("registry.dev.localhost:8080")
                .contains("mirror.dev.localhost:8080").contains(FakeIdp.SECRET + "old");
    }

    @Test
    void removeStaleDropsTheStaleDockerLoginsAndKeepsTheRest() throws Exception {
        Files.createDirectories(dockerConfig().getParent());
        Files.writeString(dockerConfig(), staleDockerConfig());

        Result result = run("registry-login", "--configure", "--remove-stale");

        assertThat(result.exit()).isZero();
        assertThat(result.err()).doesNotContain("auths");
        assertThat(result.out()).contains("Updated " + dockerConfig())
                .contains("Removed the stored login for https://registry.dev.localhost:8080/v1/ from "
                        + dockerConfig() + ".")
                .contains("Removed the stored login for mirror.dev.localhost:8080 from " + dockerConfig() + ".");
        assertThat(Files.readString(dockerConfig())).isEqualTo("""
                {
                	"auths": {
                		"ghcr.io": {
                			"auth": "%sghcr"
                		}
                	},
                	"credsStore": "desktop",
                	"credHelpers": {
                		"gcr.io": "gcloud",
                		"%s": "qits"
                	}
                }
                """.formatted(FakeIdp.SECRET, registryHost()));
    }

    @Test
    void removeStaleDropsStaleDockerLoginsWhenTheHelperIsAlreadyThere() throws Exception {
        Files.createDirectories(dockerConfig().getParent());
        Files.writeString(dockerConfig(), """
                {"auths": {"registry.dev.localhost:8080": {"auth": "%sold"}},
                 "credHelpers": {"%s": "qits"}}
                """.formatted(FakeIdp.SECRET, registryHost()));

        Result result = run("registry-login", "--configure", "--remove-stale");

        assertThat(result.exit()).isZero();
        assertThat(result.out()).contains("Updated " + dockerConfig())
                .contains("Removed the stored login for registry.dev.localhost:8080 from " + dockerConfig() + ".");
        // The last login gone, auths stays as {}, as docker leaves it after a logout.
        assertThat(Files.readString(dockerConfig())).isEqualTo(
                "{\n\t\"auths\": {},\n\t\"credHelpers\": {\n\t\t\"" + registryHost() + "\": \"qits\"\n\t}\n}\n");

        assertThat(run("registry-login", "--configure", "--remove-stale").out())
                .contains("Up to date: " + dockerConfig()).doesNotContain("Removed");
    }

    @Test
    void aDryRunShowsTheStaleDockerLoginsItWouldRemoveMasked() throws Exception {
        Files.createDirectories(dockerConfig().getParent());
        Files.writeString(dockerConfig(), staleDockerConfig());

        Result result = run("registry-login", "--configure", "--remove-stale", "--dry-run");

        assertThat(result.exit()).isZero();
        assertThat(result.out()).contains("--- " + dockerConfig() + "\n+++ " + dockerConfig())
                .contains("-\t\t\"https://registry.dev.localhost:8080/v1/\": {\n-\t\t\t\"auth\": \"<token>\"\n")
                .contains("-\t\t\"mirror.dev.localhost:8080\": {\n-\t\t\t\"auth\": \"<token>\"\n")
                .contains("+\t\t\"" + registryHost() + "\": \"qits\"")
                .doesNotContain("Removed");
        assertThat(Files.readString(dockerConfig())).isEqualTo(staleDockerConfig());
    }

    @Test
    void aDryRunShowsTheDockerChangesMaskedAndWritesNothing() throws Exception {
        Files.createDirectories(dockerConfig().getParent());
        String before = "{\"auths\":{\"ghcr.io\":{\"auth\":\"" + FakeIdp.SECRET + "ghcr\"}}}\n";
        Files.writeString(dockerConfig(), before);
        Path bin = Files.createDirectories(home.resolve("bin"));
        binary = Optional.of(bin.resolve("qits"));

        Result result = run("registry-login", "--configure", "--dry-run");

        assertThat(result.exit()).isZero();
        assertThat(result.out()).contains("--- " + dockerConfig() + "\n+++ " + dockerConfig())
                .contains("+\t\t\"" + registryHost() + "\": \"qits\"")
                .contains("\"auth\": \"<token>\"")
                .contains("--- " + bin.resolve("docker-credential-qits"))
                .contains("+exec '" + bin.resolve("qits") + "' docker-credential \"$@\"");
        assertThat(Files.readString(dockerConfig())).isEqualTo(before);
        assertThat(bin.resolve("docker-credential-qits")).doesNotExist();
    }

    @Test
    void theShimIsWrittenBesideTheBinaryAndExecutable() throws Exception {
        Path bin = Files.createDirectories(home.resolve("it's bin"));
        binary = Optional.of(bin.resolve("qits"));

        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isZero();
        Path shim = bin.resolve("docker-credential-qits");
        assertThat(Files.readString(shim)).isEqualTo("#!/bin/sh\nexec '" + home + "/it'\\''s bin/qits' "
                + "docker-credential \"$@\"\n");
        assertThat(PosixFilePermissions.toString(Files.getPosixFilePermissions(shim))).isEqualTo("rwxr-xr-x");
        assertThat(result.out()).contains("Updated " + shim);
        assertThat(result.err()).doesNotContain("was not written");

        assertThat(run("registry-login", "--configure").out()).contains("Up to date: " + shim);
    }

    @Test
    void aRegistriesFileFromBeforeDockerStillWorks() throws Exception {
        Path config = home.resolve(".config/qits");
        Files.createDirectories(config);
        Files.writeString(config.resolve("registries.json"), """
                {"npmrc":"%s","mavenSettings":"%s","npmRegistries":["%s/artifacts/npm/npm/"],"mavenUrl":"%s"}
                """.formatted(home.resolve(".npmrc"), home.resolve(".m2/settings.xml"), key(),
                platform.url() + "/artifacts/maven/maven"));

        Result result = run("registry-login");

        assertThat(result.exit()).isZero();
        assertThat(result.out()).contains("Updated " + home.resolve(".npmrc")).doesNotContain("Docker");
        assertThat(dockerConfig()).doesNotExist();
    }

    // ---------------------------------------------------------------- the session daemon

    private Path unit() {
        return home.resolve(".config/systemd/user/qits-session-daemon.service");
    }

    @Test
    void withoutADaemonItWarnsWhenTheTokenStopsWorking() {
        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isZero();
        assertThat(result.err()).contains("Warning: no qits session-daemon is running, so the npm and Maven token in "
                + home.resolve(".npmrc") + " and " + home.resolve(".m2/settings.xml") + " stops working at "
                + Times.local(T0.plus(Duration.ofMinutes(10))) + ".");
        assertThat(result.out()).contains("The token is good until ").doesNotContain("is running");

        // A dry run and a plain run warn as well.
        assertThat(run("registry-login", "--configure", "--dry-run").err()).contains("no qits session-daemon");
        assertThat(run("registry-login").err()).contains("no qits session-daemon");
    }

    @Test
    void withADaemonThereIsNoWarning() {
        daemon = true;

        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isZero();
        assertThat(result.err()).doesNotContain("session-daemon");
        assertThat(result.out()).contains("`qits session-daemon` is running and renews it.");
        // Nothing to advise, nothing to install: systemd is not asked.
        assertThat(systemctl).isEmpty();
    }

    @Test
    void theWarningNamesTheFixThatFits() throws Exception {
        assertThat(run("registry-login", "--configure").err()).contains("`qits session-daemon &`")
                .contains("nohup qits session-daemon").contains("reboot");

        systemd = true;
        assertThat(run("registry-login", "--configure").err())
                .contains("`qits registry-login --configure --install-daemon`");

        Files.createDirectories(unit().getParent());
        Files.writeString(unit(), "[Service]\n");
        assertThat(run("registry-login", "--configure").err())
                .contains("`systemctl --user enable --now qits-session-daemon`");
    }

    @Test
    void installDaemonNeedsConfigure() {
        Result result = run("registry-login", "--install-daemon");

        assertThat(result.exit()).isEqualTo(2);
        assertThat(result.err()).contains("--install-daemon needs --configure");
        assertThat(systemctl).isEmpty();
    }

    @Test
    void installDaemonWritesTheUnitAndEnablesIt() throws Exception {
        systemd = true;
        Path bin = Files.createDirectories(home.resolve("my bin"));
        binary = Optional.of(bin.resolve("qits"));

        Result result = run("registry-login", "--configure", "--install-daemon");

        assertThat(result.exit()).isZero();
        assertThat(Files.readString(unit())).isEqualTo("""
                [Unit]
                Description=Keep the qits session fresh

                [Service]
                ExecStart="%s/my bin/qits" session-daemon
                Restart=on-failure
                RestartSec=30

                [Install]
                WantedBy=default.target
                """.formatted(home));
        assertThat(PosixFilePermissions.toString(Files.getPosixFilePermissions(unit()))).isEqualTo("rw-r--r--");
        assertThat(systemctl).containsExactly(SessionDaemonUnit.PROBE,
                List.of("systemctl", "--user", "daemon-reload"),
                List.of("systemctl", "--user", "enable", "--now", "qits-session-daemon"));
        assertThat(result.out()).contains("Installed " + unit()).contains("Enabled qits-session-daemon")
                .contains("`qits session-daemon` is running and renews it.");
        assertThat(result.err()).doesNotContain("no qits session-daemon");
        assertThat(Files.readString(home.resolve(".npmrc"))).contains(FakeIdp.SECRET);
    }

    @Test
    void aDaemonRunningAlreadyIsNotStartedASecondTime() throws Exception {
        daemon = true;
        systemd = true;
        binary = Optional.of(Files.createDirectories(home.resolve("bin")).resolve("qits"));

        Result result = run("registry-login", "--configure", "--install-daemon");

        assertThat(result.exit()).isZero();
        assertThat(unit()).exists();
        assertThat(systemctl).containsExactly(SessionDaemonUnit.PROBE,
                List.of("systemctl", "--user", "daemon-reload"),
                List.of("systemctl", "--user", "enable", "qits-session-daemon"));
        assertThat(result.out()).contains("it starts at the next login");
    }

    @Test
    void anExistingUnitFileIsLeftAsItIs() throws Exception {
        systemd = true;
        binary = Optional.of(home.resolve("qits"));
        Files.createDirectories(unit().getParent());
        byte[] mine = "[Service]\nExecStart=/opt/qits session-daemon --margin 60\n".getBytes(StandardCharsets.UTF_8);
        Files.write(unit(), mine);

        Result result = run("registry-login", "--configure", "--install-daemon");

        assertThat(result.exit()).isZero();
        assertThat(Files.readAllBytes(unit())).isEqualTo(mine);
        assertThat(result.out()).contains(unit() + " exists; left as it is").doesNotContain("Installed");
        assertThat(result.err()).contains("`systemctl --user enable --now qits-session-daemon`");
        assertThat(systemctl).doesNotContain(List.of("systemctl", "--user", "daemon-reload"));
    }

    @Test
    void aDryRunShowsTheUnitAndRunsOnlyTheProbe() {
        systemd = true;
        binary = Optional.of(home.resolve("bin/qits"));

        Result result = run("registry-login", "--configure", "--install-daemon", "--dry-run");

        assertThat(result.exit()).isZero();
        assertThat(result.out()).contains("--- " + unit() + "\n+++ " + unit())
                .contains("+ExecStart=" + home.resolve("bin/qits") + " session-daemon")
                .contains("+WantedBy=default.target")
                .contains("Would run: systemctl --user daemon-reload")
                .contains("Would run: systemctl --user enable --now qits-session-daemon");
        assertThat(unit()).doesNotExist();
        assertThat(home.resolve(".config/systemd")).doesNotExist();
        assertThat(systemctl).containsExactly(SessionDaemonUnit.PROBE);
    }

    @Test
    void withoutSystemdNothingIsInstalled() {
        binary = Optional.of(home.resolve("qits"));

        Result result = run("registry-login", "--configure", "--install-daemon");

        assertThat(result.exit()).isZero();
        assertThat(unit()).doesNotExist();
        assertThat(systemctl).containsExactly(SessionDaemonUnit.PROBE);
        assertThat(result.err()).contains("no systemd user manager answers").contains("`qits session-daemon &`");
    }

    @Test
    void aFailingSystemctlIsExitOneNamingTheCommand() {
        systemd = true;
        systemctlExit = 1;
        binary = Optional.of(home.resolve("qits"));

        Result result = run("registry-login", "--configure", "--install-daemon");

        assertThat(result.exit()).isEqualTo(1);
        assertThat(result.err()).contains("`systemctl --user daemon-reload` failed (exit code 1): Failed to connect");
        assertThat(systemctl).doesNotContain(List.of("systemctl", "--user", "enable", "--now", "qits-session-daemon"));
    }

    @Test
    void withoutTheBinaryTheUnitIsPrintedNotWritten() {
        systemd = true;

        Result result = run("registry-login", "--configure", "--install-daemon");

        assertThat(result.exit()).isZero();
        assertThat(unit()).doesNotExist();
        assertThat(result.err()).contains("this is not the qits binary, so " + unit() + " was not written")
                .contains("ExecStart=%h/.local/bin/qits session-daemon");
        assertThat(systemctl).containsExactly(SessionDaemonUnit.PROBE);
    }

    @Test
    void aNonDefaultXdgConfigHomeHoldsTheUnitAndIsHandedToTheDaemon() throws Exception {
        Path config = home.resolve("cfg");
        new SessionFile(config.resolve("qits")).write(new Session(idp.url(), "qits-cli",
                FakeIdp.SECRET + "access-0", T0.plus(Duration.ofMinutes(10)), idp.issueRefreshToken(),
                T0.plus(Duration.ofDays(30))));
        env.put("XDG_CONFIG_HOME", config.toString());
        systemd = true;
        binary = Optional.of(home.resolve("qits"));

        Result result = run("registry-login", "--configure", "--install-daemon");

        assertThat(result.exit()).isZero();
        Path unit = config.resolve("systemd/user/qits-session-daemon.service");
        assertThat(Files.readString(unit)).contains("ExecStart=" + home.resolve("qits") + " session-daemon\n"
                + "Environment=XDG_CONFIG_HOME=" + config + "\n");
        assertThat(unit()).doesNotExist();
    }

    // ---------------------------------------------------------------- the network-access companion (qits-2810)

    private void companionUp() throws Exception {
        Files.writeString(home.resolve(".config/qits/access.json"),
                "{\"peerId\":\"p-1\",\"proxy\":\"http://127.0.0.1:47813\",\"image\":\"i\",\"version\":\"1\"}");
    }

    @Test
    void withoutACompanionTheBlocksHoldNoProxyAndDockerIsNotAsked() throws Exception {
        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isZero();
        assertThat(result.out()).contains("Proxy: none (no network-access companion)\n")
                .doesNotContain("HTTPS_PROXY").doesNotContain("Docker Desktop");
        assertThat(Files.readString(home.resolve(".npmrc"))).doesNotContain("proxy");
        assertThat(Files.readString(home.resolve(".m2/settings.xml"))).doesNotContain("proxies");
        assertThat(dockerAsked).isEmpty();
    }

    @Test
    void withACompanionTheBlocksNameItAndDockerdGetsItsDropIn() throws Exception {
        companionUp();

        Result result = run("registry-login", "--configure");

        assertThat(result.exit()).isZero();
        assertThat(Files.readString(home.resolve(".npmrc"))).contains("https-proxy=http://127.0.0.1:47813\n");
        assertThat(Files.readString(home.resolve(".m2/settings.xml"))).contains("<id>qits-network-access</id>")
                .contains("<host>127.0.0.1</host>").contains("<port>47813</port>");
        assertThat(result.out()).contains("Proxy: http://127.0.0.1:47813 (the network-access companion)\n")
                .contains("Docker: " + registryHost() + " via docker-credential-qits\n"
                        + "The Docker daemon makes its pulls itself")
                .contains("""
                        sudo tee /etc/systemd/system/docker.service.d/qits-network-access.conf >/dev/null <<'EOF'
                        [Service]
                        Environment="HTTPS_PROXY=http://127.0.0.1:47813" "NO_PROXY=localhost,127.0.0.0/8,::1"
                        EOF
                        sudo systemctl daemon-reload && sudo systemctl restart docker
                        """)
                .contains("Docker Hub's too").doesNotContain("Docker Desktop:");
        assertThat(dockerAsked).containsExactly("{{.OperatingSystem}}");
    }

    @Test
    void dockerDesktopGetsItsSettingAndADaemonThatDoesNotAnswerGetsBoth() throws Exception {
        companionUp();
        dockerOs = Optional.of("Docker Desktop");

        Result desktop = run("registry-login", "--configure");

        assertThat(desktop.out()).contains("Docker Desktop: Settings > Resources > Proxies, Manual proxy configuration, "
                + "HTTPS proxy http://127.0.0.1:47813.").doesNotContain("systemctl daemon-reload");

        dockerOs = Optional.empty();
        Result unknown = run("registry-login", "--configure");

        assertThat(unknown.out()).contains("Docker Desktop: Settings").contains("qits-network-access.conf");
    }

    @Test
    void theDockerAdviceIsNeitherWrittenNorADiff() throws Exception {
        companionUp();

        Result dryRun = run("registry-login", "--configure", "--dry-run");

        assertThat(dryRun.out()).contains("+https-proxy=http://127.0.0.1:47813").doesNotContain("HTTPS_PROXY")
                .doesNotContain("qits-network-access.conf");
        assertThat(dockerAsked).isEmpty();

        run("registry-login", "--configure");
        dockerAsked.clear();
        Result again = run("registry-login");

        // Without --configure the Docker config is not read: no Docker line, no advice.
        assertThat(again.exit()).isZero();
        assertThat(again.out()).contains("Proxy: http://127.0.0.1:47813").doesNotContain("HTTPS_PROXY");
        assertThat(dockerAsked).isEmpty();
    }
}
