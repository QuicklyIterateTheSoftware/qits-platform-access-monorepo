package main

import (
	"maps"
	"slices"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/maintenance"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/releases"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/repositories"
)

func init() {
	handWritten = slices.Concat(handWritten, releases.Commands, repositories.Commands, maintenance.Commands)
	maps.Copy(groups, releases.Groups)
	maps.Copy(groups, repositories.Groups)
	maps.Copy(groups, maintenance.Groups)
}
