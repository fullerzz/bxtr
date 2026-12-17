#!/usr/bin/env bash
# Run from the repository root with an empty environment except PATH.
set -euo pipefail
binary="$PWD/bin/bxtr"
proof="$PWD/artifacts/revisions"
mkdir -p "$proof"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp tests/fake-rex.sh "$work/rex"
chmod 700 "$work/rex"
cd "$work"
export HOME="$PWD" PATH="$PWD:$PATH" BXTR_TEST_REX="$PWD"
export XDG_CONFIG_HOME="$PWD/config" XDG_DATA_HOME="$PWD/data" REX_CONFIG="$PWD/config/rex/init.lua"
export GIT_CONFIG_NOSYSTEM=1 GIT_ALLOW_PROTOCOL=file
export GIT_AUTHOR_DATE=2026-01-01T00:00:00Z GIT_COMMITTER_DATE=2026-01-01T00:00:00Z
mkdir -p config/bxtr config/rex
git init -qb main fixture
git config --global "url.file://$PWD/fixture.insteadOf" https://github.com/demo/plugin.git
lock=config/bxtr/plugins.lock.json
list=config/bxtr/plugins.lua

commit_fixture() {
  echo "return '$1'" > fixture/echo.lua
  git -C fixture add echo.lua
  git -C fixture -c user.name=Fixture -c user.email=test@example.invalid commit -qm "$1"
  git -C fixture rev-parse HEAD
}

run() {
  local status=0
  echo "$ bxtr $*"
  "$binary" "$@" >stdout 2>stderr || status=$?
  cat stdout stderr | sed "s|$work|<fixture>|g"
  echo "exit $status"
  return "$status"
}

check_generation() {
  local root="$XDG_DATA_HOME/bxtr"
  printf '%s %s\n' "$1" "$(readlink "$root/active")" >> "$proof/generations.txt"
  cmp "$lock" "$root/active/pins.json"
  if ! grep -Fq "\"commit\": \"$2\"" "$lock"; then
    echo "$1 expected commit $2, got" >&2
    cat "$lock" >&2
    exit 1
  fi
  grep -Fq "/$2/echo.lua" "$root/active/scripts.json"
  git -C fixture show "$2:echo.lua" | cmp - "$root/checkouts/demo/plugin/$2/echo.lua"
  run list
  test "$(cat stdout)" = "demo/plugin ${2:0:7}"
}

scenario() {
  : > "$proof/generations.txt"
  : > "$proof/lock-before.json"
  : > "$proof/lock-after.json"
  echo '{"passed":false}' > "$proof/assertions.json"
  run --version
  run init
  cp stdout "$REX_CONFIG"
  echo 'return {{source="demo/plugin", branch="main", scripts={echo="echo.lua"}}}' > "$list"
  first=$(commit_fixture A)
  run list
  test "$(cat stdout)" = 'demo/plugin unlocked'
  run sync
  check_generation initial "$first"
  cp "$lock" "$proof/lock-before.json"

  second=$(commit_fixture B)
  test "$first" != "$second"
  run sync
  cmp "$proof/lock-before.json" "$lock"
  check_generation pinned "$first"
  run update demo/plugin
  check_generation updated "$second"
  cp "$lock" "$proof/lock-after.json"

  # A fresh checkout must restore the lock even after main moves again.
  third=$(commit_fixture C)
  test "$third" != "$second"
  echo "Cold restore with main at $third and lock at $second"
  export XDG_DATA_HOME="$PWD/restored"
  run sync
  cmp "$proof/lock-after.json" "$lock"
  check_generation restored "$second"
  active=$(readlink restored/bxtr/active)
  touch reject
  if run remove demo/plugin; then exit 1; fi
  grep -Fq "rejected by the fixture" stderr
  test "$active" = "$(readlink restored/bxtr/active)"
  cmp "$proof/lock-after.json" "$lock"
  check_generation rejected "$second"
  printf '{"passed":true,"initial":"%s","pinned":"%s","updated":"%s","branchAtRestore":"%s","restored":"%s","afterRejection":"%s"}\n' \
    "$first" "$first" "$second" "$third" "$second" "$second" > "$proof/assertions.json"
}
scenario 2>&1 | tee "$proof/transcript.txt"
