package main

import (
	"maps"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/certificate"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/checkout"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/daemon"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/network"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/registry"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/signin"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/users"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/waits"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/worktree"
)

func init() {
	handWritten = append(handWritten, signin.Login, signin.GitLogin, signin.GitCredential, registry.Login, registry.Credential,
		daemon.Command, checkout.Sync, checkout.Daemon)
	handWritten = append(handWritten, worktree.Commands...)
	handWritten = append(handWritten, waits.Commands...)
	handWritten = append(handWritten, users.Commands...)
	handWritten = append(handWritten, certificate.Commands...)
	handWritten = append(handWritten, network.Commands...)
	maps.Copy(groups, worktree.Groups)
	maps.Copy(groups, certificate.Groups)
	maps.Copy(groups, network.Groups)
}
