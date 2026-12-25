#!/bin/sh
# Writes its name and arguments to state/log. A file state/<name>.<word> for one
# of its arguments is its answer; its first line is the exit code. A file
# state/<name>.<word>.once answers once, before that one.
name=${0##*/}
line=$name
for word in "$@"; do line="$line|$word"; done
printf '%s\n' "$line" >> "$FAKES/log"
for word in "$@"; do
  file="$FAKES/$name.$word"
  # Only the shell's own means: PATH has no mv or rm.
  if [ -f "$file.once" ] && [ ! -f "$file.once.used" ]; then
    : > "$file.once.used"
    file="$file.once"
  fi
  if [ -f "$file" ]; then
    { read -r code; cat; } < "$file"
    case $word in configure) cat >> "$FAKES/log"; echo >> "$FAKES/log";; esac
    exit "$code"
  fi
done
exit 0
