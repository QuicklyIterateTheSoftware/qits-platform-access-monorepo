package eu.wohlben.qits.cli.access.registry;

import org.junit.jupiter.api.Test;

import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

class ManagedBlocksTest {

    private static final List<String> NPM = List.of("//registry.qits.example/artifacts/npm/npm/",
            "//mirror.qits.example/npm/npmjs/");
    private static final String MAVEN = "https://registry.qits.example/artifacts/maven/maven";

    // ---------------------------------------------------------------- npm

    @Test
    void npmCreatesTheBlockInAnEmptyFile() {
        ManagedBlocks.Result result = ManagedBlocks.npmrc("", NPM, "tok-1", null, false);

        assertThat(result.text()).isEqualTo("""
                # >>> qits registry-login: managed by the qits CLI, edits here are replaced >>>
                //registry.qits.example/artifacts/npm/npm/:_authToken=tok-1
                //mirror.qits.example/npm/npmjs/:_authToken=tok-1
                # <<< qits registry-login <<<
                """);
        assertThat(result.warnings()).isEmpty();
    }

    @Test
    void npmReplacesOnlyItsBlockAndKeepsForeignLines() {
        String before = """
                # mine
                save-exact=true
                //npm.pkg.github.com/:_authToken=ghp-foreign
                """;
        String first = ManagedBlocks.npmrc(before, NPM, "tok-1", null, false).text();
        String second = ManagedBlocks.npmrc(first + "color=false\n", NPM, "tok-2", null, false).text();

        assertThat(first).startsWith(before + "\n# >>> qits");
        assertThat(second).startsWith(before).contains(":_authToken=tok-2").doesNotContain("tok-1")
                .endsWith("# <<< qits registry-login <<<\ncolor=false\n");
        assertThat(second.lines().filter(l -> l.contains("qits registry-login")).count()).isEqualTo(2);
    }

    @Test
    void npmStaleLinesStayWithAWarningUnlessAskedToGo() {
        String before = """
                # the old login for //registry.dev.localhost:8080/
                //mirror.dev.localhost:8080/artifacts/npm/npmjs/:_auth=b2xk
                //registry.qits.example/artifacts/npm/npm/:_authToken=handmade
                save-exact=true
                """;
        ManagedBlocks.Result kept = ManagedBlocks.npmrc(before, NPM, "tok", null, false);
        ManagedBlocks.Result removed = ManagedBlocks.npmrc(before, NPM, "tok", null, true);

        assertThat(kept.text()).contains("dev.localhost:8080/artifacts/npm/npmjs/:_auth=").contains("handmade");
        assertThat(kept.warnings()).hasSize(2);
        assertThat(removed.text()).doesNotContain(":_auth=b2xk").doesNotContain("handmade")
                .contains("# the old login for //registry.dev.localhost:8080/").contains("save-exact=true");
        assertThat(removed.warnings()).isEmpty();
    }

    // ---------------------------------------------------------------- Maven

    @Test
    void mavenMakesASettingsFileFromNothing() {
        String text = ManagedBlocks.mavenSettings("", MAVEN, "tok-1", null, false).text();

        assertThat(text).startsWith("<?xml").contains("<mirrors>").contains("<servers>")
                .contains("<id>qits-maven-host</id>").contains("<mirrorOf>qits-maven</mirrorOf>")
                .contains("<url>" + MAVEN + "</url>").contains("<name>Authorization</name>")
                .contains("<value>Bearer tok-1</value>").endsWith("</settings>\n");
        assertThat(text.split("Bearer tok-1", -1)).hasSize(3);
        assertThat(text.split("<server>", -1)).hasSize(3);
    }

