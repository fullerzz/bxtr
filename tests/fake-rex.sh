#!/bin/sh
case "$*" in
  "--autostart=false config check "*)
    [ ! -e "$BXTR_TEST_REX/save" ] || echo '-- saved by hand' >> "$(cat "$BXTR_TEST_REX/save")"
    [ ! -e "$BXTR_TEST_REX/reject" ] || {
      echo '{"diagnostics":[{"severity":"error","message":"rejected by the fixture"}]}'
      exit 1
    } ;;
  "config reload")
    printf '{"actions":[{"name":"bxtr_generation","description":"%s via %s"}]}' \
      "$XDG_DATA_HOME/bxtr/$(readlink "$XDG_DATA_HOME/bxtr/active")" "$REX_CONFIG" > "$BXTR_TEST_REX/actions.json" ;;
  "--autostart=false actions --json") cat "$BXTR_TEST_REX/actions.json" 2>/dev/null ;;
  *) exit 64 ;;
esac
