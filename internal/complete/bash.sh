# TAB for qits in bash 4.4 and newer: source <(qits completions bash)
# The installed qits knows the answers, so this stays the same after an update.
_qits() {
  local kind answer=()
  COMPREPLY=()
  mapfile -t answer < <(command qits 'complete!' bash "${COMP_TYPE-}" "${COLUMNS:-80}" "${COMP_WORDBREAKS-}" \
    "${BASH_ALIASES[$1]-}" "${COMP_LINE:0:COMP_POINT}" "${COMP_LINE:COMP_POINT}" 2>/dev/null </dev/null) || return 0
  kind=${answer[0]-}
  case $kind in
    files) compopt -o default || return 0 ;;
    open) compopt -o nospace || return 0 ;;
  esac
  COMPREPLY=("${answer[@]:1}")
  return 0
}
# bash does not look through an alias: those that begin with qits get the same.
_qits_register() {
  local name
  for name in "${!BASH_ALIASES[@]}"; do
    if [[ ${BASH_ALIASES[$name]} == qits || ${BASH_ALIASES[$name]} == "qits "* ]]; then
      complete -o nosort -F _qits -- "$name"
    fi
  done
  complete -o nosort -F _qits qits
}
_qits_register
unset -f _qits_register
