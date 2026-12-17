package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListPlugins(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("PATH", "")
	if out, err := runCLI(t, "list"); err != nil || out != "" {
		t.Fatalf("missing list: %q, %v", out, err)
	}

	list := filepath.Join(dir, "bxtr", "plugins.lua")
	if err := os.Mkdir(filepath.Dir(list), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(src string) {
		t.Helper()
		if err := os.WriteFile(list, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("return {}")
	if out, err := runCLI(t, "list"); err != nil || out != "" {
		t.Fatalf("empty list: %q, %v", out, err)
	}
	write(`return {
		{source="Org/Zed", tag="v1", module="init.lua"},
		{source="Org/Alpha", branch="main", scripts={run="run.lua"}},
	}`)
	if out, err := runCLI(t, "list"); err != nil || out != "Org/Zed v1\nOrg/Alpha unlocked\n" {
		t.Fatalf("declared plugins: %q, %v", out, err)
	}
	if out, err := runCLI(t, "list", "Org/Zed"); err == nil || out != "" {
		t.Fatalf("extra argument: %q, %v", out, err)
	}
	const lock = `{"version":1,"plugins":[
		{"source":"org/alpha","kind":"branch","value":"main","commit":"489e9e38964b32110e691c6e4ebfb159072a1eae"}
	]}`
	if err := os.WriteFile(filepath.Join(dir, "bxtr", "plugins.lock.json"), []byte(lock), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := runCLI(t, "list"); err != nil || out != "Org/Zed v1\nOrg/Alpha 489e9e3\n" {
		t.Fatalf("locked branch: %q, %v", out, err)
	}
	write(`return {
		{source="Org/Zed", commit="1234567890abcdef1234567890abcdef12345678", module="init.lua"},
		{source="Org/Alpha", branch="next", scripts={run="run.lua"}},
	}`)
	if out, err := runCLI(t, "list"); err != nil || out != "Org/Zed 1234567\nOrg/Alpha unlocked\n" {
		t.Fatalf("commit and changed branch: %q, %v", out, err)
	}
	write("return {")
	if out, err := runCLI(t, "list"); err == nil || !strings.Contains(err.Error(), list) || out != "" {
		t.Fatalf("invalid list: %q, %v", out, err)
	}
}

func TestInvalidRepositoryRejectedOffline(t *testing.T) {
	w := newWorld(t)
	t.Setenv("PATH", "")
	for _, source := range []string{"demo/.git", "demo/.GiT.", "demo/.."} {
		w.write(w.list, `return {{source="`+source+`", branch="main", module="init.lua"}}`)
		for _, args := range [][]string{{"list"}, {"sync"}, {"entry", source}, {"add", source}} {
			w.fail("GitHub", args...)
		}
	}
}
