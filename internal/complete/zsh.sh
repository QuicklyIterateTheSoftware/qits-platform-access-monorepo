# TAB for qits in zsh: source <(qits completions zsh)
# It may stand before or after compinit. The installed qits knows the answers,
# so this stays the same after an update.
emulate zsh -c '
_qits() {
  setopt local_options "${(@)_comp_options}" # what the functions of compinit need
  local kind
  local -a answer
  answer=("${(@f)$(command qits "complete!" zsh "${COLUMNS:-80}" "$IPREFIX$QIPREFIX$PREFIX" "$CURRENT" "${(@)words}" 2>/dev/null </dev/null)}")
  kind=$answer[1]
  shift answer
  if [[ $kind == *= ]]; then
    compset -P 1 "*="
    kind=${kind%=}
  fi
  if [[ $kind == files ]]; then
    _files
    return
  fi
  (( $#answer )) || return 1
  local -a more
  more=(-M "m:{[:lower:][:upper:]}={[:upper:][:lower:]}")
  [[ $kind == open ]] && more+=(-S "")
  _describe -V qits answer "${(@)more}"
}
# compinit forgets what was there before it, so this waits for the first prompt.
_qits_ready() {
  precmd_functions=("${(@)precmd_functions:#_qits_ready}")
  if (( ! $+functions[compdef] )); then
    autoload -Uz compinit
    compinit -D -i
  fi
  compdef _qits qits
}
typeset -ga precmd_functions
precmd_functions=("${(@)precmd_functions:#_qits_ready}" _qits_ready)
'
