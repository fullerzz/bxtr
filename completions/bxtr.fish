function __bxtr_perform_completion
  set -l args (commandline -opc)
  set -l current (commandline -ct)
  if string match -q -- '-*' "$current"
    set -a args "$current"
  end
  bxtr __complete $args[2..-1] | string replace ':' \t
end
complete -c bxtr -e
complete -c bxtr -f -a '(__bxtr_perform_completion)'
