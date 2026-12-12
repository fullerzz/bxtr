_bxtr() {
  local current="${COMP_WORDS[COMP_CWORD]}" line name
  local -a words=("${COMP_WORDS[@]:1:COMP_CWORD-1}")
  COMPREPLY=()
  if [[ $current == -* ]]; then
    words+=("$current")
  fi
  while IFS= read -r line; do
    name=${line%%:*}
    if [[ $name == "$current"* ]]; then
      COMPREPLY+=("$name")
    fi
  done < <(bxtr "${words[@]}" --generate-shell-completion)
}
complete -F _bxtr bxtr
