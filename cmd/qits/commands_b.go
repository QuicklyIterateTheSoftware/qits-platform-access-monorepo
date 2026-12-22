package main

import (
	"maps"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/work"
)

func init() {
	handWritten = append(handWritten, work.Commands...)
	maps.Copy(groups, work.Groups)
}
