# The worktree tape's scene, sourced while hidden: a long-running agent's container in small. A
# wrapper and its one submodule's origin under /tmp/qits-tapes/worktree/origins, a clone of the
# wrapper as the checkout (workspace/qits-qits), and item qits-7's worktrees beside it, made the way
# `qits worktree take` makes them (each through the clone it belongs to, on ticket/qits-7 from
# origin/main), with its Maven repository holding two versions of one artifact. The shared Maven
# repository is a directory of the scene (MAVEN_OPTS), so the flags the tape shows never depend on
# the machine. Fixed names and dates, so every commit has the same id on every play.
export GIT_AUTHOR_NAME=tapes GIT_AUTHOR_EMAIL=tapes@example.test GIT_AUTHOR_DATE=2026-01-01T09:00:00Z
export GIT_COMMITTER_NAME=tapes GIT_COMMITTER_EMAIL=tapes@example.test GIT_COMMITTER_DATE=2026-01-01T09:00:00Z
qits_scene=/tmp/qits-tapes/worktree
qits_origins=$qits_scene/origins
rm -rf "$qits_scene"
mkdir -p "$qits_origins" "$qits_scene/workspace" "$qits_scene/shared-m2"

git init -q -b main "$qits_origins/qits-demo-service"
echo one > "$qits_origins/qits-demo-service/Service.java"
git -C "$qits_origins/qits-demo-service" add Service.java
git -C "$qits_origins/qits-demo-service" commit -qm "Service.java: one"
git init -q -b main "$qits_origins/qits-qits"
echo one > "$qits_origins/qits-qits/README.md"
git -C "$qits_origins/qits-qits" add README.md
git -C "$qits_origins/qits-qits" commit -qm "README.md: one"
git -C "$qits_origins/qits-qits" -c protocol.file.allow=always submodule add -q --name qits-demo-service \
  ../qits-demo-service components/qits-demo/qits-demo-service
git -C "$qits_origins/qits-qits" commit -qm "declare qits-demo-service"

git clone -q "$qits_origins/qits-qits" "$qits_scene/workspace/qits-qits"
git -C "$qits_scene/workspace/qits-qits" -c protocol.file.allow=always submodule update -q --init

qits_item=$qits_scene/workspace/worktrees/qits-7
git -C "$qits_scene/workspace/qits-qits" worktree add -q --no-track -b ticket/qits-7 "$qits_item/qits-qits" origin/main
git -C "$qits_scene/workspace/qits-qits/components/qits-demo/qits-demo-service" worktree add -q --no-track \
  -b ticket/qits-7 "$qits_item/qits-demo-service" origin/main
mkdir -p "$qits_item/.m2/repository/eu/wohlben/qits/qits-demo-javalib/2026.101.90000" \
  "$qits_item/.m2/repository/eu/wohlben/qits/qits-demo-javalib/2026.102.90000"

export QITS_WORKTREE_CHECKOUT=$qits_scene/workspace/qits-qits
export MAVEN_OPTS="-Dmaven.repo.local=$qits_scene/shared-m2"
cd "$qits_scene/workspace"
unset qits_scene qits_origins qits_item
