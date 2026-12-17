#!/usr/bin/env bash
set -euo pipefail
bxtr=$(command -v "${1:-bxtr}")
case "$bxtr" in /*) ;; *) bxtr="$PWD/$bxtr" ;; esac
work=$(mktemp -d /tmp/bxtr-run.XXXXXX)
echo "Testing at $work"
mkdir "$work/home"
export HOME="$work/home"
cd "$work"
# All Git, mise, Rex and Baxter state for this run belongs to the fixture.
export XDG_CONFIG_HOME="$work/config" XDG_DATA_HOME="$work/data" XDG_STATE_HOME="$work/state" XDG_CACHE_HOME="$work/cache"
export MISE_DATA_DIR="$work/mise-data" MISE_CACHE_DIR="$work/mise-cache" MISE_STATE_DIR="$work/mise-state" MISE_CONFIG_DIR="$work/mise-config"
export REX_SERVER="unix://$work/server.sock" REX_CONFIG="$XDG_CONFIG_HOME/rex/init.lua"
unset REX_BLOCK REX_SESSION REX_CLIENT
mkdir -p "$XDG_CONFIG_HOME"/{rex,bxtr} "$MISE_CONFIG_DIR"
list="$XDG_CONFIG_HOME/bxtr/plugins.lua"
export GIT_CONFIG_GLOBAL="$work/git.conf" GIT_CONFIG_NOSYSTEM=1
mkdir fixture
git -C fixture init -qb main
cat > fixture/echo.lua <<'LUA'
return rex.args.label
LUA
git -C fixture add echo.lua
git -C fixture -c user.name=Proof -c user.email=p@invalid commit -qm initial
git config --global "url.file://$work/fixture.insteadOf" https://github.com/bxtr-tests/fixture.git
cat > "$list" <<'LUA'
return {
  {source="DeepanshuMishraa/leaf", tag="v0.21.0", module="lua/leaf/init.lua",
   tools={leaf="github:DeepanshuMishraa/leaf@0.21.0"},
   setup=function(plugin,ctx) plugin.setup({bin={ctx.tools.leaf}}) end},
  {source="bxtr-tests/fixture", branch="main", scripts={echo="echo.lua"}},
}
LUA
printf '%s\n' 'rex.action{name="proof_user",title="Proof",run=function() end}' > "$REX_CONFIG"
rex server run --listen "$REX_SERVER" --state-dir "$work/server-state" --restore=false --config "$REX_CONFIG" >"$work/server.log" 2>&1 &
server_pid=$!
trap 'kill "$server_pid" 2>/dev/null || true; wait "$server_pid" 2>/dev/null || true' EXIT
for _ in {1..60}; do
  if test -S "$work/server.sock"; then break; fi
  sleep 0.1
done
test -S "$work/server.sock" || { cat "$work/server.log"; exit 1; }
"$bxtr" init >> "$REX_CONFIG"
cp "$REX_CONFIG" "$work/base.lua"
echo '-- >>> leaf >>>' >>"$REX_CONFIG"
if "$bxtr" sync >err 2>&1; then exit 1; fi
grep 'leaf rex uninstall' err
cp "$work/base.lua" "$REX_CONFIG"
if "$bxtr" sync >err 2>&1; then exit 1; fi
grep 'tools install' err || { cat err; exit 1; }
"$bxtr" tools install
"$bxtr" sync --reload
rex actions >actions.txt
grep leaf_open actions.txt
grep proof_user actions.txt
rex new bxtr-proof --shell=none -- /bin/sh
export REX_SESSION=bxtr-proof
echo '# Baxter proof document' >"$work/document.md"
rex 'do' -s bxtr-proof -b "$(rex block ls -s bxtr-proof -q --short=false | head -1)" leaf_open "target=$work/document.md"
for _ in {1..80}; do
  rex capture -s bxtr-proof --trim > capture.txt
  if grep -q 'Baxter proof document' capture.txt; then break; fi
  sleep 0.1
done
grep 'Baxter proof document' capture.txt
"$bxtr" run bxtr-tests/fixture echo -- 'label=Baxter proof' | grep 'Baxter proof'
if "$bxtr" run bxtr-tests/fixture echo -- --args '{'; then exit 1; fi
"$bxtr" run bxtr-tests/fixture echo -- --args '{"label":"from json"}' | grep 'from json'
cp "$XDG_CONFIG_HOME/bxtr/plugins.lock.json" lock-copy
printf '%s\n' 'return "updated"' > fixture/echo.lua
git -C fixture -c user.name=Proof -c user.email=p@invalid commit -qam advanced
"$bxtr" sync
cmp lock-copy "$XDG_CONFIG_HOME/bxtr/plugins.lock.json"
# Restore into a second data directory using only the portable inputs.
XDG_DATA_HOME="$work/restored" "$bxtr" sync
XDG_DATA_HOME="$work/restored" "$bxtr" run bxtr-tests/fixture echo -- label=restored | grep restored
cmp lock-copy "$XDG_CONFIG_HOME/bxtr/plugins.lock.json"
"$bxtr" update bxtr-tests/fixture
"$bxtr" run bxtr-tests/fixture echo | grep updated
# Switch to the version selected in the user's isolated mise configuration.
printf '%s\n' '[tools]' '"github:DeepanshuMishraa/leaf" = "0.21.0"' > "$MISE_CONFIG_DIR/config.toml"
sed 's/leaf="github:DeepanshuMishraa\/leaf@0.21.0"/leaf="active"/' "$list" > active-list
cp active-list "$list"
"$bxtr" sync
cp "$list" good-list
cp "$XDG_CONFIG_HOME/bxtr/plugins.lock.json" good-lock
sed 's/plugin.setup({bin={ctx.tools.leaf}})/error("broken setup")/' good-list > "$list"
if "$bxtr" sync; then exit 1; fi
cmp good-lock "$XDG_CONFIG_HOME/bxtr/plugins.lock.json"
"$bxtr" run bxtr-tests/fixture echo | grep updated
printf '%s\n' 'return {}' >"$list"
"$bxtr" sync --reload
rex actions >actions.txt
if grep -q leaf_open actions.txt;then exit 1;fi
grep proof_user actions.txt
checkout="$XDG_DATA_HOME/bxtr/checkouts/deepanshumishraa/leaf"
test -n "$(ls -A "$checkout")"
"$bxtr" clean
test -z "$(ls -A "$checkout")"
mise which leaf --tool=github:DeepanshuMishraa/leaf@0.21.0
# Manage the list from the command line. The fixture has no release tag, so
# add declares its default branch.
"$bxtr" add bxtr-tests/fixture --script echo=echo.lua --reload
grep 'branch = "main"' "$list"
"$bxtr" run bxtr-tests/fixture echo | grep updated
"$bxtr" add DeepanshuMishraa/leaf --tag v0.21.0 --tool leaf=github:DeepanshuMishraa/leaf@0.21.0 --reload
grep 'module = "lua/leaf/init.lua"' "$list"
"$bxtr" update --check > check
grep 'bxtr-tests/fixture: up to date' check
grep 'DeepanshuMishraa/leaf: .* is available (declared: v0.21.0)' check
"$bxtr" doctor >doctor.txt || { cat doctor.txt; exit 1; }
grep 'the running Rex server loaded the active generation' doctor.txt
grep 'No problems found, 0 warning(s).' doctor.txt
"$bxtr" remove DeepanshuMishraa/leaf
"$bxtr" remove bxtr-tests/fixture --reload
cmp "$list" - <<'LUA'
return {
}
LUA
test -z "$(ls -A "$checkout")"
test -z "$(ls -A "$XDG_DATA_HOME/bxtr/checkouts/bxtr-tests/fixture")"
confirmed=$(readlink "$XDG_DATA_HOME/bxtr/live")
cp "$REX_CONFIG" other.lua
for _ in 1 2; do
  if REX_CONFIG="$work/other.lua" "$bxtr" sync --reload >err 2>&1; then exit 1; fi
  grep "could not confirm live activation" err
done
"$bxtr" clean
test -d "$XDG_DATA_HOME/bxtr/$confirmed"
echo 'Baxter acceptance passed.'
# Clean up only the mktemp tree produced by this run. Keep failures for inspection.
kill "$server_pid"
wait "$server_pid" || true
trap - EXIT
cd /
rm -rf "$work"