    @Test
    void mavenReplacesItsBlocksAndKeepsEverythingElse() {
        String before = """
                <?xml version="1.0"?>
                <!-- my comment with <mirrors> in it -->
                <settings>
                  <localRepository>/data/m2</localRepository>
                  <mirrors>
                    <mirror><id>corp</id><mirrorOf>central</mirrorOf><url>https://corp.example/m2</url></mirror>
                  </mirrors>
                  <servers>
                    <server><id>corp</id><username>me</username><password>pw</password></server>
                  </servers>
                </settings>
                """;
        String first = ManagedBlocks.mavenSettings(before, MAVEN, "tok-1", null, false).text();
        String second = ManagedBlocks.mavenSettings(first, MAVEN, "tok-2", null, false).text();

        assertThat(second).isEqualTo(first.replace("tok-1", "tok-2"));
        assertThat(ManagedBlocks.mavenSettings(second, MAVEN, "tok-2", null, false).text()).isEqualTo(second);
        assertThat(first).contains("<!-- my comment with <mirrors> in it -->")
                .contains("<localRepository>/data/m2</localRepository>")
                .contains("<mirror><id>corp</id>").contains("<password>pw</password>");
        // Ours comes first in each section, so Maven picks it before anything older.
        assertThat(first.indexOf("qits-maven-host")).isLessThan(first.indexOf("<id>corp</id>"));
        assertThat(first).contains("""
                  <mirrors>
                    <!-- >>> qits registry-login: managed by the qits CLI, edits here are replaced >>> -->
                    <mirror>
                      <id>qits-maven-host</id>
                """);
    }

    @Test
    void mavenAddsMissingSectionsAndOpensSelfClosingOnes() {
        String text = ManagedBlocks.mavenSettings("<settings>\n  <mirrors/>\n</settings>\n", MAVEN, "t", null, false).text();

        assertThat(text).doesNotContain("<mirrors/>").contains("</mirrors>").contains("  <servers>\n");
        assertThat(text.indexOf("<servers>")).isGreaterThan(text.indexOf("</mirrors>"));
    }

    @Test
    void mavenStaleEntriesGoOnlyWhenAsked() {
        String before = """
                <settings xmlns="http://maven.apache.org/SETTINGS/1.2.0">
                  <mirrors>
                    <mirror>
                      <id>qits-maven-host</id>
                      <mirrorOf>qits-maven</mirrorOf>
                      <url>http://registry.dev.localhost:8080/artifacts/maven/maven</url>
                    </mirror>
                    <mirror><id>corp</id><mirrorOf>central</mirrorOf><url>https://corp.example/m2</url></mirror>
                  </mirrors>
                  <servers>
                    <server>
                      <id>qits-maven-host</id>
                      <username>old-client</username>
                      <password>old-secret</password>
                    </server>
                  </servers>
                </settings>
                """;
        ManagedBlocks.Result kept = ManagedBlocks.mavenSettings(before, MAVEN, "tok", null, false);
        ManagedBlocks.Result removed = ManagedBlocks.mavenSettings(before, MAVEN, "tok", null, true);

        assertThat(kept.text()).contains("registry.dev.localhost").contains("old-secret");
        assertThat(kept.warnings()).hasSize(2);
        assertThat(removed.text()).doesNotContain("dev.localhost").doesNotContain("old-secret")
                .contains("<id>corp</id>");
        assertThat(removed.text().split("<id>qits-maven-host</id>", -1)).hasSize(3);
        assertThat(removed.warnings()).isEmpty();
    }

    @Test
    void mavenRefusesAFileThatIsNoSettings() {
        assertThatThrownBy(() -> ManagedBlocks.mavenSettings("<project/>", MAVEN, "t", null, false))
                .isInstanceOf(IllegalArgumentException.class);
    }

    // ---------------------------------------------------------------- the companion's proxy (qits-2810)

    private static final String PROXY = "http://127.0.0.1:47813";

    @Test
    void npmNamesTheCompanionAsHttpsProxyAfterTheAuthLines() {
        ManagedBlocks.Result result = ManagedBlocks.npmrc("save-exact=true\n", NPM, "tok-1", PROXY, false);

        assertThat(result.text()).isEqualTo("""
                save-exact=true

                # >>> qits registry-login: managed by the qits CLI, edits here are replaced >>>
                //registry.qits.example/artifacts/npm/npm/:_authToken=tok-1
                //mirror.qits.example/npm/npmjs/:_authToken=tok-1
                https-proxy=http://127.0.0.1:47813
                noproxy=localhost,127.0.0.1,::1
                # <<< qits registry-login <<<
                """);
        // Never the plain-http key: the companion serves CONNECT only.
        assertThat(result.text()).doesNotContain("\nproxy=");
        assertThat(result.warnings()).isEmpty();
        assertThat(ManagedBlocks.npmrc(result.text(), NPM, "tok-1", PROXY, false).text()).isEqualTo(result.text());
    }

