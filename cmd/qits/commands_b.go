package main

import (
	"maps"
	"slices"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/adhoc"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/agents"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/claude"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/work"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/workspaces"
)

func init() {
	handWritten = append(handWritten, slices.Concat(work.Commands, workspaces.Commands, agents.Commands, claude.Commands, adhoc.Commands)...)
	maps.Copy(groups, agents.Groups)
	maps.Copy(groups, claude.Groups)
	maps.Copy(groups, adhoc.Groups)
}
