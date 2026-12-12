#compdef bxtr
_bxtr() {
  local -a args opts
  args=("${(@Q)words[2,CURRENT-1]}")
  if [[ $PREFIX == -* ]]; then
    args+=("$PREFIX")
  fi
  opts=("${(@f)$(bxtr __complete "${args[@]}")}")
  if [[ -n $opts[1] ]]; then
    _describe 'values' opts
  fi
}
compdef _bxtr bxtr
