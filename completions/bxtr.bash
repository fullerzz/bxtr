_bxtr() {
  local current="${COMP_WORDS[COMP_CWORD]}" line name word
  local -a words=()
  for word in "${COMP_WORDS[@]:1:COMP_CWORD-1}"; do
    case $word in
      \"*\"|\'*\') word=${word:1:${#word}-2} ;;
    esac
    words+=("$word")
  done
  COMPREPLY=()
  if [[ $current == -* ]]; then
    words+=("$current")
  fi
  while IFS= read -r line; do
    name=${line%%:*}
    if [[ $name == "$current"* ]]; then
      COMPREPLY+=("$name")
    fi
  done < <(bxtr __complete "${words[@]}")
}
complete -F _bxtr bxtr
