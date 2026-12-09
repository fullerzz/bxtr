package plugins

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRexCandidate(t *testing.T) {
	if _, err := exec.LookPath("rex"); err != nil {
		t.Skip("Rex CLI is unavailable")
	}
	dir := t.TempDir()
	realConfig := filepath.Join(dir, "target", "init.lua")
	selected := filepath.Join(dir, "config with spaces", "init.lua")
	active := filepath.Join(dir, "active.lua")
	root := filepath.Join(dir, "checkout with spaces")
	snapshot := filepath.Join(dir, "declarations.lua")
	candidate := filepath.Join(dir, "candidate.lua")
	executable := filepath.Join(dir, "tool with spaces")
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	loaderLine := InitLine(active)
	write(realConfig, "local from_config = require('user_helper')\n"+
		"assert(debug.getinfo(1, 'S').source == "+luaQuote(selected)+")\n"+
		loaderLine+"\nassert(from_config == 41 and observed == 42)\n")
	write(filepath.Join(filepath.Dir(selected), "user_helper", "init.lua"), "return 41\n")
	write(filepath.Join(filepath.Dir(realConfig), "user_helper.lua"), "error('used the symlink target directory')\n")
	write(filepath.Join(dir, "user_helper.lua"), "error('used the candidate directory')\n")
	if err := os.Symlink(realConfig, selected); err != nil {
		t.Fatal(err)
	}
	module := filepath.Join(root, "lua", "fixture", "init.lua")
	write(module, "return require('fixture_helper')\n")
	write(filepath.Join(filepath.Dir(module), "fixture_helper.lua"), "return 40\n")
	write(active, "error('wrong loader')\n")
	declarations := "local increment = 2\nreturn {{source = 'fixture/example', branch = 'main', module = 'lua/fixture/init.lua', tools = { fixture = 'active' }, setup = function(plugin, ctx)\nassert(ctx.tools.fixture == " + luaQuote(executable) + ")\nobserved = plugin + increment\nend}}"
	write(snapshot, declarations)
	entries, err := Parse(t.Context(), []byte(declarations))
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := Render(snapshot, []Installed{{Plugin: entries[0], Root: root, Tools: map[string]string{"fixture": executable}}})
	if err != nil {
		t.Fatal(err)
	}
	write(candidate, string(rendered))
	selectedDir := filepath.Dir(selected)
	if err := os.Chmod(selectedDir, 0o500); err != nil { // #nosec G302 -- The read-only directory must remain traversable.
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(selectedDir, 0o700); err != nil { // #nosec G302 -- Restore directory access for test cleanup.
			t.Error(err)
		}
	})

	t.Setenv("REX_CONFIG", selected)
	if err := Validate(t.Context(), selected, loaderLine, candidate); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(filepath.Dir(module), "fixture_helper.lua"), "error('candidate broke')\n")
	if err := Validate(t.Context(), selected, loaderLine, candidate); err == nil || !strings.Contains(err.Error(), "fixture_helper.lua:1: candidate broke") {
		t.Fatalf("expected a module error with its source location, got %v", err)
	}
	write(realConfig, "return\n")
	if err := Validate(t.Context(), selected, loaderLine, candidate); err == nil || !strings.Contains(err.Error(), "use bxtr init") {
		t.Fatalf("expected missing loader guidance, got %v", err)
	}
	write(realConfig, "--[[\n"+loaderLine+"\n]]\n")
	if err := Validate(t.Context(), selected, loaderLine, candidate); err == nil || !strings.Contains(err.Error(), "Baxter loader line did not run") {
		t.Fatalf("expected commented loader error, got %v", err)
	}
}