    @Test
    void npmProxyLinesGoWhenTheProxyGoes() {
        String without = ManagedBlocks.npmrc("save-exact=true\n", NPM, "tok-1", null, false).text();
        String with = ManagedBlocks.npmrc(without, NPM, "tok-1", PROXY, false).text();

        assertThat(ManagedBlocks.npmrc(with, NPM, "tok-1", null, false).text()).isEqualTo(without);
        assertThat(without).doesNotContain("proxy");
    }

    @Test
    void anAddressWithoutSchemeIsTakenAsHttpAndNoAddressAsNone() {
        assertThat(ManagedBlocks.npmrc("", NPM, "t", "127.0.0.1:47813", false).text())
                .contains("https-proxy=http://127.0.0.1:47813\n");
        assertThat(ManagedBlocks.npmrc("", NPM, "t", " ", false).text()).doesNotContain("proxy");
        assertThat(ManagedBlocks.mavenSettings("", MAVEN, "t", "http://", false).text()).doesNotContain("<proxies>");
    }

    @Test
    void npmForeignProxyLinesStayWithAWarningEvenWithRemoveStale() {
        String block = ManagedBlocks.npmrc("", NPM, "t", PROXY, false).text();
        String before = "https-proxy=http://corp:3128\n" + block + "proxy=http://corp:3128\nnoproxy=.corp\n";

        ManagedBlocks.Result result = ManagedBlocks.npmrc(before, NPM, "t", PROXY, true);
        ManagedBlocks.Result withoutCompanion = ManagedBlocks.npmrc(before, NPM, "t", null, true);

        assertThat(result.text()).startsWith("https-proxy=http://corp:3128\n")
                .endsWith("proxy=http://corp:3128\nnoproxy=.corp\n");
        assertThat(result.warnings()).hasSize(3);
        assertThat(result.warnings().get(0)).contains("`https-proxy` on line 1").contains("the block's, later in the file, wins");
        assertThat(result.warnings().get(1)).contains("`proxy` on line 8").contains("plain-http");
        assertThat(result.warnings().get(2)).contains("`noproxy` on line 9").contains("npm takes the last value");
        assertThat(withoutCompanion.text()).contains("https-proxy=http://corp:3128\n").contains("noproxy=.corp\n");
        assertThat(withoutCompanion.warnings()).hasSize(3).allMatch(w -> w.contains("npm uses it as it is"));
    }

    @Test
    void mavenNamesTheCompanionInAThirdBlock() {
        String text = ManagedBlocks.mavenSettings("", MAVEN, "tok-1", PROXY, false).text();

        assertThat(text).contains("""
                  <proxies>
                    <!-- >>> qits registry-login: managed by the qits CLI, edits here are replaced >>> -->
                    <proxy>
                      <id>qits-network-access</id>
                      <active>true</active>
                      <protocol>https</protocol>
                      <host>127.0.0.1</host>
                      <port>47813</port>
                      <nonProxyHosts>localhost|127.0.0.1|[::1]</nonProxyHosts>
                    </proxy>
                    <!-- <<< qits registry-login <<< -->
                  </proxies>
                </settings>
                """);
        assertThat(ManagedBlocks.mavenSettings(text, MAVEN, "tok-1", PROXY, false).text()).isEqualTo(text);
        assertThat(ManagedBlocks.mavenSettings(text, MAVEN, "tok-1", "http://127.0.0.1:50000", false).text())
                .contains("<port>50000</port>").doesNotContain("<port>47813</port>");
    }

    @Test
    void mavenProxiesTheBlockMadeGoWithTheProxy() {
        String without = ManagedBlocks.mavenSettings("", MAVEN, "tok-1", null, false).text();
        String with = ManagedBlocks.mavenSettings(without, MAVEN, "tok-1", PROXY, false).text();

        assertThat(without).doesNotContain("proxies");
        assertThat(ManagedBlocks.mavenSettings(with, MAVEN, "tok-1", null, false).text()).isEqualTo(without);
    }

