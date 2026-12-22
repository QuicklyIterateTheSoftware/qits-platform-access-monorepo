# The platform's automation `cli-tapes` sources this file at each fold of a release request, and
# then calls `vhs` for each tape. Our tapes need no vhs: one test plays them all, in seconds. So
# this file plays them, and `vhs` only hands over the pictures. The automation commits the
# changed texts of tapes/golden, and uploads the pictures of those. See AGENTS.md, "The tapes".
#
# Sourced: no `exit`, and a command that fails ends the automation.
qits_tapes=$(mktemp -d)
QITS_GOLDEN_UPDATE=true QITS_TAPES_GIFS="$qits_tapes" go test -count=1 -run '^TestTapes$' ./cmd/qits

# The automation calls `vhs <file>`, whose first line is `Output <text or picture>`.
vhs() {
  qits_output=$(sed -n '1s/^Output //p' "$1")
  case "$qits_output" in
    *.gif) cp "$qits_tapes/$(basename "$qits_output")" "$qits_output" ;;
  esac
}
