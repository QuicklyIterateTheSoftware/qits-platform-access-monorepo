package registry

import (
	"context"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The Docker daemon makes its pulls itself and never goes through the
// companion. That is a setting of the whole machine, so qits only prints it.
const dropIn = "/etc/systemd/system/docker.service.d/qits-network-access.conf"

func dockerInfo(ctx context.Context, env platform.Env, format string) string {
	ran, err := program.Run(ctx, program.Command{Args: []string{"docker", "info", "--format", format}, Env: env, Limit: 10 * time.Second})
	if err != nil || !ran.OK() {
		return ""
	}
	return strings.TrimSpace(ran.Out)
}

// daemonAdvice is the setting that makes the daemon of this machine pull
// through the companion.
func daemonAdvice(ctx context.Context, env platform.Env, proxy string) []string {
	system, address := dockerInfo(ctx, env, "{{.OperatingSystem}}"), safetext.Line(proxy)
	desktop := strings.Contains(system, "Docker Desktop")
	advice := []string{"The Docker daemon makes its pulls itself and reaches the private registry only with the network-access companion as its HTTPS proxy. Nothing here sets that up; to do it:"}
	if !desktop {
		advice = append(advice, "Linux dockerd: this drop-in, then a restart of Docker:",
			"sudo mkdir -p /etc/systemd/system/docker.service.d",
			"sudo tee "+dropIn+" >/dev/null <<'EOF'",
			"[Service]",
			`Environment="HTTPS_PROXY=`+address+`" "NO_PROXY=localhost,127.0.0.0/8,::1"`,
			"EOF",
			"sudo systemctl daemon-reload && sudo systemctl restart docker")
	}
	if desktop || system == "" {
		advice = append(advice, "Docker Desktop: Settings > Resources > Proxies, Manual proxy configuration, HTTPS proxy "+address+".")
	}
	return append(advice, "With it every pull goes through the companion, Docker Hub's too, so pulls fail while the companion is down: take the setting out again when you stop using it.")
}

// DaemonReminder is what to say after `down` when the Docker daemon's proxy
// still is the companion, or "". node: that address is the proxy of the node now.
func DaemonReminder(ctx context.Context, env platform.Env, proxy string, node bool) string {
	host, port := access.Host(dockerInfo(ctx, env, "{{.HTTPSProxy}}"))
	companion, itsPort := access.Host(proxy)
	if host == "" || port != itsPort || !strings.EqualFold(host, companion) {
		return ""
	}
	if node {
		return "The Docker daemon still sends every pull through " + safetext.Line(proxy) + ". That is the node's proxy now, which takes only hosts of the platform, so pulls from elsewhere fail, Docker Hub's included. The daemon needs no proxy on a node: remove " + dropIn + " and run `sudo systemctl daemon-reload && sudo systemctl restart docker`, or on Docker Desktop clear the HTTPS proxy under Settings > Resources > Proxies."
	}
	return "The Docker daemon still sends every pull through the companion at " + safetext.Line(proxy) + ", which is stopped now, so its pulls fail, Docker Hub's included. Unless you start it again soon, remove " + dropIn + " and run `sudo systemctl daemon-reload && sudo systemctl restart docker`, or on Docker Desktop clear the HTTPS proxy under Settings > Resources > Proxies."
}