    @Test
    void mavenKeepsTheProxiesOfThePersonAndWarnsAboutAnActiveOne() {
        String before = """
                <settings>
                  <proxies>
                    <proxy><id>corp</id><protocol>https</protocol><host>corp</host><port>3128</port></proxy>
                    <proxy><id>off</id><active>false</active><host>old</host></proxy>
                  </proxies>
                </settings>
                """;
        ManagedBlocks.Result with = ManagedBlocks.mavenSettings(before, MAVEN, "t", PROXY, true);
        ManagedBlocks.Result without = ManagedBlocks.mavenSettings(with.text(), MAVEN, "t", null, true);

        // Ours first, so Maven takes it while the companion runs; theirs stays either way.
        assertThat(with.text().indexOf("qits-network-access")).isLessThan(with.text().indexOf("<id>corp</id>"));
        assertThat(with.text()).contains("<id>corp</id>").contains("<id>off</id>");
        assertThat(with.warnings()).singleElement().asString().contains("active proxy `corp`").contains("comes first");
        assertThat(without.text()).doesNotContain("qits-network-access").contains("<settings>\n  <proxies>\n    <proxy><id>corp</id>");
        assertThat(without.warnings()).singleElement().asString().contains("active proxy `corp`")
                .contains("Maven uses it as it is");
    }

    @Test
    void aPersonsOwnEmptyProxiesIsLeftAlone() {
        String before = "<settings>\n  <proxies>\n  </proxies>\n</settings>\n";

        String text = ManagedBlocks.mavenSettings(before, MAVEN, "t", null, false).text();

        assertThat(text).contains("  <proxies>\n  </proxies>\n");
    }

    @Test
    void anOldBlockProxyOutsideTheBlockGoesOnlyWithRemoveStale() {
        String before = """
                <settings>
                  <proxies>
                    <proxy><id>qits-network-access</id><host>127.0.0.1</host><port>1</port></proxy>
                  </proxies>
                </settings>
                """;

        assertThat(ManagedBlocks.mavenSettings(before, MAVEN, "t", PROXY, false).warnings())
                .singleElement().asString().contains("--remove-stale drops it");
        assertThat(ManagedBlocks.mavenSettings(before, MAVEN, "t", PROXY, true).text()).doesNotContain("<port>1</port>");
    }

    @Test
    void theProxyLinesAreNoSecret() {
        String npm = ManagedBlocks.npmrc("", NPM, "tok-1", PROXY, false).text();
        String maven = ManagedBlocks.mavenSettings("", MAVEN, "tok-1", PROXY, false).text();

        assertThat(ManagedBlocks.maskNpmrc(npm)).contains("https-proxy=http://127.0.0.1:47813")
                .contains("noproxy=localhost,127.0.0.1,::1").doesNotContain("tok-1");
        assertThat(ManagedBlocks.maskSettings(maven)).contains("<host>127.0.0.1</host>").contains("<port>47813</port>")
                .doesNotContain("tok-1");
        assertThat(ManagedBlocks.ownLines(maven)).hasSize((int) maven.lines()
                .filter(l -> !l.contains("settings") && !l.contains("<?xml") && !l.matches("\\s*</?(mirrors|servers|proxies)>"))
                .count());
    }

    @Test
    void redactionHidesEveryKindOfCredential() {
        assertThat(ManagedBlocks.redact("//r/:_authToken=abc.def")).isEqualTo("//r/:_authToken=<token>");
        assertThat(ManagedBlocks.redact("//r/:_auth=Zm9vOmJhcg==")).isEqualTo("//r/:_auth=<token>");
        assertThat(ManagedBlocks.redact("<value>Bearer eyJ.x.y</value>")).isEqualTo("<value>Bearer <token></value>");
        assertThat(ManagedBlocks.redact("<password>pw</password>")).isEqualTo("<password><token></password>");
        assertThat(ManagedBlocks.redact("save-exact=true")).isEqualTo("save-exact=true");
    }

    // ---------------------------------------------------------------- Go

    private static final String GOPROXY = "https://registry.qits.example/artifacts/go/go,"
            + "https://registry.qits.example/artifacts/go/golang,off";

    @Test
    void goEnvKeepsForeignKeysAndReplacesItsBlock() {
        String before = "GOFLAGS=-mod=readonly\n";
        String first = ManagedBlocks.goEnv(before, GOPROXY, "qits.example", false).text();
        String second = ManagedBlocks.goEnv(first, GOPROXY.replace("example", "other"), "qits.other", false).text();

        assertThat(first).isEqualTo("""
                GOFLAGS=-mod=readonly

                # >>> qits registry-login: managed by the qits CLI, edits here are replaced >>>
                GOPROXY=https://registry.qits.example/artifacts/go/go,https://registry.qits.example/artifacts/go/golang,off
                GONOSUMDB=qits.example
                GOAUTH=netrc
                # <<< qits registry-login <<<
                """);
        assertThat(second).startsWith(before).contains("GONOSUMDB=qits.other").doesNotContain("qits.example");
    }

