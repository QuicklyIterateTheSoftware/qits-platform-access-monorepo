package tapes

import (
	"fmt"
	"io/fs"
	"sync"

	artifacts "qits.wohlben.eu/qits-artifacts-goservice-golden-masters"
	deployments "qits.wohlben.eu/qits-deployments-goservice-golden-masters"
	egress "qits.wohlben.eu/qits-egress-golden-masters"
	events "qits.wohlben.eu/qits-events-golden-masters"
	githost "qits.wohlben.eu/qits-githost-golden-masters"
	idp "qits.wohlben.eu/qits-idp-golden-masters"
	maintenance "qits.wohlben.eu/qits-maintenance-golden-masters"
	network "qits.wohlben.eu/qits-network-access-golden-masters"
	observability "qits.wohlben.eu/qits-observability-golden-masters"
	onboarding "qits.wohlben.eu/qits-onboarding-golden-masters"
	orchestrator "qits.wohlben.eu/qits-orchestrator-golden-masters"
	nodescontrol "qits.wohlben.eu/qits-platform-access-monorepo/internal/contracts/foreign/nodes-control-goservice"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/golden"
	projects "qits.wohlben.eu/qits-projects-goservice-golden-masters"
	release "qits.wohlben.eu/qits-release-golden-masters"
	system "qits.wohlben.eu/qits-system-golden-masters"
	toggles "qits.wohlben.eu/qits-toggles-golden-masters"
	daemon "qits.wohlben.eu/qits-workspace-daemon-golden-masters"
	workspaces "qits.wohlben.eu/qits-workspaces-golden-masters"
)

// masters are the golden masters of each service, by its host name. go.mod
// pins them, and the platform moves the pins. The daemon in a workspace
// answers behind two services.
var masters = map[string]func() ([]*golden.Recording, error){
	"deployments":    read(deployments.FS),
	"egress":         read(egress.FS),
	"events":         read(events.FS),
	"githost":        read(githost.FS),
	"idp":            read(idp.FS),
	"maintenance":    read(maintenance.FS),
	"network-access": read(network.FS),
	"nodes":          read(nodescontrol.FS),
	"observability":  read(observability.FS),
	"onboarding":     read(onboarding.FS),
	"orchestrator":   read(orchestrator.FS),
	"projects":       read(projects.FS, daemon.FS),
	"registry":       read(artifacts.FS),
	"release":        read(release.FS),
	"system":         read(system.FS),
	"toggles":        read(toggles.FS),
	"workspaces":     read(workspaces.FS, daemon.FS),
}

// read reads them at the first call, for all tapes together.
func read(packages ...fs.FS) func() ([]*golden.Recording, error) {
	return sync.OnceValues(func() (all []*golden.Recording, err error) {
		for _, one := range packages {
			folder, err := fs.Sub(one, "golden-masters")
			if err != nil {
				return nil, err
			}
			recordings, err := golden.Read(folder)
			if err != nil {
				return nil, err
			}
			all = append(all, recordings...)
		}
		return all, nil
	})
}

func recordings(app string) ([]*golden.Recording, error) {
	if masters[app] == nil {
		return nil, fmt.Errorf("no golden masters of %s: add them in internal/tapes/masters.go, or give the tape an `answer`", app)
	}
	return masters[app]()
}
