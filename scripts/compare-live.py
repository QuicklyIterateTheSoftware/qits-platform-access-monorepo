#!/usr/bin/env python3
"""Runs the generated GET commands through the Go and the Java qits against the
live platform, and compares the exit code and the `-o json` output.

    go build -o <go qits> ./cmd/qits     # without Java inside, so Go answers
    scripts/compare-live.py <go qits> <java qits> [text the command holds]

It only reads: a line that is no GET in commands.json is refused. It names the
paths that differ and never a value, which can be a secret. Go runs before and
after Java, and what changed between the two is not compared. Of every command,
also one that writes, it compares the options and positions in the help.
"""
import json
import os
import re
import subprocess
import sys
from pathlib import Path

INDEX = Path(__file__).parent.parent / "internal/index/commands.json"
COMMANDS = {c["command"]: c for s in json.loads(INDEX.read_text())["services"] for c in s["commands"]}
READS = {name: c for name, c in COMMANDS.items() if c["method"] == "GET"}
ENV = {**os.environ, "QITS_AUTO_UPDATE": "false", "COLUMNS": "80"}

# Where a value comes from: a reading command, and how to take it from the answer.
SOURCES = {
    "environment": ("deployments environments", lambda a: a["environments"][0]["id"]),
    "environment-name": ("deployments environments", lambda a: a["environments"][0]["name"]),
    "kind": ("orchestrator processes", lambda a: a[0]["kind"]),
    "node": ("swarm nodes list", lambda a: a[0]["id"]),
    "container": ("swarm containers list --node {node}", lambda a: a[0]["id"]),
    "config": ("swarm configs list", lambda a: a[0]["id"]),
    "service": ("targets swarm-services", lambda a: a[0]["name"]),
    "target": ("targets usage", lambda a: next(t["id"] for t in a["targets"] if t["online"])),
    "target-name": ("targets usage", lambda a: next(t["name"] for t in a["targets"] if t["online"])),
    "docker-container": ("targets docker ps --target {target}", lambda a: rows(a)[0]["Names"]),
    "docker-volume": ("targets docker inspect --target {target} {docker-container}", lambda a: next(m["Name"] for m in found(a, "Mounts") if m.get("Name"))),
    "lease": ("java targets leases", lambda a: rows(a)[0]["id"]),
    "workspace": ("workspaces items", lambda a: next(e["workspace"]["id"] for e in a["entries"] if e["workspace"]["runtimeStatus"] == "RUNNING")),
    "repository": ("java observe rules list", lambda a: found(a, "repositoryId")),
    "rule": ("java observe rules list", lambda a: found(a, "ruleId")),
    "work": ("workspaces items", lambda a: found(a, "qualifiedId")),
    "ecosystem": ("java maintenance artifacts", lambda a: a[0]["ecosystem"]),
    "artifact": ("java maintenance artifacts", lambda a: a[0]["name"]),
    "released": ("java maintenance adoption latest", lambda a: a["repositories"][0]["repository"]),
    "version": ("java maintenance adoption latest", lambda a: a["repositories"][0]["version"]),
    "request": ("deployments list --environment {environment}", lambda a: found(a, "requestId")),
}

# One line per case. A command without arguments needs none.
LINES = """
deployments list --environment {environment}
deployments list --environment {environment-name}
deployments requests show --request {request}
deployments requests show --request 00000000-0000-0000-0000-000000000000
deployments settings list --application qits-ci
deployments settings list --application qits-ci --environment {environment}
deployments settings list --application qits-ci --environment {environment-name}
deployments settings list --application no-such-application
maintenance adoption release {released} {version}
maintenance adoption release no-such-repository 1
maintenance bumps --project qits
maintenance bumps --repository {released}
maintenance dependencies dependents --ecosystem {ecosystem} --name {artifact}
maintenance dependencies dependents --ecosystem {ecosystem} --name {artifact} --all
maintenance dependencies list --kind internal
maintenance dependencies list --kind nonsense
maintenance dependencies list --name {artifact}
maintenance repositories dependents {released}
maintenance repositories downstream {released}
maintenance repositories show {released}
maintenance repositories show no-such-repository
maintenance sbom versions --ecosystem {ecosystem} --name {artifact}
maintenance sbom versions --ecosystem nonsense --name x
observe issues list --limit 0
observe issues list --limit 2
observe issues list --service qits-ci
observe issues list --state OPEN
observe issues list --state dismissed
observe issues list --state nonsense
observe rules show {repository} {rule}
observe rules show no-such-repository x
orchestrator runs --kind {kind}
orchestrator runs --kind {kind} --limit 2
orchestrator runs --kind {kind} --limit 0
orchestrator runs --kind nonsense
orchestrator runs
swarm configs show --config {config}
swarm containers list --node {node}
swarm containers list --node {node} --all
swarm containers logs --node {node} --container {container} --tail 5
swarm images list --node {node}
swarm networks list --node {node}
swarm nodes show --node {node}
swarm nodes tasks --node {node}
swarm services show --service {service}
swarm volumes list --node {node}
targets docker audit --target {target}
targets docker audit --target {target-name} --limit 3
targets docker df --target {target}
targets docker df --target {target-name}
targets docker inspect --target {target} {docker-container}
targets docker inspect --target {target} no-such-container
targets docker ps --target {target}
targets docker ps --target {target-name}
targets docker ps --target no-such-target
targets docker volume --target {target} {docker-volume}
targets leases show {lease}
targets leases show 00000000-0000-0000-0000-000000000000
workspaces active-process {workspace}
workspaces active-process x
workspaces agents plugins list --workspace {workspace}
workspaces agents sign-in status --workspace {workspace}
workspaces history {work}
workspaces history no-such-1
""".strip().splitlines()