    @Test
    void goEnvKeysOutsideTheBlockStayWithAWarningUnlessAskedToGo() {
        String before = "GOPROXY=https://proxy.golang.org,direct\nGOPRIVATE=example.com\n";

        ManagedBlocks.Result kept = ManagedBlocks.goEnv(before, GOPROXY, "qits.example", false);
        ManagedBlocks.Result removed = ManagedBlocks.goEnv(before, GOPROXY, "qits.example", true);

        assertThat(kept.text()).startsWith(before);
        assertThat(kept.warnings()).singleElement().asString().contains("GOPROXY outside the qits block");
        assertThat(removed.text()).doesNotContain("proxy.golang.org").contains("GOPRIVATE=example.com");
    }

    @Test
    void netrcNamesEachHostWithTheTokenAndMasksIt() {
        String before = "machine github.com login me password ghp-mine\n";
        String text = ManagedBlocks.netrc(before, List.of("registry.qits.example", "mirror.qits.example"), "tok-1",
                false).text();

        assertThat(text).isEqualTo("""
                machine github.com login me password ghp-mine

                # >>> qits registry-login: managed by the qits CLI, edits here are replaced >>>
                machine registry.qits.example login oauth2 password tok-1
                machine mirror.qits.example login oauth2 password tok-1
                # <<< qits registry-login <<<
                """);
        assertThat(ManagedBlocks.maskNetrc(text)).doesNotContain("tok-1").doesNotContain("ghp-mine")
                .contains("machine mirror.qits.example login oauth2 password <token>");
        assertThat(ManagedBlocks.redact("machine x login oauth2 password eyJ.a.b"))
                .isEqualTo("machine x login oauth2 password <token>");
    }

    @Test
    void netrcEntriesForTheSameHostOutsideTheBlockWarn() {
        String before = "machine registry.qits.example login me password old\n";

        ManagedBlocks.Result kept = ManagedBlocks.netrc(before, List.of("registry.qits.example"), "tok", false);
        ManagedBlocks.Result removed = ManagedBlocks.netrc(before, List.of("registry.qits.example"), "tok", true);

        assertThat(kept.text()).contains("password old");
        assertThat(kept.warnings()).hasSize(1);
        assertThat(removed.text()).doesNotContain("password old");
    }

    // ---------------------------------------------------------------- qits offboarding

    @Test
    void withoutLineBlockGivesBackTheFileAsItWasBeforeTheBlockWasAppended() {
        String before = "registry=https://registry.npmjs.org/\n";
        String with = ManagedBlocks.npmrc(before, NPM, "tok-1", "127.0.0.1:47813", false).text();

        assertThat(with).contains("tok-1");
        assertThat(ManagedBlocks.withoutLineBlock(with)).isEqualTo(before);
    }

    @Test
    void withoutLineBlockKeepsTheLinesAfterABlockInTheMiddle() {
        String with = ManagedBlocks.netrc("machine a login x password y\n", List.of("registry.qits.example"),
                "tok-1", false).text() + "machine b login x password z\n";

        assertThat(ManagedBlocks.withoutLineBlock(with))
                .isEqualTo("machine a login x password y\n\nmachine b login x password z\n");
    }

    @Test
    void withoutLineBlockLeavesAFileWithNoBlockAsItIs() {
        assertThat(ManagedBlocks.withoutLineBlock("a=b")).isEqualTo("a=b");
        assertThat(ManagedBlocks.withoutLineBlock(ManagedBlocks.npmrc("", NPM, "tok-1", null, false).text()))
                .isEmpty();
    }

    @Test
    void withoutMavenBlocksTakesOutTheMirrorTheServersAndTheCompanionsProxies() {
        String mine = """
                <?xml version="1.0" encoding="UTF-8"?>
                <settings xmlns="http://maven.apache.org/SETTINGS/1.2.0">
                  <localRepository>/data/m2</localRepository>
                </settings>
                """;
        String with = ManagedBlocks.mavenSettings(mine, MAVEN, "tok-1", "127.0.0.1:47813", false).text();
        assertThat(with).contains("tok-1").contains("<proxies>");

        String without = ManagedBlocks.withoutMavenBlocks(with);

        assertThat(without).doesNotContain("tok-1").doesNotContain("qits-maven").doesNotContain("<proxies>")
                .doesNotContain("qits registry-login").contains("<localRepository>/data/m2</localRepository>");
    }
}
