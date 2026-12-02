package eu.wohlben.qits.cli.access.networkaccess;

import eu.wohlben.qits.cli.access.observe.SafeText;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.CompanionProxy;
import eu.wohlben.qits.containers.driver.docker.DockerArgv;

import java.net.InetSocketAddress;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Optional;

/**
 * The Docker daemon and the network-access companion (qits-2810): advice, never a write.
 * <p>
 * A pull is made by the daemon, not by the docker client, and the daemon never goes through the
 * companion, so it reaches the private registry only once the companion is its HTTPS proxy. That is
 * machine-wide configuration — a systemd drop-in for dockerd, a setting of Docker Desktop — so the CLI
 * prints the one setting, ready to paste, and writes nothing outside the person's own files. Like npm
 * and Maven, dockerd cannot proxy only some hosts: with the setting every pull goes through the
 * companion, Docker Hub's too, which is why {@code down} reminds the person to take it out again.
 */
public final class DockerDaemonProxy {

    /** Where the printed systemd drop-in goes. */
    public static final String DROP_IN = "/etc/systemd/system/docker.service.d/qits-network-access.conf";

    /** dockerd's own exclusions: loopback, which the companion itself is. */
    static final String NO_PROXY = "localhost,127.0.0.0/8,::1";

    private static final Duration ASK_WITHIN = Duration.ofSeconds(10);

    private DockerDaemonProxy() {
    }

    /**
     * {@code docker info --format <format>} on the command's PATH: the trimmed answer, or empty when
     * there is no docker or it does not answer. Replaced by tests.
     */
    public interface Info {
        Info REAL = DockerDaemonProxy::ask;

        Optional<String> ask(Map<String, String> env, String format) throws InterruptedException;
    }

    private static Optional<String> ask(Map<String, String> env, String format) throws InterruptedException {
        if (Docker.find(env).isEmpty()) {
            return Optional.empty();
        }
        try {
            Docker docker = Docker.of(env);
            Docker.Result info = docker.run(DockerArgv.info(docker.bin(), format), null, ASK_WITHIN);
            return info.ok() ? Optional.of(info.out().strip()) : Optional.empty();
        } catch (CliFailure noAnswer) {
            return Optional.empty();
        }
    }

    /** What the daemon calls itself: {@code Docker Desktop} on Docker Desktop, the distribution on dockerd. */
    public static Optional<String> operatingSystem(Info info, Map<String, String> env) throws InterruptedException {
        return info.ask(env, "{{.OperatingSystem}}").filter(os -> !os.isBlank());
    }

    /**
     * The setting for the daemon {@code operatingSystem} names: Docker Desktop's when it says so,
     * dockerd's drop-in for any other answer, both when docker did not answer.
     *
     * @param proxy the companion's address, {@code http://127.0.0.1:47813}
     */
    public static List<String> advice(String proxy, Optional<String> operatingSystem) {
        boolean desktop = operatingSystem.map(os -> os.contains("Docker Desktop")).orElse(true);
        boolean dockerd = operatingSystem.map(os -> !os.contains("Docker Desktop")).orElse(true);
        String address = SafeText.line(proxy);
        List<String> lines = new ArrayList<>();
        lines.add("The Docker daemon makes its pulls itself and reaches the private registry only with the "
                + "network-access companion as its HTTPS proxy. Nothing here sets that up; to do it:");
        if (dockerd) {
            lines.add("Linux dockerd: this drop-in, then a restart of Docker:");
            lines.add("sudo mkdir -p " + DROP_IN.substring(0, DROP_IN.lastIndexOf('/')));
            lines.add("sudo tee " + DROP_IN + " >/dev/null <<'EOF'");
            lines.add("[Service]");
            lines.add("Environment=\"HTTPS_PROXY=" + address + "\" \"NO_PROXY=" + NO_PROXY + "\"");
            lines.add("EOF");
            lines.add("sudo systemctl daemon-reload && sudo systemctl restart docker");
        }
        if (desktop) {
            lines.add("Docker Desktop: Settings > Resources > Proxies, Manual proxy configuration, HTTPS proxy "
                    + address + ".");
        }
        lines.add("With it every pull goes through the companion, Docker Hub's too, so pulls fail while the "
                + "companion is down: take the setting out again when you stop using it.");
        return lines;
    }

    /**
     * After {@code down}: a reminder when the daemon's HTTPS proxy is still the companion at {@code
     * proxy}, which no longer answers; empty when it is not, or docker did not answer.
     */
    public static Optional<String> reminder(Info info, Map<String, String> env, String proxy)
            throws InterruptedException {
        Optional<String> configured = info.ask(env, "{{.HTTPSProxy}}").filter(value -> !value.isBlank());
        if (configured.isEmpty() || !same(configured.get(), proxy)) {
            return Optional.empty();
        }
        return Optional.of("The Docker daemon still sends every pull through the companion at "
                + SafeText.line(proxy) + ", which is stopped now, so its pulls fail, Docker Hub's included. "
                + "Unless you start it again soon, remove " + DROP_IN + " and run `sudo systemctl daemon-reload "
                + "&& sudo systemctl restart docker`, or on Docker Desktop clear the HTTPS proxy under "
                + "Settings > Resources > Proxies.");
    }

    /** Whether two proxy addresses name the same host and port, schemes and user info aside. */
    static boolean same(String one, String other) {
        InetSocketAddress a = CompanionProxy.address(one.strip());
        InetSocketAddress b = other == null ? null : CompanionProxy.address(other.strip());
        return a != null && b != null && a.getPort() == b.getPort()
                && a.getHostString().toLowerCase(Locale.ROOT).equals(b.getHostString().toLowerCase(Locale.ROOT));
    }
}