def rows(answer):
    """The first list in the answer."""
    if isinstance(answer, list):
        return answer
    return next(v for v in answer.values() if isinstance(v, list) and v)


def found(answer, key):
    """The first value under the key, at any depth."""
    if isinstance(answer, dict):
        if answer.get(key):
            return answer[key]
        answer = list(answer.values())
    if isinstance(answer, list):
        for value in answer:
            if (hit := found(value, key)) is not None:
                return hit
    return None


def run(program, line):
    done = subprocess.run([program, *line.split(), "-o", "json"], capture_output=True, text=True, env=ENV,
                          stdin=subprocess.DEVNULL, timeout=120)
    return done.returncode, done.stdout, done.stderr


def differing(a, b, path=""):
    """The paths at which the two answers differ."""
    if isinstance(a, dict) and isinstance(b, dict):
        return {p for k in a.keys() | b.keys()
                for p in (differing(a[k], b[k], f"{path}.{k}") if k in a and k in b
                          else {f"{path}.{k} only in {'the first' if k in a else 'the second'}"})}
    if isinstance(a, list) and isinstance(b, list) and len(a) == len(b):
        return {p for i in range(len(a)) for p in differing(a[i], b[i], f"{path}[{i}]")}
    return set() if a == b and type(a) is type(b) else {path or "."}


def short(paths):
    """The paths without their places in lists."""
    return sorted({re.sub(r"\[\d+\]", "[]", p) for p in paths})


def compare(go, java, line):
    (exit_go, before, said), (exit_java, theirs, says) = run(go, line), run(java, line)
    _, after, _ = run(go, line)
    if exit_java == 2 and "Unmatched argument" in says:
        return "only Go", f"exit {exit_go}" + (": " + said.splitlines()[0] if exit_go else "")
    if exit_go != exit_java:
        return "DIFFERENT", f"exit {exit_go}, Java {exit_java}\n    Go:   {said[:200].strip()}\n    Java: {says[:200].strip()}"
    if before == theirs or after == theirs:
        return "equal", f"exit {exit_go}" + (": " + said.splitlines()[0][:150] if exit_go else "")
    try:
        ours, other = json.loads(before), json.loads(theirs)
        moving = short(differing(ours, json.loads(after)))
        for _ in range(4):  # docker lists mounts and networks in any order
            if set(short(differing(ours, other))) <= set(moving):
                break
            moving = short({*moving, *differing(ours, json.loads(run(go, line)[1]))})
    except ValueError:
        return "DIFFERENT", "the output is not JSON in both"
    left = [p for p in short(differing(ours, other)) if p not in moving]
    if left:
        return "DIFFERENT", "JSON at " + ", ".join(left[:12])
    return ("equal", "but for values that change: " + ", ".join(moving[:8])) if moving else ("DIFFERENT", "only the layout of the JSON")


def arguments(help_text):
    """The options and the names of the positions, as the help lists them."""
    options = set(re.findall(r"^ +(?:-\w, )?(--[a-z-]+)", help_text, re.M)) - {"--help", "--version", "--output"}
    return {o for o in options if not o.endswith("-url")} | set(re.findall(r"^      (<.+?>)", help_text, re.M))


def compare_help(go, java, command):
    ours, theirs = (subprocess.run([p, *command.split(), "--help"], capture_output=True, text=True, env=ENV) for p in (go, java))
    if f"Usage: qits {command} " not in " ".join(theirs.stdout.split()):  # the help of the group above it
        return "only Go", ""
    a, b = arguments(ours.stdout), arguments(theirs.stdout)
    if a == b:
        return "equal", ""
    return "DIFFERENT", f"Go {' '.join(sorted(a - b)) or '-'}, Java {' '.join(sorted(b - a)) or '-'}"


def main():
    go, java = sys.argv[1:3]
    only = sys.argv[3] if len(sys.argv) > 3 else ""
    values = {}

    def filled(text):
        return re.sub(r"\{([a-z-]+)\}", lambda m: str(value(m[1])), text)

    def value(name):
        if name not in values:
            line, take = SOURCES[name]
            program, line = (java, line[5:]) if line.startswith("java ") else (go, line)
            try:
                values[name] = take(json.loads(run(program, filled(line))[1]))
            except (ValueError, LookupError, StopIteration, TypeError):
                values[name] = None
        if values[name] is None:
            raise LookupError(f"the platform has no {name} now")
        return values[name]

    command_of = lambda line: max((c for c in READS if (line + " ").startswith(c + " ")), key=len, default=None)
    lines = [c for c in READS if not any(a.get("required") for a in READS[c].get("args", []))] + LINES
    for missing in READS.keys() - {command_of(line) for line in lines}:
        print("NO LINE    ", missing)
    count = {}
    for line in sorted(lines):
        if only not in line:
            continue
        if command_of(line) is None:
            sys.exit(f"{line} is no GET of commands.json")
        try:
            verdict, why = compare(go, java, filled(line))
        except LookupError as missing:
            verdict, why = "not run", missing.args[0]
        count[verdict] = count.get(verdict, 0) + 1
        print(f"{verdict:11} {line}  ({why})", flush=True)
    print(count, flush=True)
    count = {}
    for command in sorted(c for c in COMMANDS if only in c):
        verdict, why = compare_help(go, java, command)
        count[verdict] = count.get(verdict, 0) + 1
        if verdict == "DIFFERENT":
            print(f"{'ARGUMENTS':11} {command}  ({why})", flush=True)
    print("arguments:", count)


if __name__ == "__main__":
    main()
