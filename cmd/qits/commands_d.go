package main

import (
	"maps"
	"slices"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/artifacts"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/databackups"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/deployments"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/dns"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/egress"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/events"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/images"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/nodes"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/observe"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/targets"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/toggles"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/uibuilder"
)

// The platform's machines and services: targets, observe, deployments, ...
func init() {
	handWritten = slices.Concat(handWritten, targets.Commands(), observe.Commands(), deployments.Commands(), egress.Commands(),
		events.Commands(), dns.Commands(), toggles.Commands(), uibuilder.Commands(), artifacts.Commands(), nodes.Commands, images.Commands(), databackups.Commands())
	for _, more := range []map[string]index.Group{egress.Groups, toggles.Groups,
		uibuilder.Groups, artifacts.Groups, databackups.Groups} {
		maps.Copy(groups, more)
	}
}
