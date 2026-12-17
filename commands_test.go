package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"bxtr/internal/executable"
	"bxtr/internal/selfupdate"
)

// The Rex stand-in accepts every configuration until the file reject exists.
// While the file save names a path, each check appends a line to that path,
// as a user who saves plugins.lua during a command does.
// A reload makes it report the generation that is active on disk.
const fakeRex = `#!/bin/sh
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
`

// The mise stand-in installs any exact specification as an empty script.
const fakeMise = `#!/bin/sh
installed() { printf '%s/%s' "$BXTR_TEST_MISE" "$(printf '%s' "$1" | tr '/:@' '___')"; }
case "$1" in
	which)
		if [ "$2" = --version ]; then
			[ -x "$(installed "${3#--tool=}")" ] || exit 1
			printf '%s\n' "${3##*@}"
		else
			[ -x "$(installed "${2#--tool=}")" ] || exit 1
			installed "${2#--tool=}"
		fi ;;
	latest) printf '%s\n' "${3##*@}" ;;
	install) printf '#!/bin/sh\n' > "$(installed "$3")" && chmod +x "$(installed "$3")" ;;
	*) exit 95 ;;
esac
`

// world is an isolated installation: its own configuration, data, Rex and
// mise stand-ins, and GitHub repositories served from local directories.
type world struct {
	t                        *testing.T
	dir, list, lock, data    string
	config, rexState, origin string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	dir := t.TempDir()
	w := &world{
		t: t, dir: dir,
		list:     filepath.Join(dir, "config", "bxtr", "plugins.lua"),
		lock:     filepath.Join(dir, "config", "bxtr", "plugins.lock.json"),
		data:     filepath.Join(dir, "data", "bxtr"),
		config:   filepath.Join(dir, "config", "rex", "init.lua"),
		rexState: filepath.Join(dir, "rex"),
		origin:   filepath.Join(dir, "origin"),
	}
	bin := filepath.Join(dir, "bin")
	for _, path := range []string{bin, w.rexState, w.origin, filepath.Join(dir, "mise"), filepath.Dir(w.config)} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	w.write(w.config, "-- user configuration\n"+loaderLine+"\n")
	for name, script := range map[string]string{"rex": fakeRex, "mise": fakeMise} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil { // #nosec G306 -- private executable fixture.
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("REX_CONFIG", w.config)
	t.Setenv("BXTR_TEST_REX", w.rexState)
	t.Setenv("BXTR_TEST_MISE", filepath.Join(dir, "mise"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return w
}

func (w *world) write(path, content string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

// read returns a file's contents, or "" for a file that does not exist.
func (w *world) read(path string) string {
	w.t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- A path inside the test's temporary directory.
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		w.t.Fatal(err)
	}
	return string(data)
}

// run invokes bxtr and fails the test if the command fails.
func (w *world) run(args ...string) string {
	w.t.Helper()
	out, err := runCLI(w.t, args...)
	if err != nil {
		w.t.Fatalf("bxtr %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// fail invokes bxtr and requires an error that contains message.
func (w *world) fail(message string, args ...string) string {
	w.t.Helper()
	out, err := runCLI(w.t, args...)
	if err == nil || !strings.Contains(err.Error(), message) {
		w.t.Fatalf("bxtr %s = %v; want %q\n%s", strings.Join(args, " "), err, message, out)
	}
	return out
}

func (w *world) contains(text string, parts ...string) {
	w.t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			w.t.Fatalf("missing %q in:\n%s", part, text)
		}
	}
}

// repository stands in for a public GitHub repository.
type repository struct {
	w    *world
	path string
}

func (w *world) repository(source string) *repository {
	w.t.Helper()
	r := &repository{w: w, path: filepath.Join(w.origin, source)}
	if err := os.MkdirAll(r.path, 0o700); err != nil {
		w.t.Fatal(err)
	}
	r.git("init", "--quiet", "--initial-branch=main")
	global := exec.Command("git", "config", "--global", "url.file://"+r.path+".insteadOf", "https://github.com/"+source+".git") // #nosec G204 -- fixed arguments for the test's own Git configuration.
	if out, err := global.CombinedOutput(); err != nil {
		w.t.Fatalf("git config: %v\n%s", err, out)
	}
	return r
}

func (r *repository) git(args ...string) string {
	r.w.t.Helper()
	identity := []string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}
	cmd := exec.Command("git", slices.Concat(identity, args)...) // #nosec G204 -- The test supplies Git arguments for its temporary repository.
	cmd.Dir = r.path
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.w.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes files, commits them, tags the commit, and returns its hash.
func (r *repository) commit(files map[string]string, tags ...string) string {
	r.w.t.Helper()
	for name, content := range files {
		r.w.write(filepath.Join(r.path, name), content)
	}
	r.git("add", "--all")
	r.git("commit", "--quiet", "--allow-empty", "-m", "change")
	for _, tag := range tags {
		r.git("tag", tag)
	}
	return r.git("rev-parse", "HEAD")
}

func TestAddAndRemove(t *testing.T) {
	w := newWorld(t)
	plugin := w.repository("owner/plugin")
	plugin.commit(map[string]string{"lua/plugin/init.lua": "return {}"}, "v1.0.0")
	release := plugin.commit(map[string]string{"lua/plugin/extra.lua": "return {}"}, "v1.1.0", "v2.0.0-rc.1")
	plugin.commit(map[string]string{"lua/plugin/unreleased.lua": "return {}"})
	scripts := w.repository("owner/scripts")
	head := scripts.commit(map[string]string{"echo.lua": "return 1"})

	out := w.run("add", "owner/plugin")
	w.contains(out, "owner/plugin: adding tag v1.1.0", "owner/plugin: "+release, "Installed and validated 1 plugin(s)", "lua/plugin/init.lua")
	want := "return {\n\t{\n\t\tsource = \"owner/plugin\",\n\t\ttag = \"v1.1.0\",\n\t\tmodule = \"lua/plugin/init.lua\",\n\t},\n}\n"
	if got := w.read(w.list); got != want {
		t.Fatalf("plugins.lua:\n%s", got)
	}
	w.contains(w.read(w.lock), release)
	w.contains(w.read(filepath.Join(w.data, "active", "loader.lua")), filepath.Join("checkouts", "owner", "plugin", release))

	before := w.read(w.list)
	w.fail("already declared", "add", "Owner/Plugin", "--branch", "main")
	out = w.run("add", "owner/scripts", "--script", "echo=echo.lua", "--script", "second=echo.lua")
	w.contains(out, "owner/scripts: adding branch main", "owner/scripts: "+head, "Installed and validated 2 plugin(s)")
	w.contains(w.read(w.list), before[:len(before)-2], `scripts = { echo = "echo.lua", second = "echo.lua" },`)
	w.contains(w.read(filepath.Join(w.data, "active", "scripts.json")), `"echo"`)

	checkout := filepath.Join(w.data, "checkouts", "owner", "plugin", release)
	if _, err := os.Stat(checkout); err != nil {
		t.Fatal(err)
	}
	w.fail("absent from the list", "remove", "owner/other")
	out = w.run("remove", "OWNER/plugin")
	w.contains(out, "owner/plugin: removed", "Installed and validated 1 plugin(s)")
	if got := w.read(w.list); strings.Contains(got, "owner/plugin") || !strings.Contains(got, "owner/scripts") {
		t.Fatalf("plugins.lua:\n%s", got)
	}
	if strings.Contains(w.read(w.lock), "owner/plugin") {
		t.Fatalf("the lock keeps the removed plugin:\n%s", w.read(w.lock))
	}
	if _, err := os.Stat(checkout); !os.IsNotExist(err) {
		t.Fatalf("remove kept the checkout: %v", err)
	}
	w.run("remove", "owner/scripts")
	if got := w.read(w.list); got != "return {\n}\n" {
		t.Fatalf("plugins.lua:\n%s", got)
	}
}

func TestAddSelectsRevisionAndModule(t *testing.T) {
	w := newWorld(t)
	untagged := w.repository("owner/untagged")
	first := untagged.commit(map[string]string{"init.lua": "return {}"})
	untagged.git("branch", "-m", "trunk")
	second := untagged.commit(map[string]string{"other.lua": "return {}"})
	several := w.repository("owner/several")
	several.commit(map[string]string{"init.lua": "", "lua/a/init.lua": "", "lua/b/init.lua": ""}, "v1.0.0")
	empty := w.repository("owner/empty")
	empty.commit(map[string]string{"README.md": ""}, "v1.0.0")

	w.contains(w.run("add", "owner/untagged"), "adding branch trunk", second)
	w.contains(w.read(w.list), `branch = "trunk"`, `module = "init.lua"`)
	w.run("remove", "owner/untagged")
	w.contains(w.run("add", "owner/untagged", "--commit", first), "adding commit "+first)
	before := w.read(w.list)

	w.fail("found several modules (init.lua, lua/a/init.lua, lua/b/init.lua); pass --module PATH", "add", "owner/several")
	w.fail("pass --module PATH or --script NAME=PATH", "add", "owner/empty")
	w.fail("module: ", "add", "owner/empty", "--module", "missing.lua")
	w.fail(`module "../x.lua" must be a checkout-relative file path`, "add", "owner/empty", "--module", "../x.lua")
	w.fail("owner/empty tag \"v9\"", "add", "owner/empty", "--tag", "v9", "--module", "README.md")
	w.fail("names no declared tool", "add", "owner/several", "--module", "init.lua", "--signer", "tool=owner/several/.github/workflows/release.yml")
	if got := w.read(w.list); got != before {
		t.Fatalf("a failed add changed plugins.lua:\n%s", got)
	}
	w.run("add", "owner/several", "--module", "lua/b/init.lua", "--tag", "v1.0.0")
	w.contains(w.read(w.list), before[:len(before)-2], `module = "lua/b/init.lua"`)
}

func TestAddKeepsFilesWhenRexRejects(t *testing.T) {
	w := newWorld(t)
	w.repository("owner/plugin").commit(map[string]string{"init.lua": "return {}"}, "v1.0.0")
	w.write(filepath.Join(w.rexState, "reject"), "")
	w.fail("rejected by the fixture", "add", "owner/plugin")
	if _, err := os.Stat(w.list); !os.IsNotExist(err) {
		t.Fatalf("a rejected add created plugins.lua: %v", err)
	}
	if err := os.Remove(filepath.Join(w.rexState, "reject")); err != nil {
		t.Fatal(err)
	}
	w.run("add", "owner/plugin")
	w.repository("owner/second").commit(map[string]string{"init.lua": "return {}"}, "v1.0.0")
	list, lock := w.read(w.list), w.read(w.lock)
	active, err := os.Readlink(filepath.Join(w.data, "active"))
	if err != nil {
		t.Fatal(err)
	}
	w.write(filepath.Join(w.rexState, "reject"), "")
	w.fail("rejected by the fixture", "add", "owner/second")
	w.fail("rejected by the fixture", "remove", "owner/plugin")
	now, err := os.Readlink(filepath.Join(w.data, "active"))
	if err != nil || now != active || w.read(w.list) != list || w.read(w.lock) != lock {
		t.Fatalf("a rejected change left a trace: %v", err)
	}
}

// The lock cannot be written, so activation fails after plugins.lua changed.
func TestFailedActivationRestoresTheList(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	w := newWorld(t)
	w.repository("owner/plugin").commit(map[string]string{"init.lua": "return {}"}, "v1.0.0")
	w.repository("owner/second").commit(map[string]string{"init.lua": "return {}"}, "v1.0.0")
	// plugins.lua links into a dotfiles directory that stays writable.
	dotfiles := filepath.Join(w.dir, "dotfiles", "plugins.lua")
	config := filepath.Dir(w.list)
	for _, dir := range []string{filepath.Dir(dotfiles), config} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(dotfiles, w.list); err != nil {
		t.Fatal(err)
	}
	w.write(w.lock+".bxtr-lock", "")
	protect := func(mode os.FileMode) {
		t.Helper()
		if err := os.Chmod(config, mode); err != nil { // #nosec G302 -- The test directory must stay traversable.
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { protect(0o700) })

	protect(0o500)
	w.fail("permission denied", "add", "owner/plugin")
	if _, err := os.Stat(dotfiles); !os.IsNotExist(err) {
		t.Fatalf("a failed add left the new list: %v", err)
	}
	if target, err := os.Readlink(w.list); err != nil || target != dotfiles {
		t.Fatalf("a failed add changed the link: %q, %v", target, err)
	}
	protect(0o700)
	w.run("add", "owner/plugin")
	list := w.read(dotfiles)
	protect(0o500)
	w.fail("permission denied", "add", "owner/second")
	w.fail("permission denied", "remove", "owner/plugin")
	if got := w.read(dotfiles); got != list {
		t.Fatalf("a failed change kept its edit:\n%s", got)
	}
}

func TestManualSaveDuringCommandWins(t *testing.T) {
	w := newWorld(t)
	w.repository("owner/plugin").commit(map[string]string{"init.lua": "return {}"}, "v1.0.0")
	w.repository("owner/second").commit(map[string]string{"init.lua": "return {}"}, "v1.0.0")
	w.write(filepath.Join(w.rexState, "save"), w.list)
	w.fail("changed while Baxter worked", "add", "owner/plugin")
	if got := w.read(w.list); got != "-- saved by hand\n" {
		t.Fatalf("plugins.lua:\n%s", got)
	}
	if err := os.Remove(filepath.Join(w.rexState, "save")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(w.list); err != nil {
		t.Fatal(err)
	}
	w.run("add", "owner/plugin")
	list, lock := w.read(w.list), w.read(w.lock)
	w.write(filepath.Join(w.rexState, "save"), w.list)
	w.fail("changed while Baxter worked", "add", "owner/second")
	w.fail("changed while Baxter worked", "remove", "owner/plugin")
	if got := w.read(w.list); got != list+"-- saved by hand\n-- saved by hand\n" || w.read(w.lock) != lock {
		t.Fatalf("plugins.lua:\n%s", got)
	}
}

// The directory accepts the new list but cannot be synced, so the write
// reports an error after the file changed.
func TestFailedWriteRestoresTheList(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	w := newWorld(t)
	w.repository("owner/plugin").commit(map[string]string{"init.lua": "return {}"}, "v1.0.0")
	w.repository("owner/second").commit(map[string]string{"init.lua": "return {}"}, "v1.0.0")
	w.run("add", "owner/plugin")
	list, lock := w.read(w.list), w.read(w.lock)
	config := filepath.Dir(w.list)
	if err := os.Chmod(config, 0o300); err != nil { // #nosec G302 -- The test directory must stay writable and traversable.
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(config, 0o700) }) // #nosec G302 -- Restore the private test directory.
	w.fail("write "+w.list, "add", "owner/second")
	w.fail("write "+w.list, "remove", "owner/plugin")
	if w.read(w.list) != list || w.read(w.lock) != lock {
		t.Fatalf("a failed write kept its edit:\n%s", w.read(w.list))
	}
}

func TestAddRefusesComputedList(t *testing.T) {
	w := newWorld(t)
	w.repository("owner/plugin").commit(map[string]string{"init.lua": "return {}"}, "v1.0.0")
	list := "local list = {}\nreturn list\n"
	w.write(w.list, list)
	w.fail("needs a manual edit", "add", "owner/plugin")
	w.fail("bxtr entry owner/plugin", "add", "owner/plugin")
	if w.read(w.list) != list {
		t.Fatal("a refused add changed plugins.lua")
	}
}

func TestAddInstallsToolsAndReloads(t *testing.T) {
	w := newWorld(t)
	plugin := w.repository("owner/plugin")
	plugin.commit(map[string]string{"init.lua": "return {}"}, "v1.0.0")
	out := w.run("add", "owner/plugin", "--tool", "helper=github:owner/plugin[exe=a,b]@1.0.0", "--reload")
	w.contains(out, "owner/plugin: helper ready", "Confirmed the new Baxter generation in the running Rex server.")
	w.contains(w.read(w.list), `tools = { helper = "github:owner/plugin[exe=a,b]@1.0.0" },`)
	w.contains(w.read(filepath.Join(w.data, "active", "loader.lua")), `["helper"] = "`+filepath.Join(w.dir, "mise"))

	// A newer release moves the tag and the tool together.
	next := plugin.commit(map[string]string{"new.lua": "return {}"}, "v1.2.0")
	out = w.run("update", "--latest")
	w.contains(out, "owner/plugin: tag v1.0.0 -> v1.2.0", "owner/plugin: helper ready", next)
	w.contains(w.read(w.list), `tag = "v1.2.0"`, `helper = "github:owner/plugin[exe=a,b]@1.2.0"`)
	w.contains(w.read(filepath.Join(w.data, "active", "loader.lua")), "github_owner_plugin[exe=a,b]_1.2.0")
}

func TestUpdateChecksAndMovesTags(t *testing.T) {
	w := newWorld(t)
	tagged := w.repository("owner/tagged")
	old := tagged.commit(map[string]string{"init.lua": "return 1"}, "v1.0.0")
	branch := w.repository("owner/branch")
	first := branch.commit(map[string]string{"init.lua": "return 1"})
	pinned := w.repository("owner/pinned")
	commit := pinned.commit(map[string]string{"init.lua": "return 1"})
	w.run("add", "owner/tagged")
	w.run("add", "owner/branch")
	w.run("add", "owner/pinned", "--commit", commit)

	out := w.run("update", "--check")
	w.contains(out, "owner/tagged: up to date", "owner/branch: up to date", "owner/pinned: fixed at commit "+commit)
	if strings.Contains(out, "Run bxtr update") {
		t.Fatalf("nothing changed upstream:\n%s", out)
	}

	release := tagged.commit(map[string]string{"init.lua": "return 2"}, "v1.1.0", "v1.2.0-rc.1")
	second := branch.commit(map[string]string{"init.lua": "return 2"})
	list, lock := w.read(w.list), w.read(w.lock)
	out = w.run("update", "--check")
	w.contains(out,
		"owner/tagged: v1.1.0 is available (declared: v1.0.0)",
		"owner/branch: branch main moved: "+first+" -> "+second,
		"Run bxtr update to install 1 new commit(s).",
		"Run bxtr update --latest to move to 1 newer release(s).")
	w.contains(w.run("update", "--check", "owner/branch"), "Run bxtr update owner/branch to install")
	if w.read(w.list) != list || w.read(w.lock) != lock {
		t.Fatal("update --check changed files")
	}
	w.fail("--check changes nothing", "update", "--check", "--latest")

	out = w.run("update")
	w.contains(out, "owner/branch: "+first+" -> "+second, "owner/tagged: v1.1.0 is available (declared: v1.0.0); run bxtr update --latest owner/tagged")
	if w.read(w.list) != list || !strings.Contains(w.read(w.lock), old) {
		t.Fatal("update moved a tag declaration without --latest")
	}

	out = w.run("update", "--latest", "owner/tagged")
	w.contains(out, "owner/tagged: tag v1.0.0 -> v1.1.0", "owner/tagged: "+old+" -> "+release)
	w.contains(w.read(w.list), `tag = "v1.1.0"`)
	w.contains(w.read(w.lock), release, `"value": "v1.1.0"`)
	w.contains(w.run("update", "--check"), "owner/tagged: up to date", "owner/branch: up to date")

	// A list that computes the tag stays as it is and names the edit to make.
	tagged.commit(map[string]string{"init.lua": "return 3"}, "v1.3.0")
	computed := strings.Replace(w.read(w.list), `tag = "v1.1.0"`, `tag = "v1.1" .. ".0"`, 1)
	w.write(w.list, computed)
	w.run("sync")
	lock = w.read(w.lock)
	w.fail(`set the tag of owner/tagged to "v1.3.0", then run bxtr sync`, "update", "--latest")
	if w.read(w.list) != computed || w.read(w.lock) != lock {
		t.Fatal("a refused update changed files")
	}
}

func TestDoctor(t *testing.T) {
	w := newWorld(t)
	out := w.run("doctor")
	w.contains(out, "ok    git: ", "ok    rex: ", "warn  no plugin list at "+w.list, "Run bxtr add OWNER/REPO", "ok    "+w.config+" contains the Baxter loader line", "No problems found, 1 warning(s).")
	if _, err := os.Stat(w.data); !os.IsNotExist(err) {
		t.Fatalf("doctor created the data directory: %v", err)
	}

	plugin := w.repository("owner/plugin")
	release := plugin.commit(map[string]string{"init.lua": "return {}"}, "v1.0.0")
	w.run("add", "owner/plugin", "--tool", "helper=github:owner/plugin@1.0.0")
	out = w.run("doctor")
	w.contains(out,
		"ok    1 plugin(s) declared in "+w.list,
		"ok    1 checkout(s) match the commits in "+w.lock,
		"ok    mise: ",
		"ok    1 declared tool(s) resolve through mise",
		"matches the plugin list and the lock",
		"ok    Rex accepts "+w.config+" with the active generation",
		"warn  no Rex server answered",
		"No problems found, 1 warning(s).")
	w.run("sync", "--reload")
	w.contains(w.run("doctor"), "ok    the running Rex server loaded the active generation", "No problems found, 0 warning(s).")

	// Each change below is one way an installation drifts from its files.
	list := w.read(w.list)
	w.write(w.list, list+"-- edited\n")
	w.contains(w.run("doctor"), "warn  "+w.list+" changed after the last sync", "Run bxtr sync.")
	w.run("sync")
	w.contains(w.run("doctor"), "warn  the running Rex server loaded ", "Run bxtr sync --reload")

	w.write(w.list, strings.Replace(list, `tag = "v1.0.0"`, `branch = "main"`, 1))
	out = w.fail("doctor found 1 problem(s) and 2 warning(s)", "doctor")
	w.contains(out, "fail  owner/plugin branch main is not in the lock", "warn  "+w.list+" changed after the last sync")
	w.write(w.list, list+"-- edited\n")

	w.write(filepath.Join(w.data, "checkouts", "owner", "plugin", release, "stray.lua"), "")
	out = w.fail("doctor found 1 problem(s)", "doctor")
	w.contains(out, "fail  owner/plugin: checkout for "+release, "failed integrity verification", "Delete the checkout directory")
	if err := os.RemoveAll(filepath.Join(w.data, "checkouts", "owner", "plugin", release, ".git")); err != nil {
		t.Fatal(err)
	}
	w.contains(w.fail("doctor found 1 problem(s)", "doctor"), "failed integrity verification", "Delete the checkout directory")
	if err := os.RemoveAll(filepath.Join(w.data, "checkouts")); err != nil {
		t.Fatal(err)
	}
	w.contains(w.fail("doctor found 1 problem(s)", "doctor"), "fail  owner/plugin has no checkout of "+release)
	w.run("sync")

	if err := os.RemoveAll(filepath.Join(w.dir, "mise")); err != nil {
		t.Fatal(err)
	}
	w.contains(w.fail("doctor found 1 problem(s)", "doctor"), "fail  owner/plugin: tool helper: ", "Run bxtr tools install owner/plugin.")
	if err := os.Mkdir(filepath.Join(w.dir, "mise"), 0o700); err != nil {
		t.Fatal(err)
	}
	w.run("tools", "install")

	w.write(filepath.Join(w.rexState, "reject"), "")
	w.contains(w.fail("doctor found 1 problem(s)", "doctor"), "fail  rex config check for "+w.config, "rejected by the fixture")
	if err := os.Remove(filepath.Join(w.rexState, "reject")); err != nil {
		t.Fatal(err)
	}

	// The checkouts of a changed lock are not those of the active generation.
	lock := w.read(w.lock)
	w.write(w.lock, lock+"\n")
	out = w.run("doctor")
	w.contains(out, "warn  "+w.lock+" changed after the last sync")
	if strings.Contains(out, "Rex accepts") {
		t.Fatalf("doctor loaded a generation it did not verify:\n%s", out)
	}
	w.write(w.lock, lock)

	w.write(w.config, "-- "+loaderLine+"\n")
	w.contains(w.fail("doctor found 1 problem(s)", "doctor"), "fail  "+w.config+" contains the Baxter loader line 0 times", "bxtr init")
	w.write(w.config, loaderLine+"\n")
	w.write(w.lock, "{}")
	w.contains(w.fail("doctor found 1 problem(s)", "doctor"), "fail  read lock "+w.lock)
	w.write(w.list, "return 1")
	w.contains(w.fail("doctor found 1 problem(s)", "doctor"), "fail  "+w.list+": plugins.lua must return an ordered list")
}

// ownBuild serves one release of Baxter for this test's platform. The
// executable is a script that reports the release version.
func ownBuild(t *testing.T, version string, verify error, signed bool) selfUpdater {
	t.Helper()
	name := "bxtr_" + version + "_plan9_mips"
	var packed bytes.Buffer
	zipped := gzip.NewWriter(&packed)
	files := tar.NewWriter(zipped)
	script := "#!/bin/sh\necho 'bxtr " + version + "'\n"
	if err := files.WriteHeader(&tar.Header{Name: name + "/bin/bxtr", Mode: 0o755, Size: int64(len(script)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := files.Write([]byte(script)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(files.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}
	assets := [][]byte{packed.Bytes(), fmt.Appendf(nil, "%x  %s.tar.gz\n", sha256.Sum256(packed.Bytes()), name)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, err := strconv.Atoi(filepath.Base(r.URL.Path)); err == nil && id < len(assets) {
			_, _ = w.Write(assets[id])
			return
		}
		listed := []map[string]any{{"id": 0, "name": name + ".tar.gz"}, {"id": 1, "name": "checksums.txt"}}
		if signed {
			listed = append(listed, map[string]any{"id": 2, "name": "bxtr_" + version + ".sigstore.json"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": "v" + version, "assets": listed})
	}))
	t.Cleanup(server.Close)
	target := filepath.Join(t.TempDir(), "bxtr")
	if err := os.WriteFile(target, []byte("installed"), 0o700); err != nil { // #nosec G306 -- private executable fixture.
		t.Fatal(err)
	}
	return selfUpdater{
		releases: selfupdate.Updater{Repository: "owner/bxtr", API: server.URL, Client: server.Client(), OS: "plan9", Arch: "mips"},
		verify: func(_ context.Context, digest, got string) error {
			if want := fmt.Sprintf("%x", sha256.Sum256([]byte(script))); digest != want || got != version {
				t.Errorf("verified %s at %s, want %s at %s", digest, got, want, version)
			}
			return verify
		},
		target: target, current: "1.0.0",
	}
}

func TestMiseInstalled(t *testing.T) {
	home := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		home = resolved
	}
	data := filepath.Join(home, "data")
	linked := filepath.Join(home, "linked")
	if err := os.MkdirAll(filepath.Join(data, "mise", "installs"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(data, "mise"), linked); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join("installs", "github-fullerzz-bxtr", "1.0.0", "bin", "bxtr")
	for _, test := range []struct {
		name          string
		miseData, xdg string
		target        string
		want          bool
	}{
		{name: "default data directory", target: filepath.Join(home, ".local", "share", "mise", inside), want: true},
		{name: "XDG data directory", xdg: data, target: filepath.Join(data, "mise", inside), want: true},
		{name: "mise data directory", miseData: filepath.Join(data, "mise"), xdg: home, target: filepath.Join(data, "mise", inside), want: true},
		{name: "linked data directory", miseData: linked, target: filepath.Join(data, "mise", inside), want: true},
		{name: "outside mise", target: filepath.Join(home, ".local", "bin", "bxtr")},
		{name: "mise shims", target: filepath.Join(home, ".local", "share", "mise", "shims", "bxtr")},
		{name: "beside the installs", target: filepath.Join(home, ".local", "share", "mise", "installs-old", "bxtr")},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("HOME", home)
			t.Setenv("MISE_DATA_DIR", test.miseData)
			t.Setenv("XDG_DATA_HOME", test.xdg)
			if got := miseInstalled(test.target); got != test.want {
				t.Fatalf("miseInstalled(%q) = %v; want %v", test.target, got, test.want)
			}
		})
	}
}

func TestSelfUpdate(t *testing.T) {
	unsigned := fmt.Errorf("owner/bxtr: %w", executable.ErrNoAttestation)
	forged := errors.New("no attestation from the release workflow verified")
	for _, test := range []struct {
		name             string
		current, release string
		verify           error
		check, signed    bool
		mise             bool
		message, output  string
		replaced         bool
	}{
		{name: "signed", current: "1.0.0", release: "1.1.0", signed: true, output: "Verified the build provenance from fullerzz/bxtr/.github/workflows/release.yml.", replaced: true},
		{name: "source build", current: "dev", release: "1.1.0", output: "from bxtr dev to 1.1.0", replaced: true},
		{name: "current", current: "1.1.0", release: "1.1.0", output: "bxtr 1.1.0 is up to date (latest release: 1.1.0)."},
		{name: "ahead of the release", current: "1.2.0-0.20261212222805-386d4f888f38", release: "1.1.0", output: "is up to date"},
		{name: "check", current: "1.0.0", release: "1.1.0", check: true, output: "bxtr 1.1.0 is available (installed: 1.0.0). Run bxtr self-update to install it."},
		{name: "check installed by mise", current: "1.0.0", release: "1.1.0", check: true, mise: true, output: "bxtr 1.1.0 is available (installed: 1.0.0). Run mise upgrade github:fullerzz/bxtr to install it."},
		{name: "installed by mise", current: "1.0.0", release: "1.1.0", mise: true, message: "run mise upgrade github:fullerzz/bxtr to install bxtr 1.1.0"},
		{name: "current installed by mise", current: "1.1.0", release: "1.1.0", mise: true, output: "bxtr 1.1.0 is up to date (latest release: 1.1.0)."},
		{name: "unsigned", current: "1.0.0", release: "1.1.0", verify: unsigned, output: "Warning: release 1.1.0 has no signed build provenance.", replaced: true},
		{name: "signed release without provenance", current: "1.0.0", release: "1.1.0", verify: unsigned, signed: true, message: "attaches a signed bundle, but this executable has no build provenance"},
		{name: "forged", current: "1.0.0", release: "1.1.0", verify: forged, message: "failed provenance verification"},
		{name: "forged signed release", current: "1.0.0", release: "1.1.0", verify: forged, signed: true, message: "failed provenance verification"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out bytes.Buffer
			a := app{out: &out}
			own := ownBuild(t, test.release, test.verify, test.signed)
			own.current, own.mise = test.current, test.mise
			err := a.selfUpdate(t.Context(), own, test.check)
			if (test.message == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), test.message)) {
				t.Fatalf("selfUpdate = %v; want %q", err, test.message)
			}
			if !strings.Contains(out.String(), test.output) {
				t.Fatalf("output %q; want %q", out.String(), test.output)
			}
			installed, err := os.ReadFile(own.target) // #nosec G304 -- private test path.
			if err != nil || strings.Contains(string(installed), "bxtr "+test.release) != test.replaced {
				t.Fatalf("installed %q, %v", installed, err)
			}
			if entries, err := os.ReadDir(filepath.Dir(own.target)); err != nil || len(entries) != 1 {
				t.Fatalf("staged files remain: %v, %v", entries, err)
			}
		})
	}
}
