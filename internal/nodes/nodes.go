// Package nodes has the commands of `qits nodes` that are not generated: one
// prints a secret, the spec of another asks for no command, and three name containers.
package nodes

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Commands are `nodes invite`, `nodes public-endpoint add`, `nodes remove`, `nodes resources`, and `show`, `start` and `schedule add` of `nodes maintenance`.
var Commands = []handwritten.Command{{NoMCP: "it prints a one-time token", Run: invite, Command: index.Command{
	Command: "nodes invite",
	Summary: "Print the line that joins the machine of a target to the network of the nodes: paste it there.",
	Notes: []string{
		"THE LINE HAS A ONE-TIME TOKEN IN IT AND IS SHOWN ONLY THIS ONCE: it is printed alone on stdout and nowhere else. It works once, for this target. Lost, `qits nodes invite` makes a new one.",
		"On the machine it needs sudo and asks nothing else. At the end it says whether the node works, and whether anything else on the machine changed.",
		"An earlier token of the target stops working. A node that is in the network stays in it until the new token is used: it then gets the new key and keeps its address.",
		"With --outside the line is for a machine that has no way to the private network: it joins at the public address. Machines that matter join at the private one.",
		"HTTP 409: a machine outside cannot join now, because one of the public addresses does not answer. No token was made, and an earlier one still works.",
		"HTTP 404: qits-system has no such target. HTTP 503: the target is not known here yet, and qits-system does not answer.",
	},
	Examples: []string{"qits nodes invite --node buildbox", "qits nodes invite --node buildbox --ttl 15 --memory 256", "qits nodes invite --node buildbox --outside"},
	Method:   "POST", Path: "/nodes/api/join-tokens",
	Roles:    []string{"qits:admin", "qits:admin-agent", "qits:desk-admin"},
	BodyType: "application/json",
	Args: []index.Arg{
		{Key: "node", In: "body", Name: "target", Options: []string{"--node"}, Type: "string", Label: "name|id", Required: true, Completes: "targets list", Description: "The target the node is, by its name or id."},
		{Key: "ttl", In: "body", Name: "ttlMinutes", Options: []string{"--ttl"}, Type: "integer", Label: "minutes", Minimum: new(5.0), Maximum: new(1440.0), Description: "How many minutes the token works. Default: the service's, 60."},
		{Key: "memory", In: "body", Name: "memoryLimitMb", Options: []string{"--memory"}, Type: "integer", Label: "MB", Minimum: new(64.0), Maximum: new(4096.0), Description: "The memory in MiB that the node's agent may use, from this join on. Default: what the node has, at first 128."},
		{Key: "outside", In: "body", Name: "outside", Options: []string{"--outside"}, Type: "boolean", Description: "The machine has no way to the private network: the line joins at the public address."},
	},
}}, operation.Command(platform.Nodes, index.Command{
	Command: "nodes resources",
	Summary: "Show the memory, the CPU, the load and the file systems of every node, as its agent last measured them.",
	Notes: []string{
		"Each agent sends its values every 15 seconds. They are current for one minute, then out-of-date: the agent may be down, or not reach the service. AGE counts from when the service received them.",
		"missing: the service received none since the node's last join, or the node has not joined. A - is a value that is not there, never zero.",
		"MEM USED is the used and the total memory. Used is the total minus the available memory.",
		"CONTAINERS is the memory for containers: what a new container can still get, and what all containers of the agents may use there. The second is the setting of `qits nodes usable-memory set`, or the total less 2 GiB. Free is that less the limits of the containers there and less what everything else on the machine uses. So what is set aside there is room to grow on top of what runs beside the containers, not the whole of it.",
		"CPU BUSY is the busy share of all cores, and the number of cores, over about 5 seconds.",
		"The second table is how much each node has to do, for a service that chooses one: containers are placed by memory only. BUSY and the waits are averaged over the time in OVER, about 30 seconds. A node is not in it while its agent does not say it.",
		"LOAD is Linux's load average of a minute, and the processors that it is of. It counts what waits for a disk too: as high as the processors with a low BUSY, it is most likely a disk.",
		"CPU WAIT and DISK WAIT are the share of the time in which some work waited for a processor or a disk. ALL IN DISK WAIT is that in which nothing else went on.",
		"A node can be a container itself, such as an LXC. (host) then marks a value of the container's host, with everything else that runs there, and (container) one of the container alone. (unknown): its agent cannot tell.",
		"One row for each file system of each node; the node's own values are the same in each of its rows. A file system counts when it can be written and is on a block device, once for each device.",
		"On a WSL2 node the storage is that of its virtual disk: Windows may have less free.",
		"A mount point with - for its sizes is one that the agent could not measure, because another mount covers it where the agent runs. -o json lists these in unmeasurableMountPoints.",
		"-o json has the service's answer, with every size in bytes.",
	},
	Examples: []string{"qits nodes resources", "qits nodes resources -o json"},
	Method:   "GET", Path: "/nodes/api/resources",
	Roles: []string{"qits:admin", "qits:admin-agent", "qits:desk-admin", "qits:desk", "qits:agent"},
}, nil, resources), showMaintenance, startMaintenance, addSchedule, addPublicEndpoint, removeNode,
	backupShow, backupHostSet, backupHostOff, backupRestoreTestSet, backupRestoreTestOff}

// resources is one table of all nodes: a row for each file system, and one for
// a node that has none.
func resources(call *handwritten.Call, v *answer.Value) {
	var rows [][]string
	for _, node := range v.Elements() {
		of := []string{node.Cell("target"), node.Cell("state"), age(node), memory(node), forContainers(node), cpu(node)}
		row := func(cells ...string) { rows = append(rows, append(slices.Clone(of), cells...)) }
		systems, unmeasurable := node.Items("fileSystems"), node.Texts("unmeasurableMountPoints")
		for _, system := range systems {
			row(system.Cell("mountPoint"), size(system, "usedBytes"), size(system, "sizeBytes"), size(system, "availableBytes"))
		}
		for _, mountPoint := range unmeasurable {
			row(answer.Dash(answer.Line(mountPoint)), "-", "-", "-")
		}
		if len(systems)+len(unmeasurable) == 0 {
			row("-", "-", "-", "-")
		}
	}
	call.Table([]string{"NODE", "STATE", "AGE", "MEM USED", "CONTAINERS", "CPU BUSY", "MOUNT", "USED", "SIZE", "AVAIL"}, rows)
	load(call, v)
}

// load is a table of its own with a row for each node, as the first one has no room for it. A service or an agent from
// before nodes-71 does not say it.
func load(call *handwritten.Call, v *answer.Value) {
	var rows [][]string
	for _, node := range v.Elements() {
		l := node.At("load")
		if l.Null() {
			continue
		}
		over, average := "-", "-"
		if !l.At("seconds").Null() {
			over = l.Cell("seconds") + "s"
		}
		if value, err := strconv.ParseFloat(l.Text("average.oneMinute"), 64); err == nil {
			average = fmt.Sprintf("%.1f of %s%s", value, l.Cell("average.cpus"), whose(l, "average"))
		}
		rows = append(rows, []string{
			node.Cell("target"), age(node), over, share(l, "busy", "percent"), average,
			share(l, "waiting", "cpuPercent"), share(l, "waiting", "ioPercent"), share(l, "waiting", "allIoPercent"),
		})
	}
	if len(rows) > 0 {
		call.Println()
		call.Table([]string{"NODE", "AGE", "OVER", "BUSY", "LOAD", "CPU WAIT", "DISK WAIT", "ALL IN DISK WAIT"}, rows)
	}
}

// share is "93.4% (container)", or "-" for one that is not known.
func share(load *answer.Value, part, name string) string {
	percent, err := strconv.ParseFloat(load.Text(part+"."+name), 64)
	if err != nil {
		return "-"
	}
	return fmt.Sprintf("%.1f%%%s", percent, whose(load, part))
}

// whose says of what a part of the load is, unless that is the machine itself.
func whose(load *answer.Value, part string) string {
	if of := load.Cell(part + ".of"); of != "machine" {
		return " (" + of + ")"
	}
	return ""
}

// A value that is not there is "-", for a zero would say that it was measured.

func size(v *answer.Value, path string) string {
	if v.At(path).Null() {
		return "-"
	}
	return operation.Bytes(v.Int(path))
}

func age(node *answer.Value) string {
	if node.At("ageSeconds").Null() {
		return "-"
	}
	return (time.Duration(node.Int("ageSeconds")) * time.Second).String()
}

// memory and cpu are one column each, so that the table has room for the file
// systems.

// memory is "2.8/7.8 GiB": used and total.
func memory(node *answer.Value) string {
	if node.At("memory").Null() {
		return "-"
	}
	return of(size(node, "memory.usedBytes"), size(node, "memory.totalBytes"))
}

// forContainers is "5.1/12.0 GiB": free and usable. A service from before nodes-64 does not say it.
func forContainers(node *answer.Value) string {
	if node.At("containerMemory").Null() {
		return "-"
	}
	return of(size(node, "containerMemory.freeBytes"), size(node, "containerMemory.usableBytes"))
}

// of is a part and its whole, the unit once when both have it.
func of(used, total string) string {
	if _, unit, found := strings.Cut(total, " "); found {
		used = strings.TrimSuffix(used, " "+unit)
	}
	return used + "/" + total
}

// cpu is "12.5% of 4": the busy share and the number of cores.
func cpu(node *answer.Value) string {
	if node.At("cpu").Null() {
		return "-"
	}
	busy := "-"
	if percent, err := strconv.ParseFloat(node.Text("cpu.busyPercent"), 64); err == nil {
		busy = fmt.Sprintf("%.1f%%", percent)
	}
	return busy + " of " + node.Cell("cpu.cores")
}

func invite(ctx context.Context, call *handwritten.Call) error {
	made, err := operation.Ask(ctx, call, platform.Nodes)
	if err != nil {
		return err
	}
	if made.Text("token") == "" { // the answer is not quoted: a token could be in it
		return failure.Failedf("The service made a join token, but its answer carries none.")
	}
	return call.Print(made, func() {
		what, line := "Paste this line on the machine of node", safetext.Line(made.Text("line"))
		if line == "" { // a service from before it had one
			what, line = "Join token for node", made.Text("token")
		}
		call.Println(line)
		call.Warn(what+" %s: shown only this once. It works once, until %s. Lost, `qits nodes invite` makes a new one; `qits nodes revoke-invite` takes it back.",
			safetext.Line(made.Text("node.target")), safetext.Line(made.Text("expiresAt")))
	})
}
